package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

type captureEmitter struct {
	mu     sync.Mutex
	events []metaCapturedEvent
}

type metaCapturedEvent struct {
	name    string
	payload map[string]any
}

func (e *captureEmitter) Emit(name string, data ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ev := metaCapturedEvent{name: name}
	if len(data) > 0 {
		if m, ok := data[0].(map[string]any); ok {
			ev.payload = m
		}
	}
	e.events = append(e.events, ev)
}

func (e *captureEmitter) count(name string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, ev := range e.events {
		if ev.name == name {
			n++
		}
	}
	return n
}

func (e *captureEmitter) reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = nil
}

type filterCaptureDialogs struct {
	stubDialogs
	lastFilters []app.DialogFilter
}

func (d *filterCaptureDialogs) OpenFile(_ string, _ string, filters []app.DialogFilter) (string, error) {
	d.lastFilters = append([]app.DialogFilter(nil), filters...)
	return d.openFile, nil
}

func TestPickImageFiltersAndPickLaunchFileTitleFallback(t *testing.T) {
	tmp := t.TempDir()
	dlg := &filterCaptureDialogs{}
	c, err := app.NewContainer(app.Config{UserDataDir: filepath.Join(tmp, "ud"), Emitter: &captureEmitter{}, Dialogs: dlg, SkipStartupAsync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	// PickImage filter includes *.avif, *.ico, *.gif.
	_, _ = c.Import.PickImage()
	if len(dlg.lastFilters) == 0 {
		t.Fatal("expected dialog filter passed to OpenFile")
	}
	pat := strings.ToLower(dlg.lastFilters[0].Pattern)
	for _, ext := range []string{"*.avif", "*.ico", "*.gif", "*.png", "*.webp"} {
		if !strings.Contains(pat, ext) {
			t.Fatalf("PickImage filter %q missing %s", pat, ext)
		}
	}

	// Generic SiglusEngine.exe falls back to parent directory title.
	dlg.openFile = filepath.Join(tmp, "Summer Pockets", "SiglusEngine.exe")
	picked, err := c.Import.PickLaunchFile("")
	if err != nil || picked == nil || picked.Title != "Summer Pockets" {
		t.Fatalf("expected parent title 'Summer Pockets' for SiglusEngine.exe, got %+v err=%v", picked, err)
	}

	// Specific title exe preserves exe stem.
	dlg.openFile = filepath.Join(tmp, "Yuzusoft", "千恋万花.exe")
	picked2, err := c.Import.PickLaunchFile("")
	if err != nil || picked2 == nil || picked2.Title != "千恋万花" {
		t.Fatalf("expected exe title '千恋万花', got %+v err=%v", picked2, err)
	}
}

func TestMetadataQueueServiceEventsDismissAndApplyPatchClear(t *testing.T) {
	tmp := t.TempDir()
	ud := filepath.Join(tmp, "ud")
	em := &captureEmitter{}
	c, err := app.NewContainer(app.Config{UserDataDir: ud, Emitter: em, Dialogs: &stubDialogs{}, SkipStartupAsync: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, g := range []domain.Game{
		{ID: "g-unm", Title: "Unmatched", Status: domain.StatusNotStarted, Tags: []string{}},
		{ID: "g-fail", Title: "Failed", Status: domain.StatusNotStarted, Tags: []string{}},
		{
			ID:                       "g-rev",
			Title:                    "Review",
			Status:                   domain.StatusNotStarted,
			Tags:                     []string{},
			MetadataReviewCandidates: []domain.MetadataCandidate{{Source: "vndb", SourceID: "v1", Title: "Cand"}},
			MetadataReviewQueuedAt:   "2026-12-01T00:00:00Z",
		},
		{
			ID:                       "g-rev-rebind",
			Title:                    "RevRebind",
			Status:                   domain.StatusNotStarted,
			Tags:                     []string{},
			MetadataReviewCandidates: []domain.MetadataCandidate{{Source: "vndb", SourceID: "v3", Title: "Cand3"}},
			MetadataReviewQueuedAt:   "2026-12-01T00:00:00Z",
		},
		{
			ID:                       "g-manual",
			Title:                    "Manual",
			Status:                   domain.StatusNotStarted,
			Tags:                     []string{},
			MetadataReviewCandidates: []domain.MetadataCandidate{{Source: "vndb", SourceID: "v2", Title: "Old"}},
			MetadataReviewQueuedAt:   "2026-12-01T00:00:00Z",
		},
	} {
		if err := c.Repo.UpsertGame(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	for _, tk := range []domain.MetadataQueueTask{
		{ID: "g-unm", GameID: "g-unm", Status: domain.QueueStatusUnmatched},
		{ID: "g-fail", GameID: "g-fail", Status: domain.QueueStatusFailed, Error: &domain.MetadataQueueError{Message: "err"}},
		{ID: "g-rev", GameID: "g-rev", Status: domain.QueueStatusReview},
		{ID: "g-rev-rebind", GameID: "g-rev-rebind", Status: domain.QueueStatusReview},
		{ID: "g-manual", GameID: "g-manual", Status: domain.QueueStatusUnmatched},
	} {
		if err := c.Repo.SaveMetadataTask(ctx, tk); err != nil {
			t.Fatal(err)
		}
	}
	c.Shutdown(ctx)

	c2, err := app.NewContainer(app.Config{UserDataDir: ud, Emitter: em, Dialogs: &stubDialogs{}, SkipStartupAsync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Shutdown(ctx)

	// 1. ResolveMetadataReview with kind="dismiss" clears review candidates and emits progress.
	em.reset()
	resRev, err := c2.MetadataSvc.ResolveMetadataReview("g-rev", app.ResolveReviewPayload{Kind: "dismiss"})
	if err != nil || resRev.Status != string(domain.QueueStatusAutoCompleted) {
		t.Fatalf("ResolveMetadataReview(dismiss) failed: %+v err=%v", resRev, err)
	}
	if resRev.Game == nil || len(resRev.Game.MetadataReviewCandidates) != 0 || resRev.Game.MetadataReviewQueuedAt != "" {
		t.Fatalf("expected review candidates cleared, got %+v", resRev.Game)
	}
	if em.count("metadata:progress") == 0 {
		t.Fatal("expected metadata:progress emitted by ResolveMetadataReview")
	}

	// 2. ApplyMetadataPatch clears residual unmatched queue task & stale review candidates, emitting progress.
	em.reset()
	applied, err := c2.MetadataSvc.ApplyMetadataPatch(app.ApplyMetadataPatchRequest{
		GameID:   "g-manual",
		Source:   "vndb",
		SourceID: "v99",
		Mode:     "rebind",
		Patch:    &app.PickedLaunchFile{Title: "Bound Title"},
	})
	if err != nil {
		t.Fatalf("ApplyMetadataPatch failed: %v", err)
	}
	if len(applied.MetadataReviewCandidates) != 0 || applied.MetadataReviewQueuedAt != "" {
		t.Fatalf("expected stale review fields cleared by ApplyMetadataPatch, got %+v", applied)
	}
	if tk, ok := c2.MetaQueue.Get("g-manual"); !ok || tk.Status != domain.QueueStatusAutoCompleted {
		t.Fatalf("expected queue task for g-manual marked auto-completed, got %+v", tk)
	}
	if em.count("metadata:progress") == 0 {
		t.Fatal("expected metadata:progress emitted by ApplyMetadataPatch")
	}

	// 2b. Review task after ApplyMetadataPatch(rebind) is auto-completed and repeated ResolveMetadataReview(dismiss) is idempotent.
	if _, err := c2.MetadataSvc.ApplyMetadataPatch(app.ApplyMetadataPatchRequest{
		GameID:   "g-rev-rebind",
		Source:   "vndb",
		SourceID: "v3",
		Mode:     "rebind",
		Patch:    &app.PickedLaunchFile{Title: "Bound Review Title"},
	}); err != nil {
		t.Fatalf("ApplyMetadataPatch(review) failed: %v", err)
	}
	if tk, ok := c2.MetaQueue.Get("g-rev-rebind"); !ok || tk.Status != domain.QueueStatusAutoCompleted {
		t.Fatalf("expected review task marked auto-completed after ApplyMetadataPatch, got %+v", tk)
	}
	if idempRes, err := c2.MetadataSvc.ResolveMetadataReview("g-rev-rebind", app.ResolveReviewPayload{Kind: "dismiss"}); err != nil || idempRes.Status != string(domain.QueueStatusAutoCompleted) {
		t.Fatalf("expected idempotent ResolveMetadataReview(dismiss) on auto-completed task, got %+v err=%v", idempRes, err)
	}

	// 3. DismissMetadataTask single item & unknown item.
	if _, err := c2.MetadataSvc.DismissMetadataTask("missing-id"); err == nil {
		t.Fatal("expected error for unknown task ID")
	}
	em.reset()
	sum, err := c2.MetadataSvc.DismissMetadataTask("g-unm")
	if err != nil || sum.Unmatched != 0 {
		t.Fatalf("DismissMetadataTask(g-unm) failed: sum=%+v err=%v", sum, err)
	}
	if em.count("metadata:progress") == 0 {
		t.Fatal("expected metadata:progress emitted by DismissMetadataTask")
	}

	// 4. RetryMetadataFailures emits progress immediately before background worker runs.
	em.reset()
	retried, err := c2.MetadataSvc.RetryMetadataFailures()
	if err != nil || len(retried) != 1 || retried[0] != "g-fail" {
		t.Fatalf("RetryMetadataFailures failed: retried=%v err=%v", retried, err)
	}
	if em.count("metadata:progress") == 0 {
		t.Fatal("expected metadata:progress emitted by RetryMetadataFailures")
	}
}

func TestOpenBangumiSurfacesLookupAndNoMatchErrors(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode == "err_429" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if mode == "match" && strings.HasPrefix(r.URL.Path, "/search/subject/") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": 1,
				"list": []map[string]any{{
					"id":      172612,
					"name":    "千恋＊万花",
					"name_cn": "千恋＊万花",
					"rating":  map[string]any{"score": 6.8, "total": 7560},
				}},
			})
			return
		}
		if r.URL.Path == "/v0/search/subjects" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/search/subject/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"results": 0, "list": []any{}})
			return
		}
		_, _ = w.Write([]byte("<html></html>"))
	}))
	defer srv.Close()

	c, err := app.NewContainer(app.Config{UserDataDir: filepath.Join(t.TempDir(), "ud"), Emitter: &captureEmitter{}, Dialogs: &stubDialogs{}, SkipStartupAsync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	c.Metadata.Bangumi = &metadata.BangumiClient{Client: netclient.NewClient(netclient.Config{Version: "test"}), APIBaseURL: srv.URL, WebBaseURL: srv.URL}
	if err := c.Repo.UpsertGame(context.Background(), domain.Game{ID: "g-bgm", Title: "千恋＊万花", Status: domain.StatusNotStarted, Tags: []string{}}); err != nil {
		t.Fatal(err)
	}

	mode = "err_429"
	resErr, err := c.MetadataSvc.OpenBangumi("g-bgm")
	if err == nil || resErr.Matched {
		t.Fatalf("expected error on Bangumi 429, got res=%+v err=%v", resErr, err)
	}
	if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrRateLimited {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}

	mode = "no_match"
	resNM, err := c.MetadataSvc.OpenBangumi("g-bgm")
	if err != nil {
		t.Fatalf("unexpected hard error on no_match: %v", err)
	}
	if resNM.Matched || resNM.Error == "" {
		t.Fatalf("expected explicit unmatched indicator on no_match, got %+v", resNM)
	}

	mode = "match"
	resOK, err := c.MetadataSvc.OpenBangumi("g-bgm")
	if err != nil || !resOK.Matched || resOK.URL != "https://bgm.tv/subject/172612" {
		t.Fatalf("expected matched Bangumi URL, got res=%+v err=%v", resOK, err)
	}
}

type failingLLMProvider struct {
	err error
}

func (f failingLLMProvider) Name() string       { return "llm-openai" }
func (f failingLLMProvider) Version() string    { return "v1" }
func (f failingLLMProvider) MaxChunkRunes() int { return 500 }
func (f failingLLMProvider) TranslateChunk(context.Context, string) (string, domain.NetStatusCode, error) {
	return "", domain.NetStatusNetworkErr, f.err
}

func TestRetranslateDescriptionSurfacesDetailedLLMError(t *testing.T) {
	c, err := app.NewContainer(app.Config{UserDataDir: filepath.Join(t.TempDir(), "ud"), Emitter: &captureEmitter{}, Dialogs: &stubDialogs{}, SkipStartupAsync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	c.Metadata.Translator = &metadata.Translator{
		Primary: failingLLMProvider{err: errors.New("llm auth failed (HTTP 401)")},
	}
	if err := c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:                  "g-tr",
		Title:               "Test",
		MetadataSource:      "vndb",
		MetadataSourceID:    "v1",
		DescriptionOriginal: "English story description.",
		DescriptionZh:       "保留原有中文",
		Status:              domain.StatusNotStarted,
		Tags:                []string{},
	}); err != nil {
		t.Fatal(err)
	}

	updated, err := c.MetadataSvc.RetranslateDescription("g-tr")
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("expected detailed LLM error containing HTTP 401, got err=%v", err)
	}
	if updated.DescriptionZh != "保留原有中文" || updated.TranslationStatus != domain.TranslationFailed {
		t.Fatalf("expected existing zh preserved and failed status, got %+v", updated)
	}
}

