package cover

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

func TestIdentityEnrichedConcurrentFanOut_SGDBGridsIGDBCnGalOfficial(t *testing.T) {
	heroPNG := makePNGBytes(1920, 620)
	gridPNG := makePNGBytes(920, 430)
	artPNG := makePNGBytes(1920, 1080)
	bgPNG := makePNGBytes(1600, 900)
	kvPNG := makePNGBytes(1280, 720)

	var vndbCalls atomic.Int32
	var igdbTokenCalls atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/kana/vn":
			vndbCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"id":       "v29999",
						"title":    "Jewelry Hearts Academia",
						"alttitle": "ジュエリー・ハーツ・アカデミア",
						"titles": []map[string]any{
							{"title": "宝石心学院", "lang": "zh-Hans"},
							{"title": "Jewelry Hearts Academia", "lang": "en", "latin": "Jewelry Hearts Academia"},
						},
						"screenshots": []map[string]any{
							{"url": srv.URL + "/img/vndb_ss.png"},
						},
						"extlinks": []map[string]any{
							{"url": "https://store.steampowered.com/app/2345670/", "label": "Steam", "name": "steam"},
							{"url": srv.URL + "/official/index.html", "label": "Official website", "name": "website"},
						},
					},
				},
			})
		case r.URL.Path == "/official/index.html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><meta property="og:image" content="` + srv.URL + `/img/official_kv.png"></head></html>`))
		case r.URL.Path == "/api/v2/heroes/steam/2345670":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data":    []map[string]any{{"id": 11, "url": srv.URL + "/img/sgdb_hero.png", "width": 1920, "height": 620, "score": 12}},
			})
		case r.URL.Path == "/api/v2/grids/steam/2345670":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data":    []map[string]any{{"id": 12, "url": srv.URL + "/img/sgdb_grid.png", "width": 920, "height": 430, "score": 8}},
			})
		case r.URL.Path == "/oauth2/token":
			igdbTokenCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-igdb", "expires_in": 3600})
		case r.URL.Path == "/v4/games":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":   777,
					"name": "Jewelry Hearts Academia",
					"artworks": []map[string]any{
						{"image_id": "art777", "width": 1920, "height": 1080},
					},
					"screenshots": []map[string]any{
						{"image_id": "ss777", "width": 1280, "height": 720},
					},
				},
			})
		case r.URL.Path == "/api/home/Search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"pagedResultDto": map[string]any{
					"data": []map[string]any{
						{"entry": map[string]any{"id": 888, "name": "宝石心学院", "mainImage": srv.URL + "/img/cngal_bg.png"}},
					},
				},
			})
		case r.URL.Path == "/api/entries/GetEntryView/888":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                888,
				"name":              "宝石心学院",
				"backgroundPicture": srv.URL + "/img/cngal_bg.png",
			})
		case r.URL.Path == "/img/sgdb_hero.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroPNG)
		case r.URL.Path == "/img/sgdb_grid.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(gridPNG)
		case r.URL.Path == "/igdb/art777.jpg" || r.URL.Path == "/igdb/ss777.jpg":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(artPNG)
		case r.URL.Path == "/img/cngal_bg.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(bgPNG)
		case r.URL.Path == "/img/official_kv.png" || r.URL.Path == "/img/vndb_ss.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(kvPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test"})
	orch := &Orchestrator{
		Client:      nc,
		Cache:       &CacheStore{Root: t.TempDir()},
		VNDB:        &VNDBCoverSource{Client: nc, VNDB: &metadata.VNDBClient{Client: nc, BaseURL: srv.URL}},
		SteamGridDB: &SteamGridDBCoverSource{Client: nc, BaseURL: srv.URL},
		IGDB:        &IGDBCoverSource{Client: nc, AuthURL: srv.URL + "/oauth2/token", APIBaseURL: srv.URL + "/v4", ImageBaseURL: srv.URL + "/igdb"},
		CnGal:       &CnGalCoverSource{Client: nc, BaseURL: srv.URL},
	}

	// Input only has Chinese title — identity resolution must unlock Steam AppID (for SGDB hero+wide grid),
	// English title (for IGDB artwork), and official homepage key visual in the main wave.
	game := domain.Game{ID: "g-jha", Title: "宝石心学院"}
	cands, err := orch.FindCandidates(context.Background(), game, domain.ProviderSettings{
		Disabled:          []string{"bangumi", "community", "ymgal", "steam"},
		SteamGridDBAPIKey: "sgdb-key",
		IGDBClientID:      "igdb-id",
		IGDBClientSecret:  "igdb-secret",
	}, SearchOptions{ForceRefresh: true})
	if err != nil {
		t.Fatalf("FindCandidates failed: %v", err)
	}

	seen := make(map[string]bool)
	for _, c := range cands {
		seen[c.Source] = true
	}
	for _, want := range []string{"SteamGridDB", "SteamGridDB 宽卡", "IGDB 原画", "CnGal 资料站", "官网主视觉", "VNDB截图"} {
		if !seen[want] {
			t.Fatalf("expected source %q in candidates, got %+v", want, cands)
		}
	}
	// Clean hero/artwork should rank ahead of VNDB dialogue screenshots.
	firstIdx := func(src string) int {
		for i, c := range cands {
			if c.Source == src {
				return i
			}
		}
		return 999
	}
	if firstIdx("SteamGridDB") > firstIdx("VNDB截图") || firstIdx("IGDB 原画") > firstIdx("VNDB截图") || firstIdx("官网主视觉") > firstIdx("VNDB截图") {
		t.Fatalf("expected clean hero/artwork/official visual ranked ahead of VNDB截图, got %+v", cands)
	}
	if igdbTokenCalls.Load() != 1 {
		t.Fatalf("expected cached Twitch OAuth token (1 call), got %d", igdbTokenCalls.Load())
	}
	if vndbCalls.Load() > 2 {
		t.Fatalf("expected VNDB search reused from identity pass without duplicate search wave, got %d calls", vndbCalls.Load())
	}
}

