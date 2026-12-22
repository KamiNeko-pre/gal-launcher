package cover

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

func TestFindCandidatesWithDiagnostics_ClassifiesAllFailedRateLimitAuthDisabledAndPartial(t *testing.T) {
	heroPNG := makePNGBytes(1920, 620)
	var mode string

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "rate_limit":
			w.WriteHeader(http.StatusTooManyRequests)
		case "auth_fail":
			w.WriteHeader(http.StatusUnauthorized)
		case "partial":
			switch r.URL.Path {
			case "/kana/vn":
				w.WriteHeader(http.StatusTooManyRequests)
			case "/api/storesearch/":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"items": []map[string]any{{"id": 324160, "name": "CLANNAD"}},
				})
			case "/api/appdetails":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"324160": map[string]any{
						"success": true,
						"data":    map[string]any{"type": "game", "name": "CLANNAD"},
					},
				})
			case "/steam/apps/324160/library_hero.jpg":
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(heroPNG)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	nc := netclient.NewClient(netclient.Config{
		Version:        "test",
		DefaultTimeout: 2 * time.Second,
		MaxRetries:     0,
	})
	orch := &Orchestrator{
		Client:      nc,
		Cache:       &CacheStore{Root: t.TempDir()},
		Steam:       &SteamCoverSource{Client: nc, StoreBaseURL: srvURL, CDNBaseURL: srvURL},
		VNDB:        &VNDBCoverSource{Client: nc, VNDB: &metadata.VNDBClient{Client: nc, BaseURL: srvURL}},
		SteamGridDB: &SteamGridDBCoverSource{Client: nc, BaseURL: srvURL},
	}

	game := domain.Game{ID: "g-diag", Title: "CLANNAD", MetadataSource: "steam", MetadataSourceID: "324160"}

	// 1. All image providers disabled -> ErrValidation:provider_disabled
	allOff := domain.ProviderSettings{
		Disabled: []string{"vndb", "ymgal", "bangumi", "steam", "community", "steamgriddb", "cngal", "igdb"},
	}
	_, diagOff, err := orch.FindCandidatesWithDiagnostics(context.Background(), game, allOff, SearchOptions{ForceRefresh: true})
	if err == nil {
		t.Fatal("expected error when all image providers are disabled")
	}
	if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrValidation {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	if len(diagOff.FailedSources) != 1 || diagOff.FailedSources[0].Status != "disabled" {
		t.Fatalf("expected disabled diagnostic, got %+v", diagOff)
	}

	// 2. Rate limited across active sources -> ErrRateLimited
	mode = "rate_limit"
	onlySteam := domain.ProviderSettings{Disabled: []string{"vndb", "ymgal", "bangumi", "community", "steamgriddb", "cngal", "igdb"}}
	_, diagRL, err := orch.FindCandidatesWithDiagnostics(context.Background(), game, onlySteam, SearchOptions{ForceRefresh: true})
	if err == nil {
		t.Fatal("expected rate_limited error")
	}
	if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrRateLimited {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
	if len(diagRL.FailedSources) == 0 || diagRL.FailedSources[0].Status != "rate_limited" {
		t.Fatalf("expected rate_limited diagnostic, got %+v", diagRL)
	}

	// 3. Auth failure on SteamGridDB -> ErrValidation (provider_auth_failed)
	mode = "auth_fail"
	onlySGDB := domain.ProviderSettings{
		Disabled:          []string{"vndb", "ymgal", "bangumi", "steam", "community", "cngal", "igdb"},
		SteamGridDBAPIKey: "bad-key",
	}
	_, diagAuth, err := orch.FindCandidatesWithDiagnostics(context.Background(), game, onlySGDB, SearchOptions{ForceRefresh: true})
	if err == nil {
		t.Fatal("expected auth_failed error")
	}
	if len(diagAuth.FailedSources) == 0 || diagAuth.FailedSources[0].Status != "auth_failed" {
		t.Fatalf("expected auth_failed diagnostic, got %+v", diagAuth)
	}

	// 4. Partial failure: VNDB returns 429 while Steam succeeds -> candidates returned + failedSources has VNDB
	mode = "partial"
	both := domain.ProviderSettings{Disabled: []string{"ymgal", "bangumi", "community", "steamgriddb", "cngal", "igdb"}}
	cands, diagPart, err := orch.FindCandidatesWithDiagnostics(context.Background(), game, both, SearchOptions{ForceRefresh: true})
	if err != nil {
		t.Fatalf("expected partial success without error, got %v", err)
	}
	if len(cands) == 0 {
		t.Fatal("expected Steam candidate despite VNDB 429")
	}
	if diagPart.SucceededSources == 0 || len(diagPart.FailedSources) == 0 || diagPart.FailedSources[0].Source != "VNDB" || diagPart.FailedSources[0].Status != "rate_limited" {
		t.Fatalf("expected VNDB rate_limited in partial diagnostics, got %+v", diagPart)
	}
}

func TestFindCandidatesWithDiagnostics_ImageCDNAllFailedNotDisguisedAsNoMatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/storesearch/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": 324160, "name": "CLANNAD"}},
			})
		case "/api/appdetails":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"324160": map[string]any{
					"success": true,
					"data":    map[string]any{"type": "game", "name": "CLANNAD"},
				},
			})
		default:
			if strings.HasPrefix(r.URL.Path, "/steam/apps/") {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test", DefaultTimeout: 2 * time.Second, MaxRetries: 0})
	orch := &Orchestrator{
		Client: nc,
		Cache:  &CacheStore{Root: t.TempDir()},
		Steam:  &SteamCoverSource{Client: nc, StoreBaseURL: srv.URL, CDNBaseURL: srv.URL},
	}
	game := domain.Game{ID: "g-cdn-fail", Title: "CLANNAD", MetadataSource: "steam", MetadataSourceID: "324160"}
	onlySteam := domain.ProviderSettings{Disabled: []string{"vndb", "ymgal", "bangumi", "community", "steamgriddb", "cngal", "igdb"}}

	_, diag, err := orch.FindCandidatesWithDiagnostics(context.Background(), game, onlySteam, SearchOptions{ForceRefresh: true})
	if err == nil {
		t.Fatal("expected network error when search API succeeded (200) but all candidate image CDN downloads failed (502)")
	}
	if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNetwork {
		t.Fatalf("expected ErrNetwork, got %v", err)
	}
	if len(diag.FailedSources) == 0 || !strings.Contains(diag.FailedSources[0].Message, "图片下载失败") {
		t.Fatalf("expected image download failure diagnostic, got %+v", diag)
	}
}

