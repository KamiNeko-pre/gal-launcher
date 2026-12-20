package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gal-launcher-v2/internal/discover"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/extensions"
	"gal-launcher-v2/internal/integration"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/win32"
)

func newWave2TestContainer(t *testing.T) *Container {
	t.Helper()
	c, err := NewContainer(Config{
		UserDataDir:      t.TempDir(),
		Version:          "test",
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer failed: %v", err)
	}
	t.Cleanup(func() {
		if c.Repo != nil {
			c.Shutdown(t.Context())
		}
	})
	return c
}

func TestDiscoverFeedAndAddToWishlistDedupeAndCoverArchive(t *testing.T) {
	// 1x1 valid PNG bytes for offline cover archiving.
	tinyPNG := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
		0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
		0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49,
		0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cover.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(tinyPNG)
		case "/kana/vn":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"more": false,
				"results": []map[string]any{
					{
						"id":          "v99",
						"title":       "Summer Pockets",
						"alttitle":    "サマーポケッツ",
						"released":    "2018-06-29",
						"rating":      84.0,
						"votecount":   1500,
						"languages":   []string{"ja", "zh-Hans"},
						"description": "Island summer story.",
						"image":       map[string]any{"url": srv.URL + "/cover.png"},
						"developers":  []map[string]any{{"name": "Key"}},
						"titles": []map[string]any{
							{"lang": "zh-Hans", "title": "夏日口袋", "main": true},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := newWave2TestContainer(t)
	c.Metadata.VNDB.BaseURL = srv.URL

	feed, err := c.MetadataSvc.FetchDiscoverFeed(discover.FeedRequest{Source: "vndb", Mode: "top"})
	if err != nil {
		t.Fatalf("FetchDiscoverFeed failed: %v", err)
	}
	if len(feed.Items) != 1 || feed.Items[0].Title != "夏日口袋" {
		t.Fatalf("unexpected feed: %+v", feed)
	}

	added, err := c.MetadataSvc.AddDiscoverItemToWishlist(feed.Items[0])
	if err != nil {
		t.Fatalf("AddDiscoverItemToWishlist failed: %v", err)
	}
	if added.Status != domain.StatusWantToPlay || added.ExecutablePath != "" {
		t.Fatalf("expected wishlist status & empty executablePath, got status=%q exec=%q", added.Status, added.ExecutablePath)
	}
	if !c.Archiver.IsManagedPath(added.CoverPath) {
		t.Fatalf("expected cover archived locally, got %q", added.CoverPath)
	}

	// Duplicate wishlist add must be rejected with ErrConflict.
	if _, err := c.MetadataSvc.AddDiscoverItemToWishlist(feed.Items[0]); err == nil {
		t.Fatalf("expected duplicate conflict error")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrConflict {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	// Subsequent FetchDiscoverFeed (even from cache) must populate inLibraryGameId.
	feed2, err := c.MetadataSvc.FetchDiscoverFeed(discover.FeedRequest{Source: "vndb", Mode: "top"})
	if err != nil {
		t.Fatalf("FetchDiscoverFeed cached failed: %v", err)
	}
	if !feed2.Cached || feed2.Items[0].InLibraryGameID != added.ID {
		t.Fatalf("expected cached feed with inLibraryGameId=%s, got cached=%v id=%q", added.ID, feed2.Cached, feed2.Items[0].InLibraryGameID)
	}

	// Bangumi wishlist fallback: preserves discover.Item rating when hydration fails, and records network_error when unrated offline
	c.Metadata.Bangumi.APIBaseURL = "http://127.0.0.1:1"
	bgmRated, err := c.MetadataSvc.AddDiscoverItemToWishlist(discover.Item{
		Source:      "bangumi",
		SourceID:    "1145",
		Title:       "时空轮回",
		Rating:      9.1,
		RatingCount: 3800,
	})
	if err != nil {
		t.Fatalf("AddDiscoverItemToWishlist bangumi rated failed: %v", err)
	}
	if bgmRated.BgmScore == nil || *bgmRated.BgmScore != 9.1 || bgmRated.BgmRatingStatus != domain.BgmRatingSuccess {
		t.Fatalf("expected fallback Bangumi rating 9.1, got score=%v status=%q", bgmRated.BgmScore, bgmRated.BgmRatingStatus)
	}

	bgmUnratedOffline, err := c.MetadataSvc.AddDiscoverItemToWishlist(discover.Item{
		Source:   "bangumi",
		SourceID: "2233",
		Title:    "离线无评分作",
	})
	if err != nil {
		t.Fatalf("AddDiscoverItemToWishlist bangumi unrated failed: %v", err)
	}
	if bgmUnratedOffline.BgmRatingStatus != domain.BgmRatingNetworkErr {
		t.Fatalf("expected BgmRatingNetworkErr instead of blank查询中, got %q", bgmUnratedOffline.BgmRatingStatus)
	}
}

func TestAppBookmarksAndExtensionsLifecycle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{"id": "x1", "name": "Rewrite", "orig": "リライト", "dev": "Key"},
			},
		})
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	c := newWave2TestContainer(t)
	ov, err := c.MetadataSvc.GetBookmarksAndExtensions()
	if err != nil || len(ov.Bookmarks) != 5 {
		t.Fatalf("expected 5 default bookmarks, got %d (err=%v)", len(ov.Bookmarks), err)
	}

	saved, err := c.MetadataSvc.SaveCustomBookmarks([]extensions.CustomBookmark{
		{ID: "vndb", Name: "VNDB", URLTemplate: "https://vndb.org/v?sq={originalTitle}", BuiltIn: true},
	})
	if err != nil || len(saved) != 1 {
		t.Fatalf("SaveCustomBookmarks failed: %v", err)
	}

	resolvedBgm, err := c.MetadataSvc.ResolveBookmarkURL("https://bgm.tv/subject/1145")
	if err != nil || resolvedBgm.Name != "Bangumi" || resolvedBgm.URLTemplate != "https://bgm.tv/subject_search/{title}?cat=4" {
		t.Fatalf("ResolveBookmarkURL Bangumi failed: %+v err=%v", resolvedBgm, err)
	}

	manifestJSON := `{
		"id": "demo-json",
		"name": "Demo JSON",
		"version": "1.0.0",
		"kind": "metadata",
		"domains": ["` + u.Hostname() + `"],
		"enabled": true,
		"searchUrl": "` + srv.URL + `/q?k={title}",
		"parser": "json",
		"itemsSelector": "results",
		"fields": {"id": "id", "title": "name", "originalTitle": "orig", "developer": "dev"}
	}`
	sum, err := c.MetadataSvc.ImportDeclarativeExtension(manifestJSON)
	if err != nil || sum.ID != "demo-json" {
		t.Fatalf("ImportDeclarativeExtension failed: %v", err)
	}

	cands, err := c.MetadataSvc.SearchExtensions("Rewrite")
	if err != nil || len(cands) != 1 || cands[0].Title != "Rewrite" {
		t.Fatalf("SearchExtensions failed: %v %+v", err, cands)
	}

	list, err := c.MetadataSvc.ToggleExtension("demo-json", false)
	if err != nil || list[0].Enabled {
		t.Fatalf("ToggleExtension failed: %v %+v", err, list)
	}
	candsDisabled, err := c.MetadataSvc.SearchExtensions("Rewrite")
	if err != nil || len(candsDisabled) != 0 {
		t.Fatalf("expected 0 results when disabled, got %+v", candsDisabled)
	}

	afterDel, err := c.MetadataSvc.DeleteExtension("demo-json")
	if err != nil || len(afterDel) != 0 {
		t.Fatalf("DeleteExtension failed: %v %+v", err, afterDel)
	}
}

func TestLLMSettingsEncryptionHotReloadAndLunaLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-live-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": "热更新后的中文译文。"}},
			},
		})
	}))
	defer srv.Close()

	c := newWave2TestContainer(t)

	saved, err := c.MetadataSvc.SaveLLMTranslatorSettings(SaveLLMTranslatorSettingsRequest{
		Enabled:  true,
		Endpoint: srv.URL + "/v1",
		Model:    "deepseek-chat",
		APIKey:   "sk-live-secret",
	})
	if err != nil {
		t.Fatalf("SaveLLMTranslatorSettings failed: %v", err)
	}
	if !saved.HasAPIKey || !saved.Enabled {
		t.Fatalf("unexpected saved LLM settings: %+v", saved)
	}

	// Ensure GetLLMTranslatorSettings never leaks plaintext key.
	got, err := c.MetadataSvc.GetLLMTranslatorSettings()
	if err != nil || !got.HasAPIKey {
		t.Fatalf("GetLLMTranslatorSettings failed: %v %+v", err, got)
	}
	rawJSON, _ := json.Marshal(got)
	if strings.Contains(string(rawJSON), "sk-live-secret") {
		t.Fatalf("API key leaked into returned DTO: %s", string(rawJSON))
	}

	// Verify hot-reload onto c.Metadata.Translator via thread-safe dynamic proxies.
	dynPrimary, ok := c.Metadata.Translator.Primary.(*metadata.DynamicTranslateProvider)
	if !ok {
		t.Fatalf("expected Primary wrapped in DynamicTranslateProvider, got %T", c.Metadata.Translator.Primary)
	}
	if _, ok := dynPrimary.Current().(*metadata.LLMTranslateProvider); !ok {
		t.Fatalf("expected active Primary provider hot-reloaded to LLMTranslateProvider, got %T", dynPrimary.Current())
	}
	dynCache, ok := c.Metadata.Translator.Cache.(*metadata.DynamicTranslationCache)
	if !ok {
		t.Fatalf("expected Cache wrapped in DynamicTranslationCache, got %T", c.Metadata.Translator.Cache)
	}
	if _, ok := dynCache.Current().(*metadata.FileTranslationCache); !ok {
		t.Fatalf("expected active FileTranslationCache wired, got %T", dynCache.Current())
	}
	if err := c.MetadataSvc.EnsureTranslatorConfigured(); err != nil {
		t.Fatalf("EnsureTranslatorConfigured failed: %v", err)
	}
	out := c.Metadata.Translator.TranslateDescription(
		c.Context(),
		domain.DefaultProviderSettings(),
		"vndb",
		"A story about music and dreams.",
		"",
		true,
	)
	if out.Status != domain.TranslationSuccess || out.DescriptionZh != "热更新后的中文译文。" {
		t.Fatalf("hot-reloaded LLM translator failed: %+v", out)
	}

	// Verify concurrent SaveLLMTranslatorSettings + TranslateDescription does not race.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(2)
		go func(idx int) {
			defer wg.Done()
			model := "deepseek-chat"
			if idx%2 == 1 {
				model = "deepseek-reasoner"
			}
			_, _ = c.MetadataSvc.SaveLLMTranslatorSettings(SaveLLMTranslatorSettingsRequest{
				Enabled:  true,
				Endpoint: srv.URL + "/v1",
				Model:    model,
			})
		}(i)
		go func() {
			defer wg.Done()
			_ = c.Metadata.Translator.TranslateDescription(
				c.Context(),
				domain.DefaultProviderSettings(),
				"vndb",
				"Another story about winter.",
				"",
				true,
			)
		}()
	}
	wg.Wait()

	// Test LunaTranslator settings + LaunchLunaForGame (admin selection) + ExportLunaDictionary.
	lunaDir := t.TempDir()
	normalExe := filepath.Join(lunaDir, "LunaTranslator.exe")
	adminExe := filepath.Join(lunaDir, "LunaTranslator_admin.exe")
	_ = os.WriteFile(normalExe, []byte("MZ"), 0o644)
	_ = os.WriteFile(adminExe, []byte("MZ"), 0o644)

	if _, err := c.Integration.SaveTranslatorToolSettings(integration.TranslatorToolSettings{
		LunaPath:       normalExe,
		AutoLaunchLuna: true,
	}); err != nil {
		t.Fatalf("SaveTranslatorToolSettings failed: %v", err)
	}

	game := domain.Game{
		ID:                 "game-admin-1",
		Title:              "海猫鸣泣之时",
		OriginalTitle:      "うみねこのなく頃に",
		Developer:          "07th Expansion",
		RunAsAdministrator: true,
		Status:             domain.StatusNotStarted,
	}
	if err := c.Repo.UpsertGame(c.Context(), game); err != nil {
		t.Fatal(err)
	}

	origLaunch := lunaLaunchTarget
	var capturedSpec win32.LaunchSpec
	lunaLaunchTarget = func(spec win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
		capturedSpec = spec
		return win32.LaunchProcessInfo{ProcessID: 8888}, nil
	}
	defer func() { lunaLaunchTarget = origLaunch }()

	launchRes, err := c.Integration.LaunchLunaForGame(game.ID)
	if err != nil {
		t.Fatalf("LaunchLunaForGame failed: %v", err)
	}
	if !launchRes.Launched || launchRes.ExecutablePath != adminExe || !launchRes.RunAsAdmin {
		t.Fatalf("expected LunaTranslator_admin.exe launch, got %+v", launchRes)
	}
	if !strings.Contains(capturedSpec.Arguments, "--userconfig=") || !strings.Contains(capturedSpec.Arguments, game.ID) {
		t.Fatalf("expected --userconfig argument, got %q", capturedSpec.Arguments)
	}

	dictRes, err := c.Integration.ExportLunaDictionary(game.ID)
	if err != nil {
		t.Fatalf("ExportLunaDictionary failed: %v", err)
	}
	if !dictRes.OK || dictRes.EntryCount < 2 {
		t.Fatalf("unexpected ExportLunaDictionary result: %+v", dictRes)
	}
	if _, err := os.Stat(dictRes.FilePath); err != nil {
		t.Fatalf("expected exported config.json on disk: %v", err)
	}
}

