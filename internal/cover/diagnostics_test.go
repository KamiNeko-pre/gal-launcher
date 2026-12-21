package cover

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
