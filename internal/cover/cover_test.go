package cover

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

func makePNGBytes(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestLandscapeEligibilityAndImageDecoding(t *testing.T) {
	if !IsLandscapeCoverDimensions(1920, 1080) {
		t.Fatal("1920x1080 should be eligible")
	}
	if !IsLandscapeCoverDimensions(1918, 1153) {
		t.Fatal("1918x1153 should be eligible")
	}
	if !IsLandscapeCoverDimensions(1920, 620) {
		t.Fatal("Steam/SteamGridDB 1920x620 hero banner should be eligible")
	}
	if !IsLandscapeCoverDimensions(800, 600) {
		t.Fatal("classic 800x600 4:3 Galgame CG should be eligible")
	}
	if IsLandscapeCoverDimensions(400, 200) {
		t.Fatal("tiny 400x200 thumbnail must be rejected")
	}
	if IsLandscapeCoverDimensions(708, 1000) {
		t.Fatal("portrait 708x1000 must be rejected")
	}
	if IsLandscapeCoverDimensions(720, 720) {
		t.Fatal("square 720x720 must be rejected")
	}
	if IsLandscapeCoverDimensions(3600, 900) {
		t.Fatal("thin ribbon ratio > 3.6 must be rejected")
	}

	pngBytes := makePNGBytes(1280, 720)
	w, h, err := DecodeImageDimensions(pngBytes)
	if err != nil || w != 1280 || h != 720 {
		t.Fatalf("unexpected decoded dimensions: %dx%d err=%v", w, h, err)
	}
	if _, _, err := DecodeImageDimensions([]byte("not an image")); err == nil {
		t.Fatal("expected decode error for invalid image bytes")
	}
}

func TestCoverScoringPrefersStandardLandscapeOverUltrawideBanner(t *testing.T) {
	standard169, ok := ScoreCandidateDimensions(1280, 720, "ymgal.jpg", 80)
	if !ok {
		t.Fatal("1280x720 must be eligible")
	}
	classic43, ok := ScoreCandidateDimensions(800, 600, "official.jpg", 85)
	if !ok {
		t.Fatal("800x600 must be eligible")
	}
	ultrawide3840, ok := ScoreCandidateDimensions(3840, 1240, "sgdb_hero.png", 95)
	if !ok {
		t.Fatal("3840x1240 banner must remain eligible as fallback")
	}
	if standard169 <= ultrawide3840 {
		t.Fatalf("expected 1280x720 score (%.1f) > 3840x1240 banner score (%.1f)", standard169, ultrawide3840)
	}

	merged := mergeCoverCandidates([]domain.CoverCandidate{
		{ID: "sgdb", Source: "SteamGridDB", Path: "/tmp/sgdb.png", Width: 3840, Height: 1240, Score: ultrawide3840},
		{ID: "official43", Source: "官网", Path: "/tmp/off43.jpg", Width: 800, Height: 600, Score: classic43},
		{ID: "ym169", Source: "月幕主图", Path: "/tmp/ym169.jpg", Width: 1280, Height: 720, Score: standard169},
	})
	if len(merged) != 3 {
		t.Fatalf("expected 3 merged candidates, got %d", len(merged))
	}
	if merged[0].ID != "ym169" {
		t.Fatalf("expected standard 16:9 candidate first, got %+v", merged)
	}
	if merged[1].ID != "official43" {
		t.Fatalf("expected classic 4:3 candidate ahead of 3.1:1 banner, got %+v", merged)
	}
	if merged[2].ID != "sgdb" {
		t.Fatalf("expected 3.1:1 banner kept as fallback at last rank, got %+v", merged)
	}
}

func TestCommunityTitleMatchGuard(t *testing.T) {
	if !IsReliableCommunityTitleMatch(0.58) {
		t.Fatal("0.58 should pass community threshold")
	}
	if IsReliableCommunityTitleMatch(0.57) || IsReliableCommunityTitleMatch(math.NaN()) || IsReliableCommunityTitleMatch(math.Inf(1)) {
		t.Fatal("scores below 0.58 or non-finite must fail")
	}

	htmlDoc := `<a href="https://lzacg.cc/123">Completely Unrelated Game</a><a href="https://lzacg.cc/456">CLANNAD</a>`
	articles := parseLzacgArticles(htmlDoc, "https://lzacg.cc", "CLANNAD")
	if len(articles) != 1 || articles[0].title != "CLANNAD" {
		t.Fatalf("expected only reliable CLANNAD match, got %+v", articles)
	}
}

func TestSummarizeCoverSearch(t *testing.T) {
	if s := SummarizeCoverSearch(0, []AttemptRecord{{OK: false}, {OK: false, HTTPStatus: 502}}); s.Status != SearchStatusNetworkError {
		t.Fatalf("expected network_error, got %+v", s)
	}
	if s := SummarizeCoverSearch(0, []AttemptRecord{{OK: true, HTTPStatus: 200}, {OK: false}}); s.Status != SearchStatusNoMatch {
		t.Fatalf("expected no_match, got %+v", s)
	}
	if s := SummarizeCoverSearch(2, []AttemptRecord{{OK: false}}); s.Status != SearchStatusCandidates {
		t.Fatalf("expected candidates, got %+v", s)
	}
}

func TestVersionedCacheAndCleanupPolicy(t *testing.T) {
	now := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
	root := t.TempDir()
	imgDir := filepath.Join(root, cacheDirCandidates)
	if err := os.MkdirAll(imgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fileA := filepath.Join(imgDir, "a.png")
	fileB := filepath.Join(imgDir, "b.png")
	corrupt := filepath.Join(imgDir, "corrupt.png")
	missing := filepath.Join(imgDir, "missing.png")
	pngData := makePNGBytes(64, 64)
	_ = os.WriteFile(fileA, pngData, 0o644)
	_ = os.WriteFile(fileB, pngData, 0o644)
	_ = os.WriteFile(corrupt, make([]byte, 500), 0o644)

	// Set fileA older than fileB so eviction targets fileA first unless in-use.
	oldTime := now.Add(-2 * time.Hour)
	_ = os.Chtimes(fileA, oldTime, oldTime)

	valid := FilterCachedCandidates(&CachedPayload{
		Version:   CoverCacheVersion,
		UpdatedAt: now.Add(-5 * time.Minute).Format(time.RFC3339),
		Candidates: []domain.CoverCandidate{
			{ID: "1", Path: fileA},
			{ID: "2", Path: missing},
			{ID: "3", Path: fileB},
			{ID: "4", Path: corrupt},
		},
	}, now, nil)
	if len(valid) != 2 {
		t.Fatalf("expected 2 valid existing candidates (corrupt excluded), got %+v", valid)
	}

	stale := FilterCachedCandidates(&CachedPayload{
		Version:    CoverCacheVersion,
		UpdatedAt:  now.Add(-CoverCacheTTL - time.Second).Format(time.RFC3339),
		Candidates: []domain.CoverCandidate{{ID: "1", Path: fileA}},
	}, now, nil)
	if len(stale) != 0 {
		t.Fatalf("expected expired cache rejected, got %+v", stale)
	}

	wrongVer := FilterCachedCandidates(&CachedPayload{
		Version:    CoverCacheVersion - 1,
		UpdatedAt:  now.Format(time.RFC3339),
		Candidates: []domain.CoverCandidate{{ID: "1", Path: fileA}},
	}, now, nil)
	if len(wrongVer) != 0 {
		t.Fatalf("expected incompatible cache version rejected, got %+v", wrongVer)
	}

	// CleanToLimit skips in-use fileA and deletes fileB (and corrupt).
	store := &CacheStore{
		Root:    root,
		IsInUse: func(p string) bool { return p == fileA },
	}
	_ = os.Remove(corrupt)
	res, err := store.CleanToLimit(int64(len(pngData)) + 10)
	if err != nil {
		t.Fatalf("CleanToLimit failed: %v", err)
	}
	if len(res.Deleted) != 1 || res.Deleted[0] != fileB {
		t.Fatalf("expected fileB deleted, got %+v", res)
	}
	if len(res.Skipped) != 1 || res.Skipped[0] != fileA || len(res.SkipReasons) != 1 || res.SkipReasons[0].Reason != "in-use" {
		t.Fatalf("expected fileA skipped as in-use, got %+v", res)
	}
}

func TestOrchestratorMultiSourceCapabilityAndCacheIsolation(t *testing.T) {
	landscapePNG := makePNGBytes(1920, 1080)
	portraitPNG := makePNGBytes(708, 1000)

	var communityHits atomic.Int32
	var steamHits atomic.Int32
	var failAll atomic.Bool

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failAll.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		switch r.URL.Path {
		case "/api/storesearch/":
			steamHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{"id": 324160, "name": "CLANNAD"},
					{"id": 999999, "name": "CLANNAD Demo"},
				},
			})
		case "/api/appdetails":
			steamHits.Add(1)
			appID := r.URL.Query().Get("appids")
			appType := "game"
			if appID == "999999" {
				appType = "demo"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				appID: map[string]any{
					"success": true,
					"data": map[string]any{
						"type":         appType,
						"name":         "CLANNAD",
						"header_image": srvURL + "/cdn/portrait.png",
					},
				},
			})
		case "/steam/apps/324160/library_hero.jpg":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(landscapePNG)
		case "/steam/apps/324160/capsule_616x353.jpg", "/steam/apps/324160/header.jpg", "/cdn/portrait.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(portraitPNG)
		case "/lzacg/":
			communityHits.Add(1)
			_, _ = w.Write([]byte(`<a href="` + srvURL + `/lzacg/123">CLANNAD</a>`))
		case "/lzacg/123":
			communityHits.Add(1)
			_, _ = w.Write([]byte(`<div class="article-content"><img src="` + srvURL + `/comm-hero.png"></div>`))
		case "/comm-hero.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(landscapePNG)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	nc := netclient.NewClient(netclient.Config{
		Version:        "2.0.0-test",
		DefaultTimeout: 2 * time.Second,
		MaxRetries:     0,
	})
	cache := &CacheStore{Root: t.TempDir()}
	orch := &Orchestrator{
		Client: nc,
		Cache:  cache,
		Steam:  &SteamCoverSource{Client: nc, StoreBaseURL: srv.URL, CDNBaseURL: srv.URL},
		VNDB:   &VNDBCoverSource{Client: nc, VNDB: &metadata.VNDBClient{Client: nc, BaseURL: srv.URL}},
		Bangumi: &BangumiCoverSource{Bangumi: &metadata.BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL}},
		Community: &CommunityCoverSource{
			Client:         nc,
			LzacgBaseURL:   srv.URL + "/lzacg",
			DLsiteBaseURL:  srv.URL + "/dlsite",
			TwoDFanBaseURL: srv.URL + "/2dfan",
		},
	}

	game := domain.Game{ID: "g1", Title: "CLANNAD"}

	// 1. Run with community disabled: zero community hits, Steam landscape hero returned, portrait rejected.
	settingsNoComm := domain.ProviderSettings{Disabled: []string{"community"}}
	cands, err := orch.FindCandidates(context.Background(), game, settingsNoComm, SearchOptions{})
	if err != nil {
		t.Fatalf("FindCandidates failed: %v", err)
	}
	if len(cands) != 1 || cands[0].ProviderID != "steam" || cands[0].Width != 1920 {
		t.Fatalf("expected 1 landscape Steam candidate, got %+v", cands)
	}
	if communityHits.Load() != 0 {
		t.Fatalf("expected 0 outbound community hits when disabled, got %d", communityHits.Load())
	}

	// 2. Disable Steam and enable community (without ForceRefresh):
	// cached Steam candidate must NOT be returned (zero cached hits for disabled provider!).
	settingsNoSteam := domain.ProviderSettings{Disabled: []string{"steam", "vndb", "bangumi"}}
	steamBefore := steamHits.Load()
	cands2, err := orch.FindCandidates(context.Background(), game, settingsNoSteam, SearchOptions{})
	if err != nil {
		t.Fatalf("FindCandidates with community failed: %v", err)
	}
	if steamHits.Load() != steamBefore {
		t.Fatalf("expected zero new steam hits when steam disabled")
	}
	if len(cands2) == 0 || cands2[0].ProviderID != "community" {
		t.Fatalf("expected community candidate and zero disabled steam cached hits, got %+v", cands2)
	}

	// 3. Total network failure with ForceRefresh returns network_error.
	failAll.Store(true)
	if _, err := orch.FindCandidates(context.Background(), game, domain.DefaultProviderSettings(), SearchOptions{ForceRefresh: true}); err == nil {
		t.Fatal("expected error when all external sources fail")
	}
}