func TestFindCandidatesWithDiagnostics_Corrupt200BodyAndCorruptCacheRefetch(t *testing.T) {
	heroPNG := makePNGBytes(1920, 620)
	serveValid := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/storesearch/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": 324160, "name": "CLANNAD"}},
			})
		case "/api/appdetails":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"324160": map[string]any{
					"success": true,
					"data":    map[string]any{"type": "game", "name": "CLANNAD"},
				},
			})
		case "/steam/apps/324160/library_hero.jpg":
			if !serveValid {
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte("<html>not an image</html>"))
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroPNG)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test", DefaultTimeout: 2 * time.Second, MaxRetries: 0})
	cache := &CacheStore{Root: t.TempDir()}
	orch := &Orchestrator{
		Client: nc,
		Cache:  cache,
		Steam:  &SteamCoverSource{Client: nc, StoreBaseURL: srv.URL, CDNBaseURL: srv.URL},
	}
	game := domain.Game{ID: "g-corrupt", Title: "CLANNAD", MetadataSource: "steam", MetadataSourceID: "324160"}
	onlySteam := domain.ProviderSettings{Disabled: []string{"vndb", "ymgal", "bangumi", "community", "steamgriddb", "cngal", "igdb"}}

	// 1. HTTP 200 with HTML body must NOT record OK=true or write empty/poisoned positive cache.
	_, diag, err := orch.FindCandidatesWithDiagnostics(context.Background(), game, onlySteam, SearchOptions{ForceRefresh: true})
	if err == nil {
		t.Fatal("expected error when image endpoint returns HTTP 200 HTML instead of image")
	}
	if len(diag.FailedSources) == 0 || !strings.Contains(diag.FailedSources[0].Message, "图片下载失败") {
		t.Fatalf("expected parse failure diagnostic, got %+v", diag)
	}

	// 2. Plant a non-empty corrupt cached file at the deterministic destination and verify automatic re-fetch.
	dest := cache.CandidateImagePath(game, srv.URL+"/steam/apps/324160/library_hero.jpg", "Steam Hero")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("corrupt-cached-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	serveValid = true
	cands, _, err := orch.FindCandidatesWithDiagnostics(context.Background(), game, onlySteam, SearchOptions{ForceRefresh: false})
	if err != nil || len(cands) == 0 {
		t.Fatalf("expected corrupt cached image to be re-fetched cleanly, got cands=%d err=%v", len(cands), err)
	}
}

