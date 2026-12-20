package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/integration"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
	"gal-launcher-v2/internal/win32"
)

func TestLaunchSteamGameAndRejectMaliciousProtocol(t *testing.T) {
	tmp := t.TempDir()
	c, err := NewContainer(Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		SkipStartupAsync: true,
		Emitter:          noopEmitter{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	var opened []string
	c.Session.openURLFn = func(u string) error {
		opened = append(opened, u)
		return nil
	}

	ctx := context.Background()
	if err := c.Repo.UpsertGame(ctx, domain.Game{
		ID:             "steam-ok",
		Title:          "Valid Steam Game",
		ExecutablePath: "steam://rungameid/1144400",
		Status:         domain.StatusNotStarted,
		Tags:           []string{},
		CreatedAt:      "2026-01-01T00:00:00Z",
		UpdatedAt:      "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.Repo.UpsertGame(ctx, domain.Game{
		ID:             "steam-bad",
		Title:          "Bad Protocol Game",
		ExecutablePath: "steam://malicious",
		Status:         domain.StatusNotStarted,
		Tags:           []string{},
		CreatedAt:      "2026-01-01T00:00:00Z",
		UpdatedAt:      "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	resOK, err := c.Session.LaunchGame("steam-ok", nil)
	if err != nil || !resOK.Launched {
		t.Fatalf("expected valid steam://rungameid/1144400 to launch, got %+v err=%v", resOK, err)
	}
	if len(opened) != 1 || opened[0] != "steam://rungameid/1144400" {
		t.Fatalf("unexpected opened URLs: %+v", opened)
	}

	resBad, err := c.Session.LaunchGame("steam-bad", nil)
	if err != nil {
		t.Fatalf("expected structured LaunchResult rejection, got err=%v", err)
	}
	if resBad.Launched || len(opened) != 1 {
		t.Fatalf("expected steam://malicious to be rejected without opening URL, got %+v opened=%+v", resBad, opened)
	}
}

func TestColdStartEnsureTranslatorConfiguredLoadsCacheAndLLM(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "ud")

	var llmHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llmHits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"冷启动自动加载的译文"}}]}`))
	}))
	defer srv.Close()

	c1, err := NewContainer(Config{
		UserDataDir:      userData,
		NetClient:        netclient.NewClient(netclient.Config{Version: "test"}),
		SkipStartupAsync: true,
		Emitter:          noopEmitter{},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := c1.MetadataSvc.SaveLLMTranslatorSettings(SaveLLMTranslatorSettingsRequest{
		Enabled:  true,
		Endpoint: srv.URL + "/v1/chat/completions",
		Model:    "gpt-test",
		APIKey:   "sk-coldstart-test",
	}); err != nil {
		c1.Shutdown(context.Background())
		t.Fatal(err)
	}
	if err := c1.Metadata.Translator.Cache.Put(context.Background(), metadata.TranslationCacheEntry{
		SourceHash:      "cached-src-hash",
		ProviderVersion: "test-v1",
		TranslatedText:  "持久化缓存命中",
		Status:          domain.TranslationSuccess,
		UpdatedAt:       "2026-12-02T00:00:00Z",
	}); err != nil {
		c1.Shutdown(context.Background())
		t.Fatal(err)
	}
	c1.Shutdown(context.Background())

	// Cold start second container on same userDataDir without touching settings API.
	c2, err := NewContainer(Config{
		UserDataDir:      userData,
		NetClient:        netclient.NewClient(netclient.Config{Version: "test"}),
		SkipStartupAsync: true,
		Emitter:          noopEmitter{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Shutdown(context.Background())

	cached, ok, getErr := c2.Metadata.Translator.Cache.Get(context.Background(), "cached-src-hash", "test-v1")
	if getErr != nil || !ok || cached.TranslatedText != "持久化缓存命中" {
		t.Fatalf("expected cold start to load translation-cache.json, got ok=%v err=%v entry=%+v", ok, getErr, cached)
	}

	out := c2.Metadata.Translator.TranslateDescription(
		context.Background(),
		domain.DefaultProviderSettings(),
		"vndb",
		"日本語のテスト紹介文です。",
		"",
		true,
	)
	if out.Status != domain.TranslationSuccess || out.DescriptionZh != "冷启动自动加载的译文" || llmHits != 1 {
		t.Fatalf("expected cold-started LLM provider to translate, got %+v llmHits=%d", out, llmHits)
	}
}

func TestLaunchGameAutoLaunchesLunaAndWarnsOnFailure(t *testing.T) {
	tmp := t.TempDir()
	c, err := NewContainer(Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		SkipStartupAsync: true,
		Emitter:          noopEmitter{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	c.Session.openURLFn = func(string) error { return nil }

	lunaDir := filepath.Join(tmp, "Luna")
	lunaExe := filepath.Join(lunaDir, "LunaTranslator.exe")
	if err := os.MkdirAll(lunaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lunaExe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:             "g-luna",
		Title:          "Luna Test Game",
		ExecutablePath: "steam://rungameid/1144400",
		Status:         domain.StatusNotStarted,
		Tags:           []string{},
		CreatedAt:      "2026-01-01T00:00:00Z",
		UpdatedAt:      "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := c.Integration.SaveTranslatorToolSettings(integration.TranslatorToolSettings{
		LunaPath:       lunaExe,
		AutoLaunchLuna: true,
	}); err != nil {
		t.Fatal(err)
	}

	origLunaLaunch := lunaLaunchTarget
	defer func() { lunaLaunchTarget = origLunaLaunch }()

	var launchedSpecs []win32.LaunchSpec
	lunaLaunchTarget = func(spec win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
		launchedSpecs = append(launchedSpecs, spec)
		return win32.LaunchProcessInfo{ProcessID: 4321}, nil
	}

	res, err := c.Session.LaunchGame("g-luna", nil)
	if err != nil || !res.Launched || res.IntegrationWarning != "" {
		t.Fatalf("expected clean launch with auto-launched Luna, got %+v err=%v", res, err)
	}
	if len(launchedSpecs) != 1 || !strings.Contains(launchedSpecs[0].Arguments, "--userconfig=") {
		t.Fatalf("expected Luna launch with --userconfig=, got %+v", launchedSpecs)
	}

	// Best-effort failure must not block game launch and must populate IntegrationWarning.
	if _, err := c.Integration.SaveTranslatorToolSettings(integration.TranslatorToolSettings{
		LunaPath:       filepath.Join(tmp, "missing", "LunaTranslator.exe"),
		AutoLaunchLuna: true,
	}); err != nil {
		t.Fatal(err)
	}
	resWarn, err := c.Session.LaunchGame("g-luna", nil)
	if err != nil || !resWarn.Launched || !strings.Contains(resWarn.IntegrationWarning, "LunaTranslator") {
		t.Fatalf("expected non-blocking launch with IntegrationWarning, got %+v err=%v", resWarn, err)
	}
}