func TestLLMTranslatorDPAPIDecryptAndReadErrorsNotSwallowed(t *testing.T) {
	c, err := app.NewContainer(app.Config{UserDataDir: filepath.Join(t.TempDir(), "ud"), Emitter: &captureEmitter{}, Dialogs: &stubDialogs{}, SkipStartupAsync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	setRawSetting := func(key, raw string) {
		t.Helper()
		if _, err := c.Repo.DB().Exec(`INSERT OR REPLACE INTO app_settings (key, value_json) VALUES (?, ?)`, key, raw); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Corrupt encryptedApiKey must return an error, NOT HasAPIKey:true with empty key.
	badStored := `{"enabled":true,"endpoint":"https://example.com/v1","model":"gpt-test","encryptedApiKey":"!!!not-valid-dpapi!!!"}`
	setRawSetting("llm_translator_settings", badStored)
	got, err := c.MetadataSvc.GetLLMTranslatorSettings()
	if err == nil {
		t.Fatalf("expected DPAPI decrypt error, got settings=%+v", got)
	}

	// Saving without replacing or clearing key must also fail instead of silently dropping key.
	if _, err := c.MetadataSvc.SaveLLMTranslatorSettings(app.SaveLLMTranslatorSettingsRequest{
		Enabled:  true,
		Endpoint: "https://example.com/v1",
		Model:    "gpt-test",
	}); err == nil {
		t.Fatal("expected SaveLLMTranslatorSettings to fail when existing encrypted key cannot be decrypted")
	}

	// 2. Corrupt JSON in app_settings must fail SaveLLMTranslatorSettings rather than wiping stored key.
	setRawSetting("llm_translator_settings", "{corrupt-json")
	if _, err := c.MetadataSvc.SaveLLMTranslatorSettings(app.SaveLLMTranslatorSettingsRequest{
		Enabled:  true,
		Endpoint: "https://example.com/v1",
		Model:    "gpt-test",
	}); err == nil {
		t.Fatal("expected SaveLLMTranslatorSettings to fail when previous settings JSON is unreadable")
	}

	// 3. Clearing the key explicitly recovers cleanly.
	setRawSetting("llm_translator_settings", badStored)
	cleared, err := c.MetadataSvc.SaveLLMTranslatorSettings(app.SaveLLMTranslatorSettingsRequest{
		Enabled:     false,
		Endpoint:    "https://example.com/v1",
		Model:       "gpt-test",
		ClearAPIKey: true,
	})
	if err != nil || cleared.HasAPIKey {
		t.Fatalf("expected explicit ClearAPIKey to succeed, got %+v err=%v", cleared, err)
	}

	// Verify ImportDroppedPaths keeps unsupported/inaccessible items visible rather than silently returning empty.
	res, err := c.Import.ImportDroppedPaths([]string{filepath.Join(t.TempDir(), "does-not-exist-dir")})
	if err != nil {
		t.Fatalf("unexpected error for inaccessible dropped path: %v", err)
	}
	if res.ScanResult == nil || len(res.ScanResult.Items) == 0 {
		t.Fatalf("expected inaccessible dropped path surfaced in ScanResult.Items, got %+v", res)
	}
	// Verify valid single file drop with generic name infers parent dir title.
	gameDir := filepath.Join(t.TempDir(), "月姬")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(gameDir, "SiglusEngine.exe")
	if err := os.WriteFile(exePath, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	res2, err := c.Import.ImportDroppedPaths([]string{exePath})
	if err != nil || len(res2.Games) != 1 || res2.Games[0].Title != "月姬" {
		t.Fatalf("expected single SiglusEngine.exe drop to infer title '月姬', got %+v err=%v", res2, err)
	}
}