func TestFindCandidatesWithDiagnostics_LocalFallbackPreservesDiagAndSkipsCache(t *testing.T) {
	heroPNG := makePNGBytes(1280, 720)
	localDir := t.TempDir()
	localBg := filepath.Join(localDir, "bg.png")
	if err := os.WriteFile(localBg, heroPNG, 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test", DefaultTimeout: 2 * time.Second, MaxRetries: 0})
	cache := &CacheStore{Root: t.TempDir()}
	orch := &Orchestrator{
		Client:      nc,
		Cache:       cache,
		Gateway:     &GatewayCoverSource{Client: nc},
		Steam:       &SteamCoverSource{Client: nc, StoreBaseURL: srv.URL, CDNBaseURL: srv.URL},
		SteamGridDB: &SteamGridDBCoverSource{Client: nc, BaseURL: srv.URL},
	}
	game := domain.Game{ID: "g-local-fb", Title: "Test", BackgroundPath: localBg}

	// 1. All disabled + local fallback: must keep disabled diagnostic and NOT cache.
	allOff := domain.ProviderSettings{
		Disabled: []string{"vndb", "ymgal", "bangumi", "steam", "community", "steamgriddb", "cngal", "igdb"},
	}
	candsOff, diagOff, err := orch.FindCandidatesWithDiagnostics(context.Background(), game, allOff, SearchOptions{})
	if err != nil || len(candsOff) == 0 {
		t.Fatalf("expected local fallback returned cleanly, got cands=%d err=%v", len(candsOff), err)
	}
	if len(diagOff.FailedSources) == 0 || diagOff.FailedSources[0].Status != "disabled" {
		t.Fatalf("expected disabled diagnostic preserved alongside local fallback, got %+v", diagOff)
	}
	if len(cache.ReadCandidates(game)) != 0 {
		t.Fatal("local-only degraded result must NOT be cached")
	}

	// 2. Missing API key + local fallback: must keep auth_failed diagnostic and NOT cache.
	onlySGDBNoKey := domain.ProviderSettings{
		Disabled: []string{"vndb", "ymgal", "bangumi", "steam", "community", "cngal", "igdb"},
	}
	_, diagKey, err := orch.FindCandidatesWithDiagnostics(context.Background(), game, onlySGDBNoKey, SearchOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diagKey.FailedSources) == 0 || diagKey.FailedSources[0].Status != "auth_failed" {
		t.Fatalf("expected missing API key diagnostic preserved alongside local fallback, got %+v", diagKey)
	}
	if len(cache.ReadCandidates(game)) != 0 {
		t.Fatal("missing-key degraded result must NOT be cached")
	}

	// 3. Invalid gateway URL must emit explicit diagnostic.
	badGW := domain.ProviderSettings{
		Disabled:        []string{"vndb", "ymgal", "bangumi", "steam", "community", "steamgriddb", "cngal", "igdb"},
		CoverGatewayURL: "ftp://invalid-gateway.example",
	}
	_, diagGW, err := orch.FindCandidatesWithDiagnostics(context.Background(), game, badGW, SearchOptions{})
	if err != nil {
		t.Fatalf("unexpected error with local fallback: %v", err)
	}
	if len(diagGW.FailedSources) == 0 || diagGW.FailedSources[0].Source != "聚合网关" || !strings.Contains(diagGW.FailedSources[0].Message, "格式无效") {
		t.Fatalf("expected invalid gateway URL diagnostic, got %+v", diagGW)
	}
	if len(cache.ReadCandidates(game)) != 0 {
		t.Fatal("gateway-failed local-only result must NOT be cached")
	}
}
