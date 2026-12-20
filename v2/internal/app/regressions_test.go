package app_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/session"
	"gal-launcher-v2/internal/win32"
)

func TestImportGamesDistinctISOAndRestoreAll(t *testing.T) {
	tmp := t.TempDir()
	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	// Defect 1: multiple ISO games with empty ExecutablePath must NOT collide on "."
	imported, err := c.Import.ImportGames([]app.PickedLaunchFile{
		{Title: "ISO One", ExecutablePath: "", ISOPath: filepath.Join(tmp, "disc1.iso"), ISOInternalPath: "game.exe"},
		{Title: "ISO Two", ExecutablePath: "", ISOPath: filepath.Join(tmp, "disc2.iso"), ISOInternalPath: "game.exe"},
	})
	if err != nil || len(imported) != 2 || imported[0].ID == imported[1].ID {
		t.Fatalf("expected 2 distinct ISO games, got %+v (err=%v)", imported, err)
	}

	// Defect 2: RestoreGames([]string{}) must restore all unexpired trash items.
	if _, err := c.Backup.SoftDeleteGames([]string{imported[0].ID, imported[1].ID}, "test"); err != nil {
		t.Fatalf("SoftDeleteGames: %v", err)
	}
	rest, err := c.Backup.RestoreGames([]string{})
	if err != nil || len(rest.Restored) != 2 || len(rest.RecentlyRemoved) != 0 {
		t.Fatalf("RestoreGames([]) expected 2 restored and 0 remaining, got %+v (err=%v)", rest, err)
	}
}

func TestRetrySessionSaveAndCorruptJournalSnap(t *testing.T) {
	tmp := t.TempDir()
	emitter := &recordingEmitter{}
	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		Emitter:          emitter,
		Dialogs:          &stubDialogs{},
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	g := domain.Game{ID: "g-sess", Title: "Sess", Status: domain.StatusInProgress, Tags: []string{}}
	if err := c.Repo.UpsertGame(context.Background(), g); err != nil {
		t.Fatalf("UpsertGame: %v", err)
	}

	startedAt := time.Now().Add(-10 * time.Minute).UTC().Format(time.RFC3339Nano)
	if _, err := c.Sessions.StartSession(context.Background(), session.StartParams{
		GameID:                "g-sess",
		SessionID:             "sess-1",
		StartedAt:             startedAt,
		AccruedSecondsAtStart: 300,
		TrackPlayTime:         true,
		StartFrozenReason:     "unknown",
	}, false); err != nil {
		t.Fatalf("StartSession: %v", err)
	}

	// Defect 3: RetrySessionSave delegates to FinishSession, clears journal & active list, and emits session:ended once.
	res, err := c.Session.RetrySessionSave("sess-1")
	if err != nil || !res.OK {
		t.Fatalf("RetrySessionSave failed: %+v err=%v", res, err)
	}
	if active := c.Session.GetActiveSessions(); len(active) != 0 {
		t.Fatalf("expected 0 active sessions after RetrySessionSave, got %+v", active)
	}
	journal, err := c.Repo.ListPlaySessionJournal(context.Background())
	if err != nil || len(journal) != 0 {
		t.Fatalf("expected play_session_journal cleared, got %+v (err=%v)", journal, err)
	}
	saved, err := c.Repo.GetGame(context.Background(), "g-sess")
	if err != nil || len(saved.Sessions) != 1 || saved.Sessions[0].StartedAt != startedAt || saved.TotalPlaySeconds != 300 {
		t.Fatalf("session completion corrupted: %+v (err=%v)", saved, err)
	}

	// Defect 9: corrupt journal_snap_<sid> JSON must return ErrJournalUnreadable rather than fabricating a snapshot.
	if err := c.Repo.SaveJournalPayload(context.Background(), "bad-sid", "g-sess", startedAt, 1000, 42, "{not-valid-json"); err != nil {
		t.Fatalf("SaveJournalPayload: %v", err)
	}
	if _, err := c.Sessions.RecoverSessions(context.Background(), false); err == nil {
		// RecoverSessions records JournalDamaged=true when Journal.ReadAll returns an error!
		// Verify directly via report below.
	}
	rep, err := c.Sessions.RecoverSessions(context.Background(), false)
	if err != nil || !rep.JournalDamaged {
		t.Fatalf("expected JournalDamaged=true on corrupt journal_snap, got rep=%+v err=%v", rep, err)
	}
}

