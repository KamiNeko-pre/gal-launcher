package app_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
	"gal-launcher-v2/internal/win32"
)

type recordingEmitter struct {
	mu     sync.Mutex
	events []string
}

func (e *recordingEmitter) Emit(name string, _ ...any) {
	e.mu.Lock()
	e.events = append(e.events, name)
	e.mu.Unlock()
}

type stubDialogs struct {
	openFile string
	saveFile string
	openDir  string
	choice   int
}

func (d *stubDialogs) OpenFile(_, _ string, _ []app.DialogFilter) (string, error) {
	return d.openFile, nil
}
func (d *stubDialogs) SaveFile(_, _, _ string, _ []app.DialogFilter) (string, error) {
	return d.saveFile, nil
}
func (d *stubDialogs) OpenDirectory(_, _ string) (string, error) {
	return d.openDir, nil
}
func (d *stubDialogs) ConfirmChoice(_, _ string, _ []string, _, cancelIdx int) (int, error) {
	if d.choice >= 0 {
		return d.choice, nil
	}
	return cancelIdx, nil
}

type fakeFS struct {
	dirs  map[string]bool
	files map[string]bool
}

func (f *fakeFS) Stat(p string) (fs.FileInfo, error) {
	clean := filepath.Clean(p)
	if f.dirs[clean] {
		return fakeFileInfo{name: filepath.Base(clean), dir: true}, nil
	}
	if f.files[clean] {
		return fakeFileInfo{name: filepath.Base(clean), dir: false}, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeFS) ReadDir(string) ([]fs.DirEntry, error) { return nil, nil }
func (f *fakeFS) Open(string) (*os.File, error)         { return nil, os.ErrNotExist }

type fakeFileInfo struct {
	name string
	dir  bool
}

func (i fakeFileInfo) Name() string       { return i.name }
func (i fakeFileInfo) Size() int64        { return 128 }
func (i fakeFileInfo) Mode() fs.FileMode  { return 0o644 }
func (i fakeFileInfo) ModTime() time.Time { return time.Now() }
func (i fakeFileInfo) IsDir() bool        { return i.dir }
func (i fakeFileInfo) Sys() any           { return nil }

type fakeVirtDisk struct {
	mu       sync.Mutex
	dismount int
}

func (v *fakeVirtDisk) MountISO(imagePath string) (win32.VirtualDiskAttachment, error) {
	drive := `Z:`
	root := `Z:\`
	return win32.VirtualDiskAttachment{
		ImagePath:   imagePath,
		MountedByUs: true,
		Volumes: []domain.ISOVolume{
			{Index: 0, DriveLetter: &drive, Label: "GAL_DISC", FileSystem: "UDF", RootPath: &root},
		},
		Entries: []domain.ISOEntry{
			{VolumeIndex: 0, Name: "game.exe", RelativePath: "game.exe", Extension: ".exe"},
		},
	}, nil
}

func (v *fakeVirtDisk) DismountISO(string) error {
	v.mu.Lock()
	v.dismount++
	v.mu.Unlock()
	return nil
}

func writeTestPNG(t *testing.T, p string, w, h int, c color.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
}

func TestEndToEndEightServicesMediaAndLegacyImport(t *testing.T) {
	tmpRoot := t.TempDir()
	userData := filepath.Join(tmpRoot, "userdata")
	dialogs := &stubDialogs{}
	emitter := &recordingEmitter{}

	var outboundCalls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outboundCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()

	netCli := netclient.NewClient(netclient.Config{Version: "test"})
	metaSvc := &metadata.Service{
		VNDB:        &metadata.VNDBClient{Client: netCli, BaseURL: srv.URL},
		Bangumi:     &metadata.BangumiClient{Client: netCli, APIBaseURL: srv.URL, WebBaseURL: srv.URL},
		GalgameWiki: &metadata.GalgameWikiClient{Client: netCli, BaseURL: srv.URL},
		Translator: &metadata.Translator{
			Primary: &metadata.GoogleTranslateProvider{Client: netCli, BaseURL: srv.URL},
			Cache:   metadata.NewMemoryTranslationCache(),
		},
	}

	c, err := app.NewContainer(app.Config{
		UserDataDir:      userData,
		Emitter:          emitter,
		Dialogs:          dialogs,
		NetClient:        netCli,
		MetadataService:  metaSvc,
		ISOBackend:       &fakeVirtDisk{},
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	// 1. Legacy 44-game fixture import parity (if fixture exists in repo)
	fixturePath := filepath.Clean(filepath.Join("..", "..", "..", "scripts", "perf", "fixtures", "current", "games.json"))
	if _, statErr := os.Stat(fixturePath); statErr == nil {
		legacyCopy := filepath.Join(tmpRoot, "legacy-copy", "library", "games.json")
		_ = os.MkdirAll(filepath.Dir(legacyCopy), 0o755)
		raw, _ := os.ReadFile(fixturePath)
		_ = os.WriteFile(legacyCopy, raw, 0o644)

		loaded, impErr := c.Backup.ImportLegacyV3Library(legacyCopy)
		if impErr != nil {
			t.Fatalf("ImportLegacyV3Library: %v", impErr)
		}
		if len(loaded.Games) != 44 {
			t.Fatalf("expected 44 imported fixture games, got %d", len(loaded.Games))
		}
		var totalPlay int64
		for _, g := range loaded.Games {
			totalPlay += g.TotalPlaySeconds
		}
		if totalPlay != 2562880 {
			t.Fatalf("expected parity totalPlaySeconds=2562880, got %d", totalPlay)
		}
	}

	// 2. ImportService + CoverService + MediaHandler + LibraryService PatchGame
	coverA := filepath.Join(tmpRoot, "游戏A", "cover.png")
	coverB := filepath.Join(tmpRoot, "游戏B", "cover.png")
	writeTestPNG(t, coverA, 1280, 720, color.RGBA{R: 220, G: 80, B: 80, A: 255})
	writeTestPNG(t, coverB, 1280, 720, color.RGBA{R: 80, G: 80, B: 220, A: 255})

	imported, err := c.Import.ImportGames([]app.PickedLaunchFile{
		{
			Title:            "Game Alpha",
			ExecutablePath:   filepath.Join(tmpRoot, "游戏A", "alpha.exe"),
			InstallPath:      filepath.Join(tmpRoot, "游戏A"),
			WorkingDirectory: filepath.Join(tmpRoot, "游戏A"),
			CoverPath:        coverA,
		},
		{
			Title:            "Game Beta",
			ExecutablePath:   filepath.Join(tmpRoot, "游戏B", "beta.exe"),
			InstallPath:      filepath.Join(tmpRoot, "游戏B"),
			WorkingDirectory: filepath.Join(tmpRoot, "游戏B"),
			CoverPath:        coverB,
		},
	})
	if err != nil || len(imported) != 2 {
		t.Fatalf("ImportGames failed: len=%d err=%v", len(imported), err)
	}
	if imported[0].CoverPath == imported[1].CoverPath {
		t.Fatalf("same-filename cover.png collided: %q", imported[0].CoverPath)
	}

	// Serve thumb via MediaHandler and check SPA fallback
	reqThumb := httptest.NewRequest(http.MethodGet, "/media/thumb?path="+url.QueryEscape(imported[0].CoverPath), nil)
	recThumb := httptest.NewRecorder()
	c.ServeMediaHTTP(recThumb, reqThumb, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("spa-index"))
	}))
	if recThumb.Code != http.StatusOK || bytes.Contains(recThumb.Body.Bytes(), []byte("spa-index")) {
		t.Fatalf("media handler failed: status=%d", recThumb.Code)
	}

	// Manual patch + translation-only patch preserves BgmScore
	score := 8.9
	_, err = c.Repo.PatchGame(context.Background(), imported[0].ID, domain.GamePatch{
		Mode:     domain.PatchModeSystem,
		BgmScore: &score,
	})
	if err != nil {
		t.Fatalf("seed bgmScore: %v", err)
	}
	manualTitle := "我的自定义标题"
	_, err = c.Library.PatchGame(imported[0].ID, domain.GamePatch{
		Mode:  domain.PatchModeManual,
		Title: &manualTitle,
	})
	if err != nil {
		t.Fatalf("manual patch: %v", err)
	}
	patched, err := c.MetadataSvc.ApplyMetadataPatch(app.ApplyMetadataPatchRequest{
		GameID: imported[0].ID,
		Source: "vndb",
		Mode:   "translate",
		Patch: &app.PickedLaunchFile{
			Title:             "Should Be Ignored",
			DescriptionZh:     "翻译后简介",
			TranslationStatus: domain.TranslationSuccess,
		},
	})
	if err != nil {
		t.Fatalf("ApplyMetadataPatch translate: %v", err)
	}
	if patched.Title != manualTitle || patched.BgmScore == nil || *patched.BgmScore != 8.9 || patched.DescriptionZh != "翻译后简介" {
		t.Fatalf("translate patch violated protection: %+v", patched)
	}

	// 3. Disabled provider zero-outbound-call gate
	_, err = c.Window.SetProviderSettings(domain.ProviderSettings{
		Disabled: []string{"vndb", "ymgal", "bangumi", "steam", "community", "steamgriddb"},
	})
	if err != nil {
		t.Fatalf("SetProviderSettings: %v", err)
	}
	if _, err := c.MetadataSvc.SearchMetadataCandidates(imported[0].ID, ""); err == nil {
		t.Fatalf("expected error when all basic providers are disabled")
	}
	if _, err := c.MetadataSvc.LookupBangumiRating(imported[0].ID); err == nil {
		t.Fatalf("expected error when bangumi rating is disabled")
	}
	cands, err := c.CoverSvc.FindCoverCandidates(imported[0].ID, true)
	if err != nil {
		t.Fatalf("FindCoverCandidates with disabled remote providers: %v", err)
	}
	_ = cands
	if outboundCalls.Load() != 0 {
		t.Fatalf("disabled providers made %d outbound HTTP requests!", outboundCalls.Load())
	}

	// 4. Bookshelves & CollectionPreferences & SoftDelete/Restore
	shelf, err := c.Library.CreateBookshelf("我的书架")
	if err != nil {
		t.Fatalf("CreateBookshelf: %v", err)
	}
	if _, err := c.Library.AssignBookshelves([]string{imported[0].ID}, []string{shelf.ID}); err != nil {
		t.Fatalf("AssignBookshelves: %v", err)
	}
	if err := c.Library.SetCollectionPreference("shelf:"+shelf.ID, domain.CollectionPreference{
		Sort:         domain.SortManual,
		Direction:    domain.SortAsc,
		GameOrderIDs: []string{imported[0].ID},
	}); err != nil {
		t.Fatalf("SetCollectionPreference: %v", err)
	}

	delRes, err := c.Backup.SoftDeleteGames([]string{imported[1].ID}, "cleanup")
	if err != nil || len(delRes.Removed) != 1 {
		t.Fatalf("SoftDeleteGames failed: %+v err=%v", delRes, err)
	}
	restRes, err := c.Backup.RestoreGames([]string{imported[1].ID})
	if err != nil || len(restRes.Restored) != 1 {
		t.Fatalf("RestoreGames failed: %+v err=%v", restRes, err)
	}

	// 5. SaveBackup + Portable export/import + Cover cache stats/cleanup
	saveSrcDir := filepath.Join(tmpRoot, "saves")
	_ = os.MkdirAll(saveSrcDir, 0o755)
	_ = os.WriteFile(filepath.Join(saveSrcDir, "save01.dat"), []byte("SAVE_DATA_V1"), 0o644)
	_, err = c.Library.PatchGame(imported[0].ID, domain.GamePatch{
		Mode:      domain.PatchModeSystem,
		SavePaths: &[]string{saveSrcDir},
	})
	if err != nil {
		t.Fatalf("patch savePaths: %v", err)
	}
	sb, err := c.Backup.CreateSaveBackup(imported[0].ID)
	if err != nil {
		t.Fatalf("CreateSaveBackup: %v", err)
	}
	_ = os.WriteFile(filepath.Join(saveSrcDir, "save01.dat"), []byte("CORRUPTED"), 0o644)
	if _, err := c.Backup.RestoreSaveBackup(imported[0].ID, sb.ID); err != nil {
		t.Fatalf("RestoreSaveBackup: %v", err)
	}
	restoredSave, _ := os.ReadFile(filepath.Join(saveSrcDir, "save01.dat"))
	if string(restoredSave) != "SAVE_DATA_V1" {
		t.Fatalf("save restore mismatch: %q", string(restoredSave))
	}

	exportPath := filepath.Join(tmpRoot, "portable.json")
	dialogs.saveFile = exportPath
	exp, err := c.Backup.ExportPortableLibrary()
	if err != nil || exp == nil || exp.Copied < 2 {
		t.Fatalf("ExportPortableLibrary failed: %+v err=%v", exp, err)
	}

	if _, err := c.CoverSvc.GetCacheStats(); err != nil {
		t.Fatalf("GetCacheStats: %v", err)
	}
	if _, err := c.CoverSvc.SetCacheLimit(1024 * 1024); err != nil {
		t.Fatalf("SetCacheLimit: %v", err)
	}

	// 6. ISO Mount + Frozen session ForceEnd retains ISO lease
	isoFile := filepath.Join(tmpRoot, "disc.iso")
	_ = os.WriteFile(isoFile, []byte("ISO9660"), 0o644)
	mountRes, err := c.Integration.MountIso(isoFile, domain.ISOPurposeGame)
	if err != nil {
		t.Fatalf("MountIso: %v", err)
	}
	sess, err := c.Sessions.StartSession(context.Background(), struct {
		GameID                string
		SessionID             string
		StartedAt             string
		MonitorRoot           string
		TrackedIdentities     []domain.ProcessIdentity
		AccruedSecondsAtStart int64
		TrackPlayTime         bool
		ISOLeaseID            string
		HadJournal            bool
		InitialDelay          time.Duration
		StartFrozenReason     string
	}{
		GameID:            imported[0].ID,
		SessionID:         "sess-frozen",
		StartedAt:         time.Now().UTC().Format(time.RFC3339Nano),
		TrackPlayTime:     true,
		ISOLeaseID:        mountRes.LeaseID,
		StartFrozenReason: "access-denied",
	}, false)
	if err != nil || sess == nil {
		t.Fatalf("StartSession: %v", err)
	}
	if err := c.Session.ForceEndSession("sess-frozen"); err != nil {
		t.Fatalf("ForceEndSession: %v", err)
	}
	relRes := c.Integration.ReleaseIso(mountRes.LeaseID)
	if !relRes.Blocked || relRes.Reason != "launch-unconfirmed" {
		t.Fatalf("expected frozen-session ISO lease to remain retained, got %+v", relRes)
	}
	c.ISO.ClearUncertain(mountRes.LeaseID)
	relAfter := c.Integration.ReleaseIso(mountRes.LeaseID)
	if !relAfter.Released {
		t.Fatalf("expected ISO lease release after ClearUncertain, got %+v", relAfter)
	}

	// 7. WindowService preferences & first-paint perf mark
	prefs, err := c.Window.SetMachinePreferences(app.MachinePreferencesPatch{
		ThemeID:         strPtr("aurora"),
		StartFullscreen: boolPtr(true),
	})
	if err != nil || prefs.ThemeID != "aurora" || !prefs.StartFullscreen {
		t.Fatalf("SetMachinePreferences mismatch: %+v err=%v", prefs, err)
	}
	if err := c.Window.ReportFirstPaint(); err != nil {
		t.Fatalf("ReportFirstPaint: %v", err)
	}
	if len(c.Integration.GetMagpiePresets()) != 4 {
		t.Fatalf("expected 4 Magpie presets")
	}

	// 8. CoverService MigrateCache + BackupService ImportPortableLibrary roundtrip
	newCacheDir := filepath.Join(tmpRoot, "migrated-cache")
	migratedStats, err := c.CoverSvc.MigrateCache(newCacheDir)
	if err != nil || migratedStats.Root != newCacheDir {
		t.Fatalf("MigrateCache failed: %+v err=%v", migratedStats, err)
	}
	dialogs.openFile = exportPath
	impBackup, err := c.Backup.ImportPortableLibrary()
	if err != nil || impBackup == nil || impBackup.Restored == 0 || len(impBackup.Snapshot.Games) == 0 {
		t.Fatalf("ImportPortableLibrary failed: %+v err=%v", impBackup, err)
	}
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func TestArchiveRemoteCoversAndBestEffortOffline(t *testing.T) {
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 1280, 720)))
	validPNG := pngBuf.Bytes()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(validPNG)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	base := t.TempDir()
	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(base, "ud"),
		NetClient:        netclient.NewClient(netclient.Config{Version: "test"}),
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	exe1 := filepath.Join(base, "game1.exe")
	exe2 := filepath.Join(base, "game2.exe")
	_ = os.WriteFile(exe1, []byte("MZ"), 0o644)
	_ = os.WriteFile(exe2, []byte("MZ"), 0o644)
	imported, err := c.Import.ImportGames([]app.PickedLaunchFile{
		{Title: "AutoArchive", ExecutablePath: exe1, InstallPath: base, WorkingDirectory: base},
		{Title: "BatchArchive", ExecutablePath: exe2, InstallPath: base, WorkingDirectory: base},
	})
	if err != nil || len(imported) != 2 {
		t.Fatalf("ImportGames failed: %v", err)
	}

	// 1. PatchGame auto-archives reachable remote URLs locally
	okURL := srv.URL + "/ok.png"
	patched, err := c.Library.PatchGame(imported[0].ID, domain.GamePatch{
		Mode:      domain.PatchModeManual,
		CoverPath: &okURL,
	})
	if err != nil {
		t.Fatalf("PatchGame remote cover: %v", err)
	}
	if !c.Archiver.IsManagedPath(patched.CoverPath) {
		t.Fatalf("expected PatchGame to archive remote cover locally, got %q", patched.CoverPath)
	}

	// 2. Unreachable URL falls back gracefully without failing PatchGame
	badURL := srv.URL + "/missing.png"
	offlinePatched, err := c.Library.PatchGame(imported[0].ID, domain.GamePatch{
		Mode:           domain.PatchModeManual,
		BackgroundPath: &badURL,
	})
	if err != nil || offlinePatched.BackgroundPath != badURL {
		t.Fatalf("expected unreachable URL to preserve original without error, got path=%q err=%v", offlinePatched.BackgroundPath, err)
	}

	// 3. Seed legacy remote URLs directly in repo, then run batch ArchiveRemoteCovers
	_, err = c.Repo.PatchGame(context.Background(), imported[1].ID, domain.GamePatch{
		Mode:           domain.PatchModeSystem,
		CoverPath:      &okURL,
		BackgroundPath: &okURL,
	})
	if err != nil {
		t.Fatalf("seed remote urls: %v", err)
	}
	res, err := c.CoverSvc.ArchiveRemoteCovers()
	if err != nil {
		t.Fatalf("ArchiveRemoteCovers: %v", err)
	}
	if res.Archived != 1 || res.Failed != 1 || res.UpdatedGames != 1 {
		t.Fatalf("unexpected ArchiveRemoteCovers summary: %+v", res)
	}
	reloaded, err := c.Repo.GetGame(context.Background(), imported[1].ID)
	if err != nil {
		t.Fatalf("reload game: %v", err)
	}
	if !c.Archiver.IsManagedPath(reloaded.CoverPath) || reloaded.CoverPath != reloaded.BackgroundPath {
		t.Fatalf("expected deduplicated local archival for cover & bg, got cover=%q bg=%q", reloaded.CoverPath, reloaded.BackgroundPath)
	}
	if len(reloaded.MetadataManualFields) != 0 {
		t.Fatalf("PatchModeSystem archival must not mark manualFields, got %+v", reloaded.MetadataManualFields)
	}
}