func TestGatewayFastPathAndAutomaticLocalFallback(t *testing.T) {
	heroPNG := makePNGBytes(1920, 620)
	localPNG := makePNGBytes(1280, 720)
	var gatewayMode atomic.Int32 // 0=ok, 1=500
	var localHits atomic.Int32

	var gwSrv *httptest.Server
	gwSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":           true,
				"version":      "1.0.0",
				"capabilities": map[string]bool{"steamGridDB": true, "igdb": true, "cngal": true},
				"cache":        map[string]int{"entries": 42, "assets": 120},
			})
		case "/v1/covers/search":
			if r.Header.Get("Authorization") != "Bearer secret-tok" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if gatewayMode.Load() == 1 {
				http.Error(w, "upstream down", http.StatusServiceUnavailable)
				return
			}
			_ = json.NewEncoder(w).Encode(GatewaySearchResponse{
				Cached: true,
				TookMs: 12,
				Candidates: []GatewayCandidate{
					{ID: "1", Title: "h1", Source: "SteamGridDB", ProviderID: "steamgriddb", Width: 1920, Height: 620, Score: 320, ImageURL: "/v1/covers/asset/h1.png"},
					{ID: "2", Title: "h2", Source: "IGDB 原画", ProviderID: "igdb", Width: 1920, Height: 620, Score: 310, ImageURL: "/v1/covers/asset/h2.png"},
					{ID: "3", Title: "h3", Source: "CnGal 资料站", ProviderID: "cngal", Width: 1920, Height: 620, Score: 300, ImageURL: "/v1/covers/asset/h3.png"},
				},
			})
		case "/v1/covers/asset/h1.png", "/v1/covers/asset/h2.png", "/v1/covers/asset/h3.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gwSrv.Close()

	var localSrv *httptest.Server
	localSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		localHits.Add(1)
		switch r.URL.Path {
		case "/api/home/Search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"pagedResultDto": map[string]any{
					"data": []map[string]any{{"entry": map[string]any{"id": 9, "name": "测试作品", "mainImage": localSrv.URL + "/local.png"}}},
				},
			})
		case "/api/entries/GetEntryView/9":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 9, "name": "测试作品", "mainPicture": localSrv.URL + "/local.png"})
		case "/local.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(localPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer localSrv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test"})

	// 1. Health probe succeeds and exposes server capabilities.
	health, err := ProbeGatewayHealth(context.Background(), nc, gwSrv.URL, "secret-tok")
	if err != nil || !health.OK || !health.Capabilities["steamGridDB"] || health.CachedEntries != 42 {
		t.Fatalf("unexpected gateway health: %+v err=%v", health, err)
	}

	orch := &Orchestrator{
		Client:         nc,
		Cache:          &CacheStore{Root: t.TempDir()},
		Gateway:        &GatewayCoverSource{Client: nc},
		CnGal:          &CnGalCoverSource{Client: nc, BaseURL: localSrv.URL},
		OverallTimeout: 8 * time.Second,
	}
	settings := domain.ProviderSettings{
		Disabled:          []string{"vndb", "ymgal", "bangumi", "steam", "community"},
		CoverGatewayURL:   gwSrv.URL,
		CoverGatewayToken: "secret-tok",
	}
	game := domain.Game{ID: "g-gw", Title: "测试作品"}

	// 2. Gateway returns 3 candidates -> fast path succeeds with 0 local hits.
	cands, err := orch.FindCandidates(context.Background(), game, settings, SearchOptions{ForceRefresh: true})
	if err != nil || len(cands) != 3 {
		t.Fatalf("expected 3 gateway candidates, got %d err=%v", len(cands), err)
	}
	if localHits.Load() != 0 {
		t.Fatalf("expected 0 local fallback hits when gateway served >=3 candidates, got %d", localHits.Load())
	}

	// 3. Gateway goes 503 -> automatically falls back to local CnGal without failing user.
	gatewayMode.Store(1)
	fallbackCands, err := orch.FindCandidates(context.Background(), game, settings, SearchOptions{ForceRefresh: true})
	if err != nil || len(fallbackCands) == 0 || !strings.Contains(fallbackCands[0].Source, "CnGal") {
		t.Fatalf("expected automatic local fallback to CnGal on gateway 503, got %+v err=%v", fallbackCands, err)
	}
	if localHits.Load() == 0 {
		t.Fatal("expected local fallback to be called when gateway failed")
	}
}