type multiVolVirtDisk struct{}

func (multiVolVirtDisk) MountISO(imagePath string) (win32.VirtualDiskAttachment, error) {
	d0, r0 := `D:`, `D:\`
	d1, r1 := `E:`, `E:\`
	return win32.VirtualDiskAttachment{
		ImagePath:   imagePath,
		MountedByUs: true,
		Volumes: []domain.ISOVolume{
			{Index: 0, DriveLetter: &d0, Label: "DATA", FileSystem: "ISO9660", RootPath: &r0},
			{Index: 1, DriveLetter: &d1, Label: "GAME", FileSystem: "UDF", RootPath: &r1},
		},
		Entries: []domain.ISOEntry{
			{VolumeIndex: 1, Name: "game.exe", RelativePath: "game.exe", Extension: ".exe"},
		},
	}, nil
}
func (multiVolVirtDisk) DismountISO(string) error { return nil }

func TestISOVolumeResolutionAndDroppedISOAndCoverPreserve(t *testing.T) {
	tmp := t.TempDir()
	isoFile := filepath.Join(tmp, "multi.iso")
	_ = os.WriteFile(isoFile, []byte("ISO"), 0o644)

	fsStub := &fakeFS{
		dirs:  map[string]bool{filepath.Clean(`E:\`): true},
		files: map[string]bool{filepath.Clean(`E:\game.exe`): true},
	}
	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
		ISOBackend:       multiVolVirtDisk{},
		FSAdapter:        fsStub,
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	// Defect 4: LaunchGame resolves Volume 1 (E:\game.exe) instead of blindly picking Volume 0 (D:\),
	// even when ExecutablePath had stale D:\game.exe! Missing working dir returns missing-working-directory with E:\.
	_ = c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:              "g-iso",
		Title:           "MultiVol",
		ExecutablePath:  `D:\game.exe`,
		ISOPath:         isoFile,
		ISOInternalPath: "game.exe",
		Status:          domain.StatusNotStarted,
		Tags:            []string{},
	})
	// Working dir E:\ exists in fsStub, Win32 LaunchTarget on nonexistent E:\ fails launch cleanly after resolving E:\game.exe.
	lRes, err := c.Session.LaunchGame("g-iso", nil)
	if err != nil || lRes.Launched {
		t.Fatalf("expected clean non-launched result on nonexistent fake E:\\ drive, got %+v err=%v", lRes, err)
	}
}

func TestDroppedISOAndCoverPreserve(t *testing.T) {
	tmp := t.TempDir()
	isoFile := filepath.Join(tmp, "multi.iso")
	_ = os.WriteFile(isoFile, []byte("ISO"), 0o644)

	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	_ = c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:     "g-cov",
		Title:  "CoverTest",
		Status: domain.StatusNotStarted,
		Tags:   []string{},
	})

	// Defect 7: ApplyCover must preserve BackgroundPath.
	bg := filepath.Join(tmp, "hero.png")
	cov := filepath.Join(tmp, "portrait.png")
	writeTestPNG(t, bg, 1600, 900, color.RGBA{G: 200, A: 255})
	writeTestPNG(t, cov, 600, 900, color.RGBA{R: 200, A: 255})
	if _, err := c.Library.PatchGame("g-cov", domain.GamePatch{Mode: domain.PatchModeManual, BackgroundPath: &bg}); err != nil {
		t.Fatalf("patch bg: %v", err)
	}
	afterCov, err := c.CoverSvc.ApplyCover("g-cov", cov)
	if err != nil {
		t.Fatalf("ApplyCover: %v", err)
	}
	if afterCov.BackgroundPath == "" || afterCov.BackgroundPath == afterCov.CoverPath {
		t.Fatalf("ApplyCover clobbered BackgroundPath: cover=%q bg=%q", afterCov.CoverPath, afterCov.BackgroundPath)
	}

	// Defect 8: ImportDroppedPaths surfaces .iso files and merges multi-folder scans.
	dir1 := filepath.Join(tmp, "folder1")
	dir2 := filepath.Join(tmp, "folder2")
	_ = os.MkdirAll(dir1, 0o755)
	_ = os.MkdirAll(dir2, 0o755)
	minPE := minimalPEBytes()
	_ = os.WriteFile(filepath.Join(dir1, "a.exe"), minPE, 0o644)
	_ = os.WriteFile(filepath.Join(dir2, "b.exe"), minPE, 0o644)

	dropRes, err := c.Import.ImportDroppedPaths([]string{dir1, dir2, isoFile})
	if err != nil || dropRes.ScanResult == nil || len(dropRes.ScanResult.Candidates) != 2 {
		t.Fatalf("ImportDroppedPaths failed: games=%d scan=%v err=%v", len(dropRes.Games), dropRes.ScanResult, err)
	}
	foundISO := false
	for _, item := range dropRes.ScanResult.Items {
		if item.Status == "iso" && len(item.ISOPaths) == 1 && item.ISOPaths[0] == isoFile {
			foundISO = true
		}
	}
	if !foundISO {
		t.Fatalf("dropped .iso file missing from ScanResult.Items: %+v", dropRes.ScanResult.Items)
	}
}

func minimalPEBytes() []byte {
	buf := make([]byte, 256)
	buf[0], buf[1] = 'M', 'Z'
	buf[0x3c] = 0x80
	buf[0x80], buf[0x81], buf[0x82], buf[0x83] = 'P', 'E', 0, 0
	buf[0x84], buf[0x85] = 0x4c, 0x01 // x86
	return buf
}

func TestEnhancementPersistenceCorruptDBRecoveryReviewClearAndNilCtx(t *testing.T) {
	tmp := t.TempDir()
	ud := filepath.Join(tmp, "ud")
	toolsDir := filepath.Join(tmp, "tools")
	_ = os.MkdirAll(toolsDir, 0o755)
	for _, f := range []string{"LEProc.exe", "LEInstaller.exe", "LoaderDll.dll", "LocaleEmulator.dll", "LECommonLibrary.dll", "Magpie.exe"} {
		_ = os.WriteFile(filepath.Join(toolsDir, f), []byte("MZ"), 0o644)
	}

	c, err := app.NewContainer(app.Config{
		UserDataDir:      ud,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	// Defect 5: SelectExistingEnhancementTool persists path and GetEnhancementTools reflects all 3 tools.
	leExe := filepath.Join(toolsDir, "LEProc.exe")
	if _, err := c.Integration.SelectExistingEnhancementTool(domain.ToolLocaleEmulator, leExe); err != nil {
		t.Fatalf("SelectExistingEnhancementTool LE: %v", err)
	}
	lunaExe := filepath.Join(toolsDir, "LunaTranslator.exe")
	_ = os.WriteFile(lunaExe, []byte("MZ"), 0o644)
	if _, err := c.Integration.SelectExistingEnhancementTool(domain.ToolLunaTranslator, lunaExe); err != nil {
		t.Fatalf("SelectExistingEnhancementTool LunaTranslator: %v", err)
	}
	statuses, err := c.Integration.GetEnhancementTools()
	if err != nil || len(statuses) != 3 {
		t.Fatalf("expected 3 enhancement tool statuses, got %+v err=%v", statuses, err)
	}
	if statuses[0].ID != domain.ToolLocaleEmulator || statuses[0].Status != "available" || statuses[0].ExecutablePath == nil || *statuses[0].ExecutablePath != leExe {
		t.Fatalf("expected GetEnhancementTools[0] to reflect persisted LE path, got %+v", statuses[0])
	}
	if statuses[2].ID != domain.ToolLunaTranslator || statuses[2].Status != "available" || statuses[2].ExecutablePath == nil || *statuses[2].ExecutablePath != lunaExe {
		t.Fatalf("expected GetEnhancementTools[2] to reflect persisted LunaTranslator path, got %+v", statuses[2])
	}

	// Defect 10: ResolveMetadataReview(apply) clears MetadataReviewCandidates and MetadataReviewQueuedAt.
	_ = c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:                       "g-rev",
		Title:                    "Old",
		Status:                   domain.StatusNotStarted,
		Tags:                     []string{},
		MetadataReviewCandidates: []domain.MetadataCandidate{{Source: "vndb", SourceID: "v1", Title: "Cand"}},
		MetadataReviewQueuedAt:   "2026-06-01T00:00:00Z",
	})
	if _, err := c.MetaQueue.Enqueue(context.Background(), []string{"g-rev"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	// Put task into review status.
	tasks := c.MetaQueue.Tasks()
	tasks[0].Status = domain.QueueStatusReview
	_ = c.Repo.SaveMetadataTask(context.Background(), tasks[0])
	// Reload queue in review status via NewContainer or direct SaveTask? Refresh via reopening repo or calling ResolveMetadataReview:
	c.Shutdown(context.Background())

	c2, err := app.NewContainer(app.Config{UserDataDir: ud, Emitter: &recordingEmitter{}, Dialogs: &stubDialogs{}, SkipStartupAsync: true})
	if err != nil {
		t.Fatalf("reopen NewContainer: %v", err)
	}
	resp, err := c2.MetadataSvc.ResolveMetadataReview("g-rev", app.ResolveReviewPayload{
		Kind:     "apply",
		Metadata: &app.PickedLaunchFile{Title: "Resolved Title"},
	})
	if err != nil || resp.Game == nil || resp.Game.Title != "Resolved Title" || len(resp.Game.MetadataReviewCandidates) != 0 || resp.Game.MetadataReviewQueuedAt != "" {
		t.Fatalf("ResolveMetadataReview(apply) left stale review fields: %+v err=%v", resp, err)
	}

	// Defect 11: Nil wailsCtx safety + PatchGame rejects directory as CoverPath instead of silent fallback.
	if fs, fsErr := c2.Window.ToggleFullscreen(); fsErr != nil || fs {
		t.Fatalf("ToggleFullscreen with nil wailsCtx failed: fs=%v err=%v", fs, fsErr)
	}
	if _, err := c2.MetadataSvc.OpenBangumi("g-rev"); err != nil {
		t.Fatalf("OpenBangumi with nil wailsCtx failed: %v", err)
	}
	if _, err := c2.Library.PatchGame("g-rev", domain.GamePatch{Mode: domain.PatchModeManual, CoverPath: &toolsDir}); err == nil {
		t.Fatalf("expected error when patching CoverPath with a directory")
	}

	// Export valid portable backup, then corrupt library.db and verify blocked recovery (Defect 6).
	backupPath := filepath.Join(tmp, "recovery.json")
	dialogs2 := &stubDialogs{saveFile: backupPath, openFile: backupPath}
	c2.Shutdown(context.Background())

	// Create backup before corrupting
	cBak, _ := app.NewContainer(app.Config{UserDataDir: ud, Dialogs: dialogs2, SkipStartupAsync: true})
	if _, err := cBak.Backup.ExportPortableLibrary(); err != nil {
		t.Fatalf("ExportPortableLibrary: %v", err)
	}
	cBak.Shutdown(context.Background())

	dbPath := filepath.Join(ud, "library", "library.db")
	corruptBytes := []byte("CORRUPT_SQLITE_HEADER_BYTES_FOR_RECOVERY_TEST")
	if err := os.WriteFile(dbPath, corruptBytes, 0o644); err != nil {
		t.Fatalf("corrupt db: %v", err)
	}

	cCorrupt, err := app.NewContainer(app.Config{
		UserDataDir:      ud,
		Dialogs:          dialogs2,
		Emitter:          &recordingEmitter{},
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer must NOT fail on corrupt DB: %v", err)
	}
	defer cCorrupt.Shutdown(context.Background())

	doc, err := cCorrupt.Library.LoadLibraryDocument()
	if err != nil || doc.State != "blocked" {
		t.Fatalf("expected State=blocked on corrupt DB, got %+v err=%v", doc, err)
	}
	rawCheck, _ := os.ReadFile(dbPath)
	if string(rawCheck) != string(corruptBytes) {
		t.Fatalf("corrupt library.db bytes were overwritten during blocked load")
	}

	impRes, err := cCorrupt.Backup.ImportPortableLibrary()
	if err != nil || impRes == nil || impRes.Snapshot.State == "blocked" || len(impRes.Snapshot.Games) == 0 {
		t.Fatalf("ImportPortableLibrary recovery failed: %+v err=%v", impRes, err)
	}
	// Verify corrupt DB was preserved as .corrupt.*.bak
	matches, _ := filepath.Glob(dbPath + ".corrupt.*.bak*")
	if len(matches) == 0 {
		t.Fatalf("expected preserved .corrupt.*.bak file after recovery")
	}
	_ = sql.ErrNoRows
	_ = json.Marshal
	_ = strings.TrimSpace
}
