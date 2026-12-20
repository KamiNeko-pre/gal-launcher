package metadata

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"gal-launcher-v2/internal/domain"
)

func TestSearchCandidatesAggregatesLowConfidenceAndHonorsExactEarlyExitAndDisabledGate(t *testing.T) {
	var vndbHits, ymgalHits, bangumiHits, steamHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/kana/vn":
			vndbHits.Add(1)
			// Substring match => 0.86 (< 0.92), must NOT cause early exit!
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"id": "v1", "title": "My Game Deluxe"},
					{"id": "v2", "title": "My Game Append"},
				},
			})
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
		case "/open/archive/search-game":
			ymgalHits.Add(1)
			// Also 0.86 (< 0.92), continue to bangumi.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"result": []map[string]any{
						{"id": 100, "name": "My Game Special", "chineseName": "My Game Special"},
					},
				},
			})
		case "/v0/search/subjects":
			bangumiHits.Add(1)
			var req struct {
				Keyword string `json:"keyword"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if strings.Contains(req.Keyword, "Exact") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{
						{"id": 300, "name": "Exact Match Title", "name_cn": "Exact Match Title"},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 200, "name": "My Game Edition", "name_cn": "My Game Edition"},
				},
			})
		case "/api/storesearch/":
			steamHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": 400, "name": "My Game Steam"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	svc := &Service{
		VNDB:    &VNDBClient{Client: nc, BaseURL: srv.URL},
		YmGal:   &YmGalClient{Client: nc, BaseURL: srv.URL},
		Bangumi: &BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL},
		Steam:   &SteamClient{Client: nc, StoreBaseURL: srv.URL, CDNBaseURL: srv.URL},
	}

	// 1. All providers enabled, none >= 0.92 -> aggregates across VNDB + YmGal + Bangumi + Steam,
	//    keeping disabled "community" untouched.
	settings := domain.ProviderSettings{
		Priority: map[string]int{"vndb": 1, "ymgal": 2, "bangumi": 3, "steam": 4, "community": 5},
		Disabled: []string{"community"},
	}
	cands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "My Game"}, "My Game", settings)
	if err != nil {
		t.Fatalf("SearchCandidates failed: %v", err)
	}
	if vndbHits.Load() == 0 || ymgalHits.Load() == 0 || bangumiHits.Load() == 0 || steamHits.Load() == 0 {
		t.Fatalf("expected all enabled providers queried when < 0.92, got vndb=%d ymgal=%d bangumi=%d steam=%d",
			vndbHits.Load(), ymgalHits.Load(), bangumiHits.Load(), steamHits.Load())
	}
	if len(cands) != 5 {
		t.Fatalf("expected 5 aggregated candidates across sources, got %d: %+v", len(cands), cands)
	}

	// 2. When Bangumi returns >= 0.92 exact match, stops before querying disabled/subsequent Steam!
	steamBefore := steamHits.Load()
	exactCands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "Exact Match Title"}, "Exact Match Title", domain.ProviderSettings{
		Priority: map[string]int{"vndb": 1, "ymgal": 2, "bangumi": 3, "steam": 4},
		Disabled: []string{"steam"},
	})
	if err != nil || len(exactCands) == 0 || exactCands[0].Source != "bangumi" || exactCands[0].Confidence < 0.92 {
		t.Fatalf("expected exact bangumi match, got %+v err=%v", exactCands, err)
	}
	if steamHits.Load() != steamBefore {
		t.Fatalf("disabled steam leaked %d outbound calls", steamHits.Load()-steamBefore)
	}
}

func TestQueueEnqueueReenqueuesTerminalStatesAndSkipsActive(t *testing.T) {
	store := NewMemoryQueueStore(
		domain.Game{ID: "g-auto", Title: "A"},
		domain.Game{ID: "g-unmatched", Title: "B", MetadataReviewCandidates: []domain.MetadataCandidate{{Source: "vndb", SourceID: "v1"}}, MetadataReviewQueuedAt: "2026-01-01T00:00:00Z"},
		domain.Game{ID: "g-review", Title: "C"},
		domain.Game{ID: "g-fail", Title: "D"},
		domain.Game{ID: "g-proc", Title: "E"},
		domain.Game{ID: "g-pend", Title: "F"},
	)
	store.SeedTask(domain.MetadataQueueTask{ID: "g-auto", GameID: "g-auto", Status: domain.QueueStatusAutoCompleted})
	store.SeedTask(domain.MetadataQueueTask{ID: "g-unmatched", GameID: "g-unmatched", Status: domain.QueueStatusUnmatched})
	store.SeedTask(domain.MetadataQueueTask{ID: "g-review", GameID: "g-review", Status: domain.QueueStatusReview})
	store.SeedTask(domain.MetadataQueueTask{ID: "g-fail", GameID: "g-fail", Status: domain.QueueStatusFailed, Error: &domain.MetadataQueueError{Message: "err"}})
	store.SeedTask(domain.MetadataQueueTask{ID: "g-pend", GameID: "g-pend", Status: domain.QueueStatusPending})

	var runs atomic.Int32
	q, err := NewQueue(context.Background(), store, func(_ context.Context, g domain.Game) (domain.BulkMetadataEnrichmentResult, error) {
		runs.Add(1)
		return domain.BulkMetadataEnrichmentResult{Kind: "unmatched"}, nil
	}, QueueOptions{Concurrency: 1})
	if err != nil {
		t.Fatal(err)
	}
	// Seed an active processing task after NewQueue recovery.
	q.mu.Lock()
	q.tasks = append(q.tasks, domain.MetadataQueueTask{ID: "g-proc", GameID: "g-proc", Status: domain.QueueStatusProcessing})
	q.mu.Unlock()

	added, err := q.Enqueue(context.Background(), []string{"g-auto", "g-unmatched", "g-review", "g-fail", "g-proc", "g-pend", "g-auto"})
	if err != nil {
		t.Fatalf("Enqueue failed: %v", err)
	}
	if len(added) != 4 {
		t.Fatalf("expected 4 terminal tasks re-enqueued (skipping pending/processing/duplicate), got %d: %+v", len(added), added)
	}
	for _, tk := range added {
		if tk.Status != domain.QueueStatusPending || tk.Error != nil || tk.Result != nil {
			t.Fatalf("expected reset pending task, got %+v", tk)
		}
	}

	if _, err := q.Run(context.Background(), nil); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if runs.Load() != 5 { // 4 re-enqueued + 1 g-pend
		t.Fatalf("expected 5 pending tasks processed, got %d", runs.Load())
	}
	gUnm, _ := store.GetGame(context.Background(), "g-unmatched")
	if len(gUnm.MetadataReviewCandidates) != 0 || gUnm.MetadataReviewQueuedAt != "" {
		t.Fatalf("expected stale review candidates cleared on unmatched, got %+v", gUnm)
	}
}

func TestMyMemoryAutoDetectsSourceLanguage(t *testing.T) {
	var seenPairs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, _ := url.ParseQuery(r.URL.RawQuery)
		seenPairs = append(seenPairs, q.Get("langpair"))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"responseStatus": 200,
			"responseData":   map[string]string{"translatedText": "中文翻译结果"},
		})
	}))
	defer srv.Close()

	p := &MyMemoryTranslateProvider{Client: newTestNetClient(), BaseURL: srv.URL}
	if _, _, err := p.TranslateChunk(context.Background(), "これは日本語の紹介文です。"); err != nil {
		t.Fatalf("ja translate failed: %v", err)
	}
	if _, _, err := p.TranslateChunk(context.Background(), "This is an English description."); err != nil {
		t.Fatalf("en translate failed: %v", err)
	}
	if len(seenPairs) != 2 || seenPairs[0] != "ja|zh-CN" || seenPairs[1] != "en|zh-CN" {
		t.Fatalf("unexpected langpairs: %v", seenPairs)
	}
}

func TestInvalidateOldRatingAndBackgroundConsistency(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v0/subjects/222":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      222,
				"name":    "Same Source Diff BgmID",
				"name_cn": "同源不同评分",
				"summary": "超过二十个汉字的中文简介，不会触发外部翻译接口请求。",
				"rating":  map[string]any{"score": 8.0, "total": 50, "rank": 200},
			})
		case r.URL.Path == "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
		case r.URL.Path == "/open/archive":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"game": map[string]any{
						"gid":          99,
						"name":         "YmGal Game",
						"chineseName":  "月幕作品",
						"mainImg":      "https://cdn.example/ymgal-main.jpg",
						"introduction": "一段超过二十个汉字的中文介绍，确保不会触发翻译请求。",
					},
				},
			})
		case r.URL.Path == "/maniax/api/=/product.json":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"workno":     "RJ999999",
				"work_name":  "DLsite No Sample",
				"maker_name": "Circle",
				"intro_s":    "一段超过二十个汉字的中文介绍，确保不会触发翻译请求。",
				"image_main": map[string]string{"url": "//img.dlsite.jp/main-only.jpg"},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	svc := &Service{
		Bangumi: &BangumiClient{Client: nc, APIBaseURL: srv.URL},
		YmGal:   &YmGalClient{Client: nc, BaseURL: srv.URL},
		DLsite:  &DLsiteClient{Client: nc, BaseURL: srv.URL},
	}

	// 1. Fresh game with no existing rating must NOT be polluted with 0 values.
	ymPatch, err := svc.HydrateCandidate(context.Background(), domain.Game{ID: "g-fresh"}, domain.MetadataCandidate{
		Source: "ymgal", ProviderID: "ymgal", SourceID: "99", Confidence: 1.0,
	}, domain.DefaultProviderSettings(), false)
	if err != nil {
		t.Fatalf("ymgal hydrate failed: %v", err)
	}
	if ymPatch.BgmID != nil || ymPatch.BgmScore != nil || ymPatch.BgmRank != nil || ymPatch.BgmScoreCount != nil {
		t.Fatalf("expected no 0-rating pollution on fresh game, got %+v", ymPatch)
	}
	// YmGal with single MainImg fills CoverPath only and leaves BackgroundPath nil (not duplicated!).
	if ymPatch.CoverPath == nil || *ymPatch.CoverPath != "https://cdn.example/ymgal-main.jpg" || ymPatch.BackgroundPath != nil {
		t.Fatalf("expected YmGal CoverPath set without duplicating BackgroundPath, got cover=%v bg=%v", ymPatch.CoverPath, ymPatch.BackgroundPath)
	}
	// If game already has a different CoverPath, YmGal MainImg can populate empty BackgroundPath.
	ymPatchDiffCover, err := svc.HydrateCandidate(context.Background(), domain.Game{
		ID:        "g-diff-cover",
		CoverPath: "https://cdn.example/other-cover.jpg",
	}, domain.MetadataCandidate{
		Source: "ymgal", ProviderID: "ymgal", SourceID: "99", Confidence: 1.0,
	}, domain.DefaultProviderSettings(), false)
	if err != nil || ymPatchDiffCover.BackgroundPath == nil || *ymPatchDiffCover.BackgroundPath != "https://cdn.example/ymgal-main.jpg" {
		t.Fatalf("expected distinct MainImg to populate BackgroundPath when CoverPath differs, got %+v err=%v", ymPatchDiffCover, err)
	}

	// 2. DLsite without SampleImage must NOT copy ImageMain into BackgroundPath.
	dlPatch, err := svc.HydrateCandidate(context.Background(), domain.Game{ID: "g-dl"}, domain.MetadataCandidate{
		Source: "dlsite", ProviderID: "community", SourceID: "RJ999999", Confidence: 1.0,
	}, domain.DefaultProviderSettings(), false)
	if err != nil {
		t.Fatalf("dlsite hydrate failed: %v", err)
	}
	if dlPatch.CoverPath == nil || *dlPatch.CoverPath != "https://img.dlsite.jp/main-only.jpg" || dlPatch.BackgroundPath != nil {
		t.Fatalf("expected DLsite without SampleImage not to duplicate ImageMain into BackgroundPath, got cover=%v bg=%v", dlPatch.CoverPath, dlPatch.BackgroundPath)
	}

	// 3. Same Bangumi source & sourceID (222) but stale BgmID (111) with Rating capability off must clear BgmID & BgmScore.
	oldBgmID := 111
	oldScore := 9.2
	staleGame := domain.Game{
		ID:               "g-bgm-stale",
		MetadataSource:   "bangumi",
		MetadataSourceID: "222",
		BgmID:            &oldBgmID,
		BgmScore:         &oldScore,
		BgmRatingStatus:  domain.BgmRatingSuccess,
	}
	ratingOff := domain.ProviderSettings{CapabilityOff: map[string][]domain.MetadataCapability{"bangumi": {domain.CapabilityRating}}}
	bgmPatch, err := svc.HydrateCandidate(context.Background(), staleGame, domain.MetadataCandidate{
		Source: "bangumi", ProviderID: "bangumi", SourceID: "222", Confidence: 1.0,
	}, ratingOff, false)
	if err != nil {
		t.Fatalf("bangumi hydrate failed: %v", err)
	}
	applied, _ := domain.ApplyPatch(staleGame, bgmPatch)
	if applied.BgmID == nil || *applied.BgmID != 0 || applied.BgmScore == nil || *applied.BgmScore != 0 {
		t.Fatalf("expected stale mismatched BgmID cleared even when MetadataSourceID matches, got id=%v score=%v", applied.BgmID, applied.BgmScore)
	}
	if applied.BgmRank != nil || applied.BgmScoreCount != nil {
		t.Fatalf("expected nil BgmRank/BgmScoreCount not to be polluted with 0, got rank=%v count=%v", applied.BgmRank, applied.BgmScoreCount)
	}
}