func TestCoverCapabilityLeaksAndPathTraversalBlocked(t *testing.T) {
	var vndbHits atomic.Int32
	var steamExtHits atomic.Int32
	var srvURL string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/kana/vn":
			vndbHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{{
					"id":    "v1",
					"title": "CLANNAD",
					"extlinks": []map[string]string{
						{"url": srvURL + "/steam-ext/store.steampowered.com/app/1", "label": "Steam"},
					},
				}},
			})
		case "/steam-ext/store.steampowered.com/app/1":
			steamExtHits.Add(1)
			_, _ = w.Write([]byte("<html></html>"))
		default:
			_, _ = w.Write([]byte("<html></html>"))
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	nc := netclient.NewClient(netclient.Config{Version: "2.0.0-test", DefaultTimeout: 2 * time.Second})
	cache := &CacheStore{Root: t.TempDir()}

	// 1. CandidateImagePath must neutralize traversal in game.ID.
	candPath := cache.CandidateImagePath(domain.Game{ID: `..\..\evil`}, "https://example.test/a.jpg", "Steam")
	candDir := filepath.Join(cache.Root, cacheDirCandidates)
	rel, err := filepath.Rel(candDir, candPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		t.Fatalf("path traversal escaped cover-candidates: candPath=%q rel=%q err=%v", candPath, rel, err)
	}

	// 2. Lzacg slow pass must NOT hit VNDB when vndb image capability is off.
	comm := &CommunityCoverSource{
		Client:       nc,
		VNDB:         &metadata.VNDBClient{Client: nc, BaseURL: srv.URL},
		LzacgBaseURL: srv.URL + "/lzacg",
	}
	noVNDBImg := domain.ProviderSettings{CapabilityOff: map[string][]domain.MetadataCapability{"vndb": {domain.CapabilityImage}}}
	comm.FindLzacgCandidates(context.Background(), domain.Game{ID: "g1", Title: "CLANNAD"}, false, noVNDBImg, func(context.Context, string, string, float64, string) *domain.CoverCandidate { return nil }, func(AttemptRecord) {})
	if vndbHits.Load() != 0 {
		t.Fatalf("expected 0 VNDB hits when vndb image capability is off, got %d", vndbHits.Load())
	}

	// 3. VNDB official extlinks must NOT scrape Steam links when steam is disabled.
	vndbSrc := &VNDBCoverSource{Client: nc, VNDB: &metadata.VNDBClient{Client: nc, BaseURL: srv.URL}}
	noSteam := domain.ProviderSettings{Disabled: []string{"steam"}}
	vndbSrc.FindOfficialCandidates(context.Background(), domain.Game{ID: "g1", Title: "CLANNAD"}, noSteam, func(context.Context, string, string, float64, string) *domain.CoverCandidate { return nil }, func(AttemptRecord) {})
	if steamExtHits.Load() != 0 {
		t.Fatalf("expected 0 Steam extlink hits when steam is disabled, got %d", steamExtHits.Load())
	}
}
