package metadata

import (
	"context"
	"errors"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestClassifyBulkCandidates(t *testing.T) {
	applyRes := ClassifyBulkCandidates([]domain.MetadataCandidate{
		{Source: "vndb", SourceID: "v2", Confidence: 0.72},
		{Source: "vndb", SourceID: "v1", Confidence: 0.91},
	})
	if applyRes.Kind != "apply" || len(applyRes.Candidates) != 1 || applyRes.Candidates[0].SourceID != "v1" {
		t.Fatalf("expected strong clear lead to auto-apply v1, got %+v", applyRes)
	}

	reviewRes := ClassifyBulkCandidates([]domain.MetadataCandidate{
		{Source: "vndb", SourceID: "v1", Confidence: 0.94},
		{Source: "vndb", SourceID: "v2", Confidence: 0.89},
	})
	if reviewRes.Kind != "review" || len(reviewRes.Candidates) != 2 {
		t.Fatalf("expected close sequel candidates queued for review, got %+v", reviewRes)
	}

	missRes := ClassifyBulkCandidates([]domain.MetadataCandidate{
		{Source: "vndb", SourceID: "v3", Confidence: 0.64},
	})
	if missRes.Kind != "unmatched" {
		t.Fatalf("expected weak candidate unmatched, got %+v", missRes)
	}
}

func TestMetadataQueueLifecycleRecoveryAndManualProtection(t *testing.T) {
	bgmID := 42
	bgmScore := 8.7
	store := NewMemoryQueueStore(
		domain.Game{
			ID:                   "g-auto",
			Title:                "Auto Game",
			Developer:            "Manual Dev",
			MetadataManualFields: []string{"developer"},
			BgmID:                &bgmID,
			BgmScore:             &bgmScore,
			BgmRatingStatus:      domain.BgmRatingSuccess,
		},
		domain.Game{ID: "g-review", Title: "Review Game"},
		domain.Game{ID: "g-fail", Title: "Fail Game"},
		domain.Game{ID: "g-crashed", Title: "Crashed Game"},
	)

	// Simulate interrupted processing task recovered on restart.
	store.SeedTask(domain.MetadataQueueTask{
		ID:     "g-crashed",
		GameID: "g-crashed",
		Status: domain.QueueStatusProcessing,
	})

	var failOnce bool
	q, err := NewQueue(context.Background(), store, func(_ context.Context, game domain.Game) (domain.BulkMetadataEnrichmentResult, error) {
		switch game.ID {
		case "g-auto":
			title := "Provider Title"
			dev := "Provider Dev"
			desc := "Provider Desc"
			return domain.BulkMetadataEnrichmentResult{
				Kind: "apply",
				Metadata: &domain.GamePatch{
					Mode:      domain.PatchModeMetadataRebind,
					Title:     &title,
					Developer: &dev,
					Description: &desc,
				},
			}, nil
		case "g-review":
			return domain.BulkMetadataEnrichmentResult{
				Kind:       "review",
				Confidence: 0.81,
				Candidates: []domain.MetadataCandidate{{Source: "vndb", SourceID: "v10", Title: "Cand 1"}},
			}, nil
		case "g-fail":
			if !failOnce {
				failOnce = true
				return domain.BulkMetadataEnrichmentResult{}, errors.New("provider unavailable")
			}
			return domain.BulkMetadataEnrichmentResult{Kind: "unmatched"}, nil
		default:
			return domain.BulkMetadataEnrichmentResult{Kind: "unmatched"}, nil
		}
	}, QueueOptions{Concurrency: 2, Now: func() time.Time { return time.Date(2026, 9, 16, 0, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatalf("NewQueue failed: %v", err)
	}

	crashed, ok := q.Get("g-crashed")
	if !ok || crashed.Status != domain.QueueStatusPending || crashed.RecoveredAt == "" {
		t.Fatalf("expected crashed processing task recovered to pending with RecoveredAt, got %+v", crashed)
	}

	added, err := q.Enqueue(context.Background(), []string{"g-auto", "g-review", "g-fail", "g-auto"})
	if err != nil || len(added) != 3 {
		t.Fatalf("expected idempotent enqueue of 3 items, got len=%d err=%v", len(added), err)
	}

	var progressEvents int
	res, err := q.Run(context.Background(), func(_ QueueProgress) { progressEvents++ })
	if err != nil {
		t.Fatalf("Queue.Run failed: %v", err)
	}
	if res.Summary.Total != 4 || res.Summary.AutoCompleted != 1 || res.Summary.Review != 1 || res.Summary.Failed != 1 || res.Summary.Unmatched != 1 || res.Summary.Remaining != 0 {
		t.Fatalf("unexpected summary after run: %+v", res.Summary)
	}
	if progressEvents == 0 {
		t.Fatal("expected progress callbacks")
	}

	// Verify manual developer field was NOT overwritten by metadata rebind.
	gAuto, _ := store.GetGame(context.Background(), "g-auto")
	if gAuto.Title != "Provider Title" || gAuto.Developer != "Manual Dev" {
		t.Fatalf("expected Title updated and manual Developer preserved, got %+v", gAuto)
	}

	// Verify translation-only patch preserves BOTH manualFields AND bgmScore/bgmId.
	zh := "新翻译简介"
	st := domain.TranslationSuccess
	patchedTrans, err := store.PatchGame(context.Background(), "g-auto", domain.GamePatch{
		Mode:              domain.PatchModeMetadataRetranslate,
		DescriptionZh:     &zh,
		TranslationStatus: &st,
	})
	if err != nil {
		t.Fatalf("retranslate patch failed: %v", err)
	}
	if patchedTrans.BgmScore == nil || *patchedTrans.BgmScore != 8.7 || patchedTrans.BgmID == nil || *patchedTrans.BgmID != 42 || patchedTrans.Developer != "Manual Dev" {
		t.Fatalf("retranslate patch corrupted bgmScore or manualFields: %+v", patchedTrans)
	}

	// Retry failed
	retried, err := q.RetryFailed(context.Background(), nil)
	if err != nil || len(retried) != 1 || retried[0] != "g-fail" {
		t.Fatalf("expected g-fail retried, got %+v err=%v", retried, err)
	}
	res2, err := q.Run(context.Background(), nil)
	if err != nil || res2.Summary.Failed != 0 || res2.Summary.Unmatched != 2 {
		t.Fatalf("expected failed item resolved on retry, got %+v err=%v", res2.Summary, err)
	}

	// Resolve review
	resolvedTitle := "人工确认作品"
	resolvedTask, err := q.ResolveReview(context.Background(), "g-review", domain.BulkMetadataEnrichmentResult{
		Kind:     "apply",
		Metadata: &domain.GamePatch{Title: &resolvedTitle},
	})
	if err != nil || resolvedTask.Status != domain.QueueStatusAutoCompleted {
		t.Fatalf("expected review resolved to auto-completed, got %+v err=%v", resolvedTask, err)
	}
	gRev, _ := store.GetGame(context.Background(), "g-review")
	if gRev.Title != "人工确认作品" {
		t.Fatalf("expected resolved review patch applied, got %+v", gRev)
	}
}

func TestMetadataQueueCancelAndResume(t *testing.T) {
	store := NewMemoryQueueStore(
		domain.Game{ID: "g1", Title: "1"},
		domain.Game{ID: "g2", Title: "2"},
		domain.Game{ID: "g3", Title: "3"},
	)

	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	q, err := NewQueue(context.Background(), store, func(_ context.Context, g domain.Game) (domain.BulkMetadataEnrichmentResult, error) {
		if g.ID == "g1" {
			close(firstStarted)
			<-releaseFirst
		}
		return domain.BulkMetadataEnrichmentResult{Kind: "unmatched"}, nil
	}, QueueOptions{Concurrency: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Enqueue(context.Background(), []string{"g1", "g2", "g3"}); err != nil {
		t.Fatal(err)
	}

	done := make(chan QueueRunResult, 1)
	go func() {
		r, _ := q.Run(context.Background(), nil)
		done <- r
	}()

	<-firstStarted
	if _, err := q.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(releaseFirst)

	stopped := <-done
	if !stopped.Cancelled || stopped.Summary.Unmatched != 1 || stopped.Summary.Pending != 2 {
		t.Fatalf("expected 1 completed and 2 pending after cancel, got %+v", stopped.Summary)
	}

	if _, err := q.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	finished, err := q.Run(context.Background(), nil)
	if err != nil || finished.Summary.Remaining != 0 || finished.Cancelled {
		t.Fatalf("expected resumed queue to finish remaining items, got %+v err=%v", finished.Summary, err)
	}
}
