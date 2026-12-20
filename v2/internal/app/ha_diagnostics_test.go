package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/cover"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/integration"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

type capturedEvent struct {
	name string
	data any
}

type capturingEmitter struct {
	mu     sync.Mutex
	events []capturedEvent
}

func (e *capturingEmitter) Emit(name string, data ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var payload any
	if len(data) > 0 {
		payload = data[0]
	}
	e.events = append(e.events, capturedEvent{name: name, data: payload})
}

func (e *capturingEmitter) last(name string) (any, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := len(e.events) - 1; i >= 0; i-- {
		if e.events[i].name == name {
			return e.events[i].data, true
		}
	}
	return nil, false
}

func TestCoverAndMetadataDiagnosticsEventsAndNoSilentSwallowing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test", DefaultTimeout: 2 * time.Second, MaxRetries: 0})
	emitter := &capturingEmitter{}
	tmp := t.TempDir()
	c, err := app.NewContainer(app.Config{
		UserDataDir:      tmp,
		SkipStartupAsync: true,
		Emitter:          emitter,
		NetClient:        nc,
		MetadataService: &metadata.Service{
			VNDB: &metadata.VNDBClient{Client: nc, BaseURL: srv.URL},
		},
		CoverSources: &cover.Orchestrator{
			Client: nc,
			Cache:  &cover.CacheStore{Root: filepath.Join(tmp, "cache")},
			VNDB:   &cover.VNDBCoverSource{Client: nc, VNDB: &metadata.VNDBClient{Client: nc, BaseURL: srv.URL}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	ctx := context.Background()
	if err := c.Repo.UpsertGame(ctx, domain.Game{
		ID: "g-ha", Title: "Test VN", Status: domain.StatusNotStarted, Tags: []string{},
		CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Cover search failure emits cover:searchDiagnostics and returns structured [ERR:RATE_LIMITED:rate_limited]
	if _, err := c.CoverSvc.FindCoverCandidates("g-ha", true); err == nil || !strings.Contains(err.Error(), "[ERR:RATE_LIMITED:rate_limited]") {
		t.Fatalf("expected structured rate_limited DomainError, got %v", err)
	}
	rawCovDiag, ok := emitter.last("cover:searchDiagnostics")
	if !ok {
		t.Fatal("expected cover:searchDiagnostics emitted")
	}
	covDiag := rawCovDiag.(domain.SearchDiagnosticsEvent)
	if covDiag.GameID != "g-ha" || covDiag.Scope != "cover" || len(covDiag.FailedSources) == 0 {
		t.Fatalf("unexpected cover diagnostics: %+v", covDiag)
	}

	// 2. ApplyCover rejects nonexistent local file and empty path
	if _, err := c.CoverSvc.ApplyCover("g-ha", ""); err == nil {
		t.Fatal("expected error for empty cover path")
	}
	if _, err := c.CoverSvc.ApplyCover("g-ha", filepath.Join(tmp, "missing-cover.png")); err == nil {
		t.Fatal("expected error for missing local cover file")
	}

	// 3. Metadata search failure emits metadata:searchDiagnostics and returns structured error
	if _, err := c.MetadataSvc.SearchMetadataCandidates("g-ha", "Test VN"); err == nil || !strings.Contains(err.Error(), "[ERR:RATE_LIMITED:rate_limited]") {
		t.Fatalf("expected structured rate_limited error on metadata search, got %v", err)
	}
	rawMetaDiag, ok := emitter.last("metadata:searchDiagnostics")
	if !ok {
		t.Fatal("expected metadata:searchDiagnostics emitted")
	}
	metaDiag := rawMetaDiag.(domain.SearchDiagnosticsEvent)
	if metaDiag.GameID != "g-ha" || metaDiag.Scope != "metadata" || len(metaDiag.FailedSources) == 0 {
		t.Fatalf("unexpected metadata diagnostics: %+v", metaDiag)
	}

	// 4. ApplyMetadataPatch with Hydrate:true must not silently fall back when hydration fails
	_, err = c.MetadataSvc.ApplyMetadataPatch(app.ApplyMetadataPatchRequest{
		GameID:   "g-ha",
		Source:   "vndb",
		SourceID: "v17",
		Mode:     "rebind",
		Hydrate:  true,
		Patch:    &app.PickedLaunchFile{Title: "Preview"},
	})
	if err == nil {
		t.Fatal("expected ApplyMetadataPatch with Hydrate=true to surface hydration error")
	}

	// 5. RetranslateDescription must return error when translation fails or description is empty
	// srv returns 429 for translation provider -> RefreshTranslation produces TranslationFailed
	c.Metadata.Translator = &metadata.Translator{
		Primary:  &metadata.GoogleTranslateProvider{Client: nc, BaseURL: srv.URL},
		Fallback: &metadata.MyMemoryTranslateProvider{Client: nc, BaseURL: srv.URL},
	}
	if _, err := c.MetadataSvc.RetranslateDescription("g-ha"); err == nil || !strings.Contains(err.Error(), "empty_description") {
		t.Fatalf("expected empty_description validation error, got %v", err)
	}
	origDesc := "Original English story."
	prevZh := "保留的旧译文"
	_, _ = c.Repo.PatchGame(ctx, "g-ha", domain.GamePatch{
		Mode:                domain.PatchModeManual,
		DescriptionOriginal: &origDesc,
		DescriptionZh:       &prevZh,
	})
	if _, err := c.MetadataSvc.RetranslateDescription("g-ha"); err == nil || !strings.Contains(err.Error(), "translation_failed") {
		t.Fatalf("expected translation_failed error, got %v", err)
	}
	afterFail, _ := c.Repo.GetGame(ctx, "g-ha")
	if afterFail.DescriptionZh != prevZh || afterFail.TranslationStatus != domain.TranslationFailed {
		t.Fatalf("expected previous translation preserved with failed status, got %+v", afterFail)
	}

	// 6. LookupBangumiRating must surface 429 rate_limited error instead of returning (game, nil)
	c.Metadata.Bangumi = &metadata.BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL}
	oldScore := 8.8
	_, _ = c.Repo.PatchGame(ctx, "g-ha", domain.GamePatch{Mode: domain.PatchModeSystem, BgmScore: &oldScore})
	if _, err := c.MetadataSvc.LookupBangumiRating("g-ha"); err == nil || !strings.Contains(err.Error(), "[ERR:RATE_LIMITED:rate_limited]") {
		t.Fatalf("expected structured rate_limited error from LookupBangumiRating, got %v", err)
	}
	afterBgmFail, _ := c.Repo.GetGame(ctx, "g-ha")
	if afterBgmFail.BgmScore == nil || *afterBgmFail.BgmScore != oldScore || afterBgmFail.BgmRatingStatus != domain.BgmRatingRateLimited {
		t.Fatalf("expected bgm score preserved and rate_limited status persisted, got %+v", afterBgmFail)
	}
}

func TestIntegrationValidationImportDropAndLaunchDiagnostics(t *testing.T) {
	tmp := t.TempDir()
	c, err := app.NewContainer(app.Config{
		UserDataDir:      tmp,
		SkipStartupAsync: true,
		Emitter:          &capturingEmitter{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	// 1. ValidateEnhancementTool returns structured error instead of (nil, nil)
	if _, err := c.Integration.ValidateEnhancementTool(domain.ToolLocaleEmulator, filepath.Join(tmp, "LEProc.exe")); err == nil || !strings.Contains(err.Error(), "[ERR:") {
		t.Fatalf("expected structured validation error, got %v", err)
	}

	// 2. GetEnhancementTools surfaces broken configured custom path
	brokenLE := filepath.Join(tmp, "missing", "LEProc.exe")
	if _, err := c.Window.SetMachinePreferences(app.MachinePreferencesPatch{
		Integration: &domain.IntegrationSettings{LocaleEmulatorPath: brokenLE},
	}); err != nil {
		t.Fatal(err)
	}
	tools, err := c.Integration.GetEnhancementTools()
	if err != nil {
		t.Fatal(err)
	}
	if tools[0].Status != "not-installed" || tools[0].Error == "" || tools[0].ConfiguredPath != brokenLE {
		t.Fatalf("expected broken tool diagnosis on GetEnhancementTools, got %+v", tools[0])
	}

	// 3. ImportDroppedPaths rejects empty drops and reports diagnostic skipped items for unsupported files
	if _, err := c.Import.ImportDroppedPaths([]string{"", "   "}); err == nil || !strings.Contains(err.Error(), "import_dropped_empty") {
		t.Fatalf("expected import_dropped_empty validation error for empty drop, got %v", err)
	}
	txtFile := filepath.Join(tmp, "readme.txt")
	_ = os.WriteFile(txtFile, []byte("hello"), 0o644)
	dropRes, err := c.Import.ImportDroppedPaths([]string{txtFile})
	if err != nil {
		t.Fatalf("expected structured skipped diagnostic for unsupported file, got err=%v", err)
	}
	if len(dropRes.Games) != 0 || dropRes.ScanResult == nil || len(dropRes.ScanResult.Items) != 1 ||
		dropRes.ScanResult.Items[0].Status != "skipped" ||
		len(dropRes.ScanResult.Items[0].Issues) != 1 ||
		dropRes.ScanResult.Items[0].Issues[0].Code != "unsupported-extension" {
		t.Fatalf("expected skipped/unsupported-extension diagnostic item, got %+v", dropRes)
	}

	// 4. ImportGames rejects empty-everything item, yet allows wishlist creation with title only
	if _, err := c.Import.ImportGames([]app.PickedLaunchFile{{Title: ""}}); err == nil {
		t.Fatal("expected error importing item with empty title, executable, and ISO")
	}
	wishImported, err := c.Import.ImportGames([]app.PickedLaunchFile{{Title: "Wishlist Title Only"}})
	if err != nil || len(wishImported) != 1 || wishImported[0].Title != "Wishlist Title Only" {
		t.Fatalf("expected wishlist title-only ImportGames to succeed, got %+v err=%v", wishImported, err)
	}

	// 5. LaunchGame surfaces clear details for wishlist & archived games
	ctx := context.Background()
	_ = c.Repo.UpsertGame(ctx, domain.Game{
		ID: "g-wish", Title: "Wish", Status: domain.StatusWantToPlay, Tags: []string{},
		CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	})
	wishRes, err := c.Session.LaunchGame("g-wish", nil)
	if err != nil || wishRes.Launched || !strings.Contains(wishRes.Details, "愿望单") {
		t.Fatalf("expected wishlist launch detail, got %+v err=%v", wishRes, err)
	}

	_ = c.Repo.UpsertGame(ctx, domain.Game{
		ID: "g-arch", Title: "Archived", Archived: true, Status: domain.StatusCompleted, Tags: []string{},
		CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	})
	archRes, err := c.Session.LaunchGame("g-arch", nil)
	if err != nil || archRes.Launched || !strings.Contains(archRes.Details, "封存") {
		t.Fatalf("expected archived launch detail, got %+v err=%v", archRes, err)
	}

	// 6. TestCloudSyncConnection does not report fake OK when WebDAV returns 500 on List("games")
	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "games") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if r.Method == "PROPFIND" {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer davSrv.Close()

	testRes, err := c.Backup.TestCloudSyncConnection(domain.SaveCloudSyncSettingsRequest{
		Provider:       "webdav",
		WebDAVURL:      davSrv.URL,
		WebDAVUsername: "u",
		WebDAVPassword: "p",
	})
	if err != nil {
		t.Fatal(err)
	}
	if testRes.OK {
		t.Fatalf("expected TestCloudSyncConnection OK=false when List(games) returns 500, got %+v", testRes)
	}
	_ = integration.ToolDefinitions
	_ = json.Marshal
}