func TestWebSearchFallbackOnlyRunsWhenKeysConfiguredAndArtworkScarce(t *testing.T) {
	wpPNG := makePNGBytes(1920, 1080)
	var braveHits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/brave":
			braveHits.Add(1)
			if r.Header.Get("X-Subscription-Token") != "brave-tok" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"title": "Rare VN Wallpaper", "properties": map[string]any{"url": srv.URL + "/wp.png", "width": 1920, "height": 1080}},
				},
			})
		case "/wp.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(wpPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test"})
	orch := &Orchestrator{
		Client:    nc,
		Cache:     &CacheStore{Root: t.TempDir()},
		WebSearch: &WebSearchCoverSource{Client: nc, BraveEndpoint: srv.URL + "/brave"},
	}
	game := domain.Game{ID: "g-rare", Title: "Rare Unlisted VN"}

	// No key configured -> zero outbound requests.
	_, _ = orch.FindCandidates(context.Background(), game, domain.ProviderSettings{
		Disabled: []string{"vndb", "ymgal", "bangumi", "steam", "cngal", "steamgriddb", "igdb"},
	}, SearchOptions{ForceRefresh: true})
	if braveHits.Load() != 0 {
		t.Fatalf("expected 0 brave hits without API key, got %d", braveHits.Load())
	}

	// Key configured & 0 structured artwork -> fallback triggers and downloads 1920x1080 wallpaper.
	cands, err := orch.FindCandidates(context.Background(), game, domain.ProviderSettings{
		Disabled:          []string{"vndb", "ymgal", "bangumi", "steam", "cngal", "steamgriddb", "igdb"},
		BraveSearchAPIKey: "brave-tok",
	}, SearchOptions{ForceRefresh: true})
	if err != nil || len(cands) != 1 || cands[0].Source != "官方图搜" || cands[0].Width != 1920 {
		t.Fatalf("expected Brave fallback wallpaper, got %+v err=%v", cands, err)
	}
}
