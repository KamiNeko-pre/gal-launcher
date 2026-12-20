package cover

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

func TestYmGalAndSteamCrossLinkCoverSource(t *testing.T) {
	heroPNG := makePNGBytes(1920, 620)
	ymgalPNG := makePNGBytes(1280, 720)
	var steamHits atomic.Int32

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-1", "expires_in": 3600})
		case "/open/archive":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"game": map[string]any{
						"gid":         22374,
						"name":        "千恋＊万花",
						"chineseName": "千恋＊万花",
						"mainImg":     srv.URL + "/img/ymgal_main.png",
						"website": []map[string]any{
							{"title": "Steam", "link": "https://store.steampowered.com/app/1144400/"},
						},
					},
				},
			})
		case "/img/ymgal_main.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(ymgalPNG)
		case "/api/appdetails":
			steamHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"1144400": map[string]any{
					"success": true,
					"data": map[string]any{
						"type": "game",
						"name": "千恋＊万花",
					},
				},
			})
		case "/steam/apps/1144400/library_hero_2x.jpg":
			steamHits.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test"})
	cache := &CacheStore{Root: t.TempDir()}
	steamSrc := &SteamCoverSource{Client: nc, StoreBaseURL: srv.URL, CDNBaseURL: srv.URL}
	ymgalClient := &metadata.YmGalClient{Client: nc, BaseURL: srv.URL}
	orch := &Orchestrator{
		Client: nc,
		Cache:  cache,
		YmGal:  &YmGalCoverSource{Client: nc, YmGal: ymgalClient, Steam: steamSrc},
	}

	game := domain.Game{
		ID:               "g-senren",
		Title:            "千恋＊万花",
		MetadataSource:   "ymgal",
		MetadataSourceID: "22374",
	}

	// Both ymgal + steam enabled -> returns both 月幕主图 (1280x720) and cross-linked Steam 1920x620 hero!
	cands, err := orch.FindCandidates(context.Background(), game, domain.ProviderSettings{
		Disabled: []string{"vndb", "bangumi", "community", "steamgriddb"},
	}, SearchOptions{ForceRefresh: true})
	if err != nil {
		t.Fatalf("FindCandidates failed: %v", err)
	}
	foundYmGal := false
	foundSteamHero := false
	for _, c := range cands {
		if c.Source == "月幕主图" && c.Width == 1280 && c.Height == 720 {
			foundYmGal = true
		}
		if c.Source == "Steam" && c.Width == 1920 && c.Height == 620 {
			foundSteamHero = true
		}
	}
	if !foundYmGal || !foundSteamHero {
		t.Fatalf("expected both 月幕主图 and Steam 1920x620 hero, got %+v", cands)
	}

	// Disable steam -> cross-link MUST NOT call Steam (zero leak)
	steamHits.Store(0)
	candsNoSteam, err := orch.FindCandidates(context.Background(), game, domain.ProviderSettings{
		Disabled: []string{"vndb", "bangumi", "community", "steam", "steamgriddb"},
	}, SearchOptions{ForceRefresh: true})
	if err != nil {
		t.Fatalf("FindCandidates without steam failed: %v", err)
	}
	if steamHits.Load() != 0 {
		t.Fatalf("disabled steam leaked %d outbound calls via ymgal cross-link", steamHits.Load())
	}
	if len(candsNoSteam) == 0 || candsNoSteam[0].Source != "月幕主图" {
		t.Fatalf("expected 月幕主图 only when steam disabled, got %+v", candsNoSteam)
	}
}

func TestSteamGridDBCoverSource(t *testing.T) {
	heroPNG := makePNGBytes(1920, 620)
	var hits atomic.Int32
	var seenAuth string

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/api/v2/heroes/steam/1144400":
			seenAuth = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": []map[string]any{
					{"id": 1, "url": srv.URL + "/sgdb/hero.png", "width": 1920, "height": 620, "score": 9},
					{"id": 2, "url": srv.URL + "/sgdb/epilepsy.png", "width": 1920, "height": 620, "score": 99, "epilepsy": true},
				},
			})
		case "/sgdb/hero.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test"})
	orch := &Orchestrator{
		Client:      nc,
		Cache:       &CacheStore{Root: t.TempDir()},
		SteamGridDB: &SteamGridDBCoverSource{Client: nc, BaseURL: srv.URL},
	}
	game := domain.Game{ID: "g-sgdb", Title: "Senren Banka", MetadataSource: "steam", MetadataSourceID: "1144400"}

	// Empty API key -> ZERO outbound requests
	emptyRes, err := orch.FindCandidates(context.Background(), game, domain.ProviderSettings{
		Disabled: []string{"vndb", "ymgal", "bangumi", "steam", "community"},
	}, SearchOptions{ForceRefresh: true})
	if err != nil {
		t.Fatalf("unexpected err with empty sgdb key: %v", err)
	}
	if hits.Load() != 0 || len(emptyRes) != 0 {
		t.Fatalf("expected 0 hits when SteamGridDB key empty, got hits=%d res=%+v", hits.Load(), emptyRes)
	}

	// Configured API key -> fetches non-epilepsy hero with Bearer header
	res, err := orch.FindCandidates(context.Background(), game, domain.ProviderSettings{
		Disabled:          []string{"vndb", "ymgal", "bangumi", "steam", "community"},
		SteamGridDBAPIKey: "my-free-sgdb-key",
	}, SearchOptions{ForceRefresh: true})
	if err != nil {
		t.Fatalf("sgdb search failed: %v", err)
	}
	if seenAuth != "Bearer my-free-sgdb-key" {
		t.Fatalf("unexpected Authorization header: %q", seenAuth)
	}
	if len(res) != 1 || res[0].Source != "SteamGridDB" || res[0].ProviderID != "steamgriddb" || res[0].Width != 1920 || res[0].Height != 620 {
		t.Fatalf("unexpected sgdb candidates: %+v", res)
	}
}
