package storage

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func openTestRepo(t *testing.T) *Repository {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "library.db")
	repo, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%s): %v", dbPath, err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	return repo
}

func TestOpenPragmasAndMigrations(t *testing.T) {
	repo := openTestRepo(t)
	var journalMode string
	if err := repo.DB().QueryRow(`PRAGMA journal_mode`).Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected WAL mode, got %q", journalMode)
	}
	var fk int
	if err := repo.DB().QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}
	var migCount int
	if err := repo.DB().QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&migCount); err != nil {
		t.Fatalf("query migrations: %v", err)
	}
	if migCount != len(migrations) {
		t.Fatalf("expected %d migrations, got %d", len(migrations), migCount)
	}
}

func TestConcurrentPatchGameAndManualFieldProtection(t *testing.T) {
	ctx := context.Background()
	repo := openTestRepo(t)

	score := 8.5
	if err := repo.UpsertGame(ctx, domain.Game{
		ID:                   "g1",
		Title:                "User Custom Title",
		OriginalTitle:        "Original JP",
		Description:          "Original desc",
		MetadataManualFields: []string{"title"},
		BgmScore:             &score,
		Rating:               9.2,
		Status:               domain.StatusInProgress,
		Tags:                 []string{"ADV"},
		CreatedAt:            "2026-01-01T00:00:00Z",
		UpdatedAt:            "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("upsert initial game: %v", err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 4)

	wg.Add(4)
	go func() {
		defer wg.Done()
		dev := "Key"
		_, err := repo.PatchGame(ctx, "g1", domain.GamePatch{Mode: domain.PatchModeManual, Developer: &dev})
		errs <- err
	}()
	go func() {
		defer wg.Done()
		tags := []string{"ADV", "催泪"}
		_, err := repo.PatchGame(ctx, "g1", domain.GamePatch{Mode: domain.PatchModeManual, Tags: &tags})
		errs <- err
	}()
	go func() {
		defer wg.Done()
		title := "Provider Overwrite Attempt"
		rel := "2004-04-23"
		_, err := repo.PatchGame(ctx, "g1", domain.GamePatch{
			Mode:        domain.PatchModeMetadataRebind,
			Title:       &title,
			ReleaseDate: &rel,
		})
		errs <- err
	}()
	go func() {
		defer wg.Done()
		zh := "中文译文简介"
		ts := domain.TranslationSuccess
		_, err := repo.PatchGame(ctx, "g1", domain.GamePatch{
			Mode:              domain.PatchModeMetadataRetranslate,
			DescriptionZh:     &zh,
			TranslationStatus: &ts,
		})
		errs <- err
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent PatchGame error: %v", err)
		}
	}

	got, err := repo.GetGame(ctx, "g1")
	if err != nil {
		t.Fatalf("GetGame: %v", err)
	}
	if got.Title != "User Custom Title" {
		t.Fatalf("manual title was overwritten: %q", got.Title)
	}
	if got.Developer != "Key" || got.ReleaseDate != "2004-04-23" {
		t.Fatalf("concurrent updates lost: developer=%q releaseDate=%q", got.Developer, got.ReleaseDate)
	}
	if got.DescriptionZh != "中文译文简介" || got.BgmScore == nil || *got.BgmScore != 8.5 {
		t.Fatalf("translation or bgmScore corrupted: zh=%q bgm=%v", got.DescriptionZh, got.BgmScore)
	}
	if len(got.Tags) != 2 {
		t.Fatalf("tags lost: %v", got.Tags)
	}
}

func TestBookshelvesCollectionPrefsAndTrashLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := openTestRepo(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	shelf, err := repo.CreateBookshelf(ctx, "最爱", now)
	if err != nil {
		t.Fatalf("CreateBookshelf: %v", err)
	}
	if _, err := repo.CreateBookshelf(ctx, "最爱", now); err == nil {
		t.Fatalf("expected duplicate bookshelf name conflict")
	}

	for _, id := range []string{"g1", "g2"} {
		if err := repo.UpsertGame(ctx, domain.Game{
			ID:        id,
			Title:     "Game " + id,
			Status:    domain.StatusNotStarted,
			Tags:      []string{},
			CreatedAt: now.Format(time.RFC3339),
			UpdatedAt: now.Format(time.RFC3339),
		}); err != nil {
			t.Fatalf("UpsertGame %s: %v", id, err)
		}
	}

	if _, err := repo.SetGameBookshelves(ctx, "g1", []string{shelf.ID, "missing-shelf"}); err == nil {
		t.Fatalf("expected ErrNotFound for missing-shelf")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound for missing-shelf, got %v", err)
	}
	if _, err := repo.SetGameBookshelves(ctx, "g1", []string{shelf.ID}); err != nil {
		t.Fatalf("SetGameBookshelves valid shelf: %v", err)
	}
	pref, err := repo.SetCollectionPreference(ctx, "shelf", shelf.ID, domain.CollectionPreference{
		Sort:         domain.SortManual,
		Direction:    domain.SortAsc,
		GameOrderIDs: []string{"g1", "g2", "g1"},
	})
	if err != nil {
		t.Fatalf("SetCollectionPreference: %v", err)
	}
	if len(pref.GameOrderIDs) != 1 || pref.GameOrderIDs[0] != "g1" {
		t.Fatalf("expected only g1 in shelf order, got %v", pref.GameOrderIDs)
	}

	// Wishlist scope preference only accepts virtual wishlist games
	if err := repo.UpsertGame(ctx, domain.Game{
		ID:        "g-wish",
		Title:     "Wishlist Game",
		Status:    domain.StatusWantToPlay,
		Tags:      []string{},
		CreatedAt: now.Format(time.RFC3339),
		UpdatedAt: now.Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("UpsertGame g-wish: %v", err)
	}
	wishPref, err := repo.SetCollectionPreference(ctx, "wishlist", "", domain.CollectionPreference{
		Sort:         domain.SortManual,
		Direction:    domain.SortAsc,
		GameOrderIDs: []string{"g-wish", "g1"},
	})
	if err != nil {
		t.Fatalf("SetCollectionPreference wishlist: %v", err)
	}
	if len(wishPref.GameOrderIDs) != 1 || wishPref.GameOrderIDs[0] != "g-wish" {
		t.Fatalf("expected only g-wish in wishlist order, got %v", wishPref.GameOrderIDs)
	}

	// Running game g1 must be skipped by SoftDeleteGames; g2 is moved to trash.
	delRes, err := repo.SoftDeleteGames(ctx, []string{"g1", "g2", "missing"}, SoftDeleteOptions{
		RunningGameIDs: map[string]bool{"g1": true},
		Reason:         "user",
		Now:            now,
		RetentionDays:  30,
	})
	if err != nil {
		t.Fatalf("SoftDeleteGames: %v", err)
	}
	if len(delRes.Removed) != 1 || delRes.Removed[0].ID != "g2" || len(delRes.Skipped) != 1 || len(delRes.Missing) != 1 {
		t.Fatalf("unexpected SoftDeleteResult: %+v", delRes)
	}

	// Restore within 30 days succeeds.
	res, err := repo.RestoreGames(ctx, []string{"g2"}, now.Add(5*24*time.Hour))
	if err != nil {
		t.Fatalf("RestoreGames: %v", err)
	}
	if len(res.Restored) != 1 || res.Restored[0].ID != "g2" {
		t.Fatalf("expected g2 restored, got %+v", res)
	}

	// Delete again and test expiration after 31 days.
	if _, err := repo.SoftDeleteGames(ctx, []string{"g2"}, SoftDeleteOptions{Now: now, RetentionDays: 30}); err != nil {
		t.Fatalf("SoftDeleteGames 2: %v", err)
	}
	purged, err := repo.PurgeExpiredTrash(ctx, now.Add(31*24*time.Hour))
	if err != nil {
		t.Fatalf("PurgeExpiredTrash: %v", err)
	}
	if len(purged) != 1 || purged[0].ID != "g2" {
		t.Fatalf("expected 1 purged entry, got %+v", purged)
	}

	// Delete bookshelf removes its preference entry cleanly.
	if _, err := repo.DeleteBookshelf(ctx, shelf.ID); err != nil {
		t.Fatalf("DeleteBookshelf: %v", err)
	}
	prefs, err := repo.GetCollectionPreferences(ctx)
	if err != nil {
		t.Fatalf("GetCollectionPreferences: %v", err)
	}
	if _, exists := prefs["shelf:"+shelf.ID]; exists {
		t.Fatalf("expected deleted shelf preference to be cleaned up")
	}
}

func TestPlayTimeAdjustmentAndSessionCommit(t *testing.T) {
	ctx := context.Background()
	repo := openTestRepo(t)
	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)

	if err := repo.UpsertGame(ctx, domain.Game{
		ID:               "g1",
		Title:            "Timing Game",
		TotalPlaySeconds: 3600,
		PlayCount:        1,
		Status:           domain.StatusInProgress,
		Tags:             []string{},
		Sessions: []domain.PlaySession{
			{SessionID: "s1", StartedAt: "2026-06-01T08:00:00Z", EndedAt: "2026-06-01T09:00:00Z", DurationSeconds: 3600},
		},
	}); err != nil {
		t.Fatalf("UpsertGame: %v", err)
	}

	target := int64(7200)
	adjRes, err := repo.ApplyPlayTimeAdjustment(ctx, "g1", &target, false, now)
	if err != nil || !adjRes.OK || adjRes.AdjustmentSeconds != 3600 {
		t.Fatalf("ApplyPlayTimeAdjustment failed: %+v, err=%v", adjRes, err)
	}
	if adjRes.Game.TotalPlaySeconds != 3600 {
		t.Fatalf("automatic TotalPlaySeconds must remain untouched, got %d", adjRes.Game.TotalPlaySeconds)
	}

	// Complete another session -> automatic total grows, adjustment remains separate.
	afterSession, err := repo.CompleteSession(ctx, "g1", domain.PlaySession{
		SessionID:       "s2",
		StartedAt:       "2026-06-01T11:00:00Z",
		EndedAt:         "2026-06-01T11:30:00Z",
		DurationSeconds: 1800,
	})
	if err != nil {
		t.Fatalf("CompleteSession: %v", err)
	}
	if afterSession.TotalPlaySeconds != 5400 || afterSession.PlayCount != 2 {
		t.Fatalf("unexpected play totals: %+v", afterSession)
	}
	if afterSession.PlayTimeAdjustmentSeconds == nil || *afterSession.PlayTimeAdjustmentSeconds != 3600 {
		t.Fatalf("adjustment was disturbed: %v", afterSession.PlayTimeAdjustmentSeconds)
	}

	// Clearing adjustment restores original automatic time.
	clearedRes, err := repo.ApplyPlayTimeAdjustment(ctx, "g1", nil, true, now)
	if err != nil || !clearedRes.OK || !clearedRes.Cleared || clearedRes.AdjustmentSeconds != 0 {
		t.Fatalf("clear adjustment failed: %+v, err=%v", clearedRes, err)
	}
	if clearedRes.Game.TotalPlaySeconds != 5400 || len(clearedRes.Game.Sessions) != 2 {
		t.Fatalf("clearing adjustment altered automatic data: %+v", clearedRes.Game)
	}

	// Running session must block adjustment.
	if err := repo.StartSession(ctx, "g1", "s3", "2026-06-01T12:00:00Z"); err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	blocked, err := repo.ApplyPlayTimeAdjustment(ctx, "g1", &target, false, now)
	if err != nil || blocked.OK || blocked.Reason != "running" {
		t.Fatalf("expected running session to block adjustment, got %+v, err=%v", blocked, err)
	}
}

func TestEnqueueMetadataTasksSkipsActiveTasks(t *testing.T) {
	ctx := context.Background()
	repo := openTestRepo(t)

	if _, err := repo.EnqueueMetadataTasks(ctx, []domain.MetadataQueueTask{
		{ID: "t1", GameID: "g1", Status: domain.QueueStatusProcessing},
	}); err != nil {
		t.Fatalf("enqueue initial: %v", err)
	}

	// Re-enqueueing same ID or same gameId while active must NOT overwrite processing state.
	summary, err := repo.EnqueueMetadataTasks(ctx, []domain.MetadataQueueTask{
		{ID: "t1", GameID: "g1", Status: domain.QueueStatusPending},
		{ID: "t2", GameID: "g1", Status: domain.QueueStatusPending},
		{ID: "t3", GameID: "g2", Status: domain.QueueStatusPending},
	})
	if err != nil {
		t.Fatalf("re-enqueue: %v", err)
	}
	if summary.Total != 2 || summary.Processing != 1 || summary.Pending != 1 {
		t.Fatalf("unexpected summary after active skip: %+v", summary)
	}
	tasks, _, err := repo.ListMetadataTasks(ctx)
	if err != nil || tasks[0].Status != domain.QueueStatusProcessing {
		t.Fatalf("processing task was overwritten: %+v (err=%v)", tasks, err)
	}
}