func TestLunaTranslatorInstallPersistsPathAndFallsBackWithoutAdminExe(t *testing.T) {
	c := newWave2TestContainer(t)

	// Initially all 3 enhancement tools are reported with lunaTranslator not-installed.
	tools0, err := c.Integration.GetEnhancementTools()
	if err != nil || len(tools0) != 3 || tools0[2].ID != domain.ToolLunaTranslator || tools0[2].Status != "not-installed" {
		t.Fatalf("expected 3 tools with lunaTranslator not-installed, got %+v err=%v", tools0, err)
	}

	// Preserve unrelated TranslatorToolSettings fields when installing LunaTranslator.
	if _, err := c.Integration.SaveTranslatorToolSettings(integration.TranslatorToolSettings{
		TextractorPath:       `D:\Tools\Textractor\TextractorCLI.exe`,
		AutoAttachTextractor: true,
		AutoLaunchLuna:       true,
	}); err != nil {
		t.Fatal(err)
	}

	// Build a local LunaTranslator_x64.zip WITHOUT LunaTranslator_admin.exe to also verify admin fallback.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"LunaTranslator_x64/LunaTranslator.exe":         "MZ-luna",
		"LunaTranslator_x64/LunaTranslator_admin.exe":   "MZ-admin",
		"LunaTranslator_x64/files/LunaSubprocess32.exe": "MZ-32",
		"LunaTranslator_x64/files/LunaSubprocess64.exe": "MZ-64",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	localZip := filepath.Join(t.TempDir(), "LunaTranslator_x64.zip")
	if err := os.WriteFile(localZip, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	installed, err := c.Integration.InstallEnhancementTool(domain.ToolLunaTranslator, localZip)
	if err != nil || installed.Status != "available" || installed.ExecutablePath == nil {
		t.Fatalf("InstallEnhancementTool lunaTranslator failed: %+v err=%v", installed, err)
	}

	trSettings, err := c.Integration.GetTranslatorToolSettings()
	if err != nil {
		t.Fatal(err)
	}
	if trSettings.LunaPath != *installed.ExecutablePath || !trSettings.AutoAttachTextractor || trSettings.TextractorPath != `D:\Tools\Textractor\TextractorCLI.exe` {
		t.Fatalf("expected LunaPath persisted while preserving Textractor settings, got %+v", trSettings)
	}

	tools1, err := c.Integration.GetEnhancementTools()
	if err != nil || len(tools1) != 3 || tools1[2].Status != "available" || tools1[2].ExecutablePath == nil || *tools1[2].ExecutablePath != *installed.ExecutablePath {
		t.Fatalf("expected GetEnhancementTools to reflect installed lunaTranslator, got %+v err=%v", tools1, err)
	}

	// Simulate Windows Defender removing files/LunaSubprocess32.exe from the managed install:
	// even though TranslatorToolSettings.LunaPath still holds the old path, GetEnhancementTools
	// must report not-installed instead of trusting stale LunaPath.
	sub32 := filepath.Join(filepath.Dir(*installed.ExecutablePath), "files", "LunaSubprocess32.exe")
	sub32Bytes, _ := os.ReadFile(sub32)
	_ = os.Remove(sub32)
	toolsQuarantined, err := c.Integration.GetEnhancementTools()
	if err != nil || len(toolsQuarantined) != 3 || toolsQuarantined[2].Status != "not-installed" {
		t.Fatalf("expected GetEnhancementTools to report not-installed when managed core file is missing, got %+v err=%v", toolsQuarantined, err)
	}
	_ = os.WriteFile(sub32, sub32Bytes, 0o644)

	// Remove LunaTranslator_admin.exe and confirm LaunchLunaForGame falls back to LunaTranslator.exe with RunAsAdmin=true.
	_ = os.Remove(filepath.Join(filepath.Dir(*installed.ExecutablePath), "LunaTranslator_admin.exe"))
	if err := c.Repo.UpsertGame(c.Context(), domain.Game{
		ID:                 "g-luna-fallback",
		Title:              "Admin Fallback Game",
		RunAsAdministrator: true,
		Status:             domain.StatusNotStarted,
	}); err != nil {
		t.Fatal(err)
	}
	origLaunch := lunaLaunchTarget
	var captured win32.LaunchSpec
	lunaLaunchTarget = func(spec win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
		captured = spec
		return win32.LaunchProcessInfo{ProcessID: 7777}, nil
	}
	defer func() { lunaLaunchTarget = origLaunch }()

	launchRes, err := c.Integration.LaunchLunaForGame("g-luna-fallback")
	if err != nil || !launchRes.Launched || launchRes.ExecutablePath != *installed.ExecutablePath || !launchRes.RunAsAdmin || !captured.RunAsAdmin {
		t.Fatalf("expected fallback launch of LunaTranslator.exe with RunAsAdmin=true, got res=%+v spec=%+v err=%v", launchRes, captured, err)
	}
}
