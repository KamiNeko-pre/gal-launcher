package app_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/launcher"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
	"gal-launcher-v2/internal/session"
	"gal-launcher-v2/internal/storage"
)

type spyConfirmDialogs struct {
	openFile       string
	saveFile       string
	openDir        string
	confirmChoice  int
	confirmCalls   int
	lastTitle      string
	lastMessage    string
	lastButtons    []string
}

func (d *spyConfirmDialogs) OpenFile(_, _ string, _ []app.DialogFilter) (string, error) {
	return d.openFile, nil
}
func (d *spyConfirmDialogs) SaveFile(_, _, _ string, _ []app.DialogFilter) (string, error) {
	return d.saveFile, nil
}
func (d *spyConfirmDialogs) OpenDirectory(_, _ string) (string, error) {
	return d.openDir, nil
}
func (d *spyConfirmDialogs) ConfirmChoice(title, message string, buttons []string, _, cancelIdx int) (int, error) {
	d.confirmCalls++
	d.lastTitle = title
	d.lastMessage = message
	d.lastButtons = append([]string(nil), buttons...)
	if d.confirmChoice >= 0 {
		return d.confirmChoice, nil
	}
	return cancelIdx, nil
}

func TestP1_3_InstanceLockPerLibraryAndSessionIDGuard(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "shared-ud")

	c1, err := app.NewContainer(app.Config{
		UserDataDir:      userData,
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
	})
	if err != nil {
		t.Fatalf("first NewContainer failed: %v", err)
	}
	c1Closed := false
	defer func() {
		if !c1Closed {
			c1.Shutdown(context.Background())
		}
	}()

	// Second container on the same UserDataDir must be rejected with CONFLICT.
	if c2, lockErr := app.NewContainer(app.Config{
		UserDataDir:      userData,
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
	}); lockErr == nil {
		c2.Shutdown(context.Background())
		t.Fatalf("expected second container on same userDataDir %q to fail with lock conflict", userData)
	} else {
		code, ok := domain.ErrorCodeOf(lockErr)
		if !ok || code != domain.ErrConflict || !strings.Contains(lockErr.Error(), "PID") {
			t.Fatalf("expected ErrConflict with holder PID message, got code=%v err=%v", code, lockErr)
		}
	}

	// Counterexample: a different UserDataDir opens cleanly alongside c1.
	cOther, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "other-ud"),
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
	})
	if err != nil {
		t.Fatalf("expected independent UserDataDir to succeed, got %v", err)
	}
	cOther.Shutdown(context.Background())

	// Seed game and verify session-ID mismatch/conflict guards even on direct shared store calls.
	ctx := context.Background()
	if err := c1.Repo.UpsertGame(ctx, domain.Game{
		ID:             "g-multi",
		Title:          "Multi Instance Game",
		ExecutablePath: filepath.Join(tmp, "game.exe"),
		Status:         domain.StatusNotStarted,
		Tags:           []string{},
		CreatedAt:      "2026-01-01T00:00:00Z",
		UpdatedAt:      "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	m2 := session.NewManager(session.ManagerConfig{Store: c1.Repo})
	defer func() { _ = m2.ShutdownSnapshot() }()

	if err := c1.Repo.StartSession(ctx, "g-multi", "sess-1", "2026-01-01T10:00:00Z"); err != nil {
		t.Fatalf("StartSession sess-1 failed: %v", err)
	}
	if _, err := m2.StartSession(ctx, session.StartParams{
		GameID:    "g-multi",
		SessionID: "sess-2",
		StartedAt: "2026-01-01T10:01:00Z",
	}, false); err == nil {
		t.Fatalf("expected concurrent StartSession sess-2 on active game to fail")
	}

	// Simulate stale session completing/clearing when DB owns sess-1 vs sess-other.
	if _, err := c1.Repo.CompleteSession(ctx, "g-multi", domain.PlaySession{
		SessionID:       "sess-stale",
		StartedAt:       "2026-01-01T09:00:00Z",
		EndedAt:         "2026-01-01T09:10:00Z",
		DurationSeconds: 600,
	}); err == nil {
		t.Fatalf("expected mismatched CompleteSession(sess-stale) to be rejected")
	}
	if err := c1.Repo.ClearActiveSessionForID(ctx, "g-multi", "sess-stale"); err == nil {
		t.Fatalf("expected mismatched ClearActiveSessionForID(sess-stale) to be rejected")
	}

	g, err := c1.Repo.GetGame(ctx, "g-multi")
	if err != nil {
		t.Fatal(err)
	}
	if g.CurrentSessionID == nil || *g.CurrentSessionID != "sess-1" || g.TotalPlaySeconds != 0 || g.PlayCount != 0 {
		t.Fatalf("expected active sess-1 and zero counters preserved after stale rejection, got %+v", g)
	}

	// Owner sess-1 completes cleanly.
	doneGame, err := c1.Repo.CompleteSession(ctx, "g-multi", domain.PlaySession{
		SessionID:       "sess-1",
		StartedAt:       "2026-01-01T10:00:00Z",
		EndedAt:         "2026-01-01T10:05:00Z",
		DurationSeconds: 300,
	})
	if err != nil {
		t.Fatalf("expected owner CompleteSession(sess-1) to succeed, got %v", err)
	}
	if doneGame.CurrentSessionID != nil || doneGame.TotalPlaySeconds != 300 || doneGame.PlayCount != 1 {
		t.Fatalf("unexpected game state after sess-1 completion: %+v", doneGame)
	}

	// Shutting down c1 releases library.lock so a fresh container can reopen it.
	c1.Shutdown(context.Background())
	c1Closed = true
	deadline := time.Now().Add(2 * time.Second)
	var cReopen *app.Container
	for {
		cReopen, err = app.NewContainer(app.Config{
			UserDataDir:      userData,
			SkipStartupAsync: true,
			Emitter:          &recordingEmitter{},
			Dialogs:          &stubDialogs{},
		})
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("expected reopened container after Shutdown to acquire lock, got %v", err)
	}
	cReopen.Shutdown(context.Background())
}

func TestP1_2_ArchiveSkipsRecycleOnSharedInstallDirAndAllowsIsolated(t *testing.T) {
	tmp := t.TempDir()
	sharedDir := filepath.Join(tmp, "BundleFolder")
	isolatedDir := filepath.Join(tmp, "IsolatedFolder")
	if err := os.MkdirAll(sharedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(isolatedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmdA := filepath.Join(sharedDir, "gameA.cmd")
	cmdB := filepath.Join(sharedDir, "gameB.cmd")
	exeIsolated := filepath.Join(isolatedDir, "solo.exe")
	for _, f := range []string{cmdA, cmdB, exeIsolated} {
		if err := os.WriteFile(f, []byte("@echo off\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var recycledPaths []string
	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
		RecycleFn: func(p string) error {
			recycledPaths = append(recycledPaths, p)
			return os.RemoveAll(p)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	dropA, err := c.Import.ImportDroppedPaths([]string{cmdA})
	if err != nil || len(dropA.Games) != 1 {
		t.Fatalf("ImportDroppedPaths(cmdA) failed: %+v err=%v", dropA, err)
	}
	dropB, err := c.Import.ImportDroppedPaths([]string{cmdB})
	if err != nil || len(dropB.Games) != 1 {
		t.Fatalf("ImportDroppedPaths(cmdB) failed: %+v err=%v", dropB, err)
	}
	dropC, err := c.Import.ImportDroppedPaths([]string{exeIsolated})
	if err != nil || len(dropC.Games) != 1 {
		t.Fatalf("ImportDroppedPaths(exeIsolated) failed: %+v err=%v", dropC, err)
	}
	gameA := dropA.Games[0]
	gameB := dropB.Games[0]
	gameC := dropC.Games[0]

	// Archiving Shared A with MoveFilesToRecycleBin=true must preserve Shared B's folder and files.
	resA, err := c.Backup.ArchiveGame(app.ArchiveGameRequest{
		GameID:                gameA.ID,
		MoveFilesToRecycleBin: true,
	})
	if err != nil {
		t.Fatalf("ArchiveGame(Shared A) failed: %v", err)
	}
	if len(recycledPaths) != 0 || resA.MovedToRecycleBin {
		t.Fatalf("expected RecycleFn NOT to be called on shared dir, recycled=%+v moved=%v", recycledPaths, resA.MovedToRecycleBin)
	}
	if !resA.Game.Archived || !strings.Contains(resA.RecycleWarning, "gameB") {
		t.Fatalf("expected Game A archived with warning naming gameB, got %+v", resA)
	}
	if _, err := os.Stat(cmdB); err != nil {
		t.Fatalf("expected Shared B launch file %q to remain intact, stat err=%v", cmdB, err)
	}
	if loadedB, err := c.Repo.GetGame(context.Background(), gameB.ID); err != nil || loadedB.Archived {
		t.Fatalf("expected Shared B untouched in repo, got %+v err=%v", loadedB, err)
	}

	// Counterexample: Solo C in its own isolated install directory STILL recycles normally.
	resC, err := c.Backup.ArchiveGame(app.ArchiveGameRequest{
		GameID:                gameC.ID,
		MoveFilesToRecycleBin: true,
	})
	if err != nil {
		t.Fatalf("ArchiveGame(Solo C) failed: %v", err)
	}
	if !resC.MovedToRecycleBin || len(recycledPaths) != 1 || recycledPaths[0] != isolatedDir {
		t.Fatalf("expected Solo C isolated dir %q to be recycled, got recycled=%+v res=%+v", isolatedDir, recycledPaths, resC)
	}
}

func TestP1_1_BackupRestoreBlocksActiveSessionPromptsScopeAndSnapshots(t *testing.T) {
	tmp := t.TempDir()
	oldBackupPath := filepath.Join(tmp, "old-backup.json")
	if err := os.WriteFile(oldBackupPath, []byte(`{
		"version": 1,
		"games": [{
			"id": "g-old",
			"title": "Old Game Only",
			"status": "未开始",
			"tags": [],
			"totalPlaySeconds": 120,
			"playCount": 1
		}],
		"bookshelves": []
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	dlg := &spyConfirmDialogs{openFile: oldBackupPath, confirmChoice: 1} // user cancels initially
	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          dlg,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	ctx := context.Background()
	currentGame := domain.Game{
		ID:               "g-curr",
		Title:            "Current Timing Game",
		ExecutablePath:   filepath.Join(tmp, "curr.exe"),
		Status:           domain.StatusInProgress,
		TotalPlaySeconds: 900,
		PlayCount:        3,
		Tags:             []string{},
		CreatedAt:        "2026-01-01T00:00:00Z",
		UpdatedAt:        "2026-01-01T00:00:00Z",
	}
	if err := c.Repo.UpsertGame(ctx, currentGame); err != nil {
		t.Fatal(err)
	}
	if err := c.Repo.StartSession(ctx, "g-curr", "sess-live", "2026-01-01T12:00:00Z"); err != nil {
		t.Fatal(err)
	}

	// 1. Active timing session MUST block restore BEFORE touching the library.
	if res, rErr := c.Backup.ImportPortableLibrary(); rErr == nil || res != nil {
		t.Fatalf("expected active timing session to block ImportPortableLibrary, got res=%+v err=%v", res, rErr)
	} else if code, ok := domain.ErrorCodeOf(rErr); !ok || code != domain.ErrGameRunning {
		t.Fatalf("expected ErrGameRunning when timing active, got code=%v err=%v", code, rErr)
	}
	if dlg.confirmCalls != 0 {
		t.Fatalf("expected no confirm dialog while active session blocks restore, got %d", dlg.confirmCalls)
	}

	// Finish active session cleanly -> total playtime becomes 960s.
	if _, err := c.Repo.CompleteSession(ctx, "g-curr", domain.PlaySession{
		SessionID:       "sess-live",
		StartedAt:       "2026-01-01T12:00:00Z",
		EndedAt:         "2026-01-01T12:01:00Z",
		DurationSeconds: 60,
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Cancelling overwrite confirmation keeps live library untouched.
	resCancel, err := c.Backup.ImportPortableLibrary()
	if err != nil || resCancel != nil {
		t.Fatalf("expected cancelled restore to return nil without error, got res=%+v err=%v", resCancel, err)
	}
	if dlg.confirmCalls != 1 || !strings.Contains(dlg.lastMessage, "1 款作品") || !strings.Contains(dlg.lastMessage, "自动保存当前数据库副本") {
		t.Fatalf("expected confirm prompt explaining scope and pre-restore backup, got title=%q msg=%q", dlg.lastTitle, dlg.lastMessage)
	}
	stillCurr, err := c.Repo.GetGame(ctx, "g-curr")
	if err != nil || stillCurr.TotalPlaySeconds != 960 {
		t.Fatalf("expected live library preserved after cancel, got %+v err=%v", stillCurr, err)
	}

	// 3. Confirming overwrite creates readable pre-restore SQLite snapshot preserving Current Timing Game.
	dlg.confirmChoice = 0
	resOK, err := c.Backup.ImportPortableLibrary()
	if err != nil || resOK == nil {
		t.Fatalf("expected confirmed restore to succeed, got res=%+v err=%v", resOK, err)
	}
	if resOK.PreRestoreBackupPath == "" {
		t.Fatalf("expected non-empty PreRestoreBackupPath on response")
	}
	snapRepo, err := storage.Open(resOK.PreRestoreBackupPath)
	if err != nil {
		t.Fatalf("expected PreRestoreBackupPath %q to be valid readable SQLite DB: %v", resOK.PreRestoreBackupPath, err)
	}
	snapGame, snapErr := snapRepo.GetGame(ctx, "g-curr")
	_ = snapRepo.Close()
	if snapErr != nil || snapGame.TotalPlaySeconds != 960 {
		t.Fatalf("expected pre-restore snapshot to preserve g-curr with 960s playtime, got %+v err=%v", snapGame, snapErr)
	}
	if len(resOK.Snapshot.Games) != 1 || resOK.Snapshot.Games[0].ID != "g-old" {
		t.Fatalf("expected restored library to contain Old Game Only, got %+v", resOK.Snapshot.Games)
	}
}

func TestUpgrade_DetectAndMigrateLegacyV3Library(t *testing.T) {
	tmp := t.TempDir()
	legacyUD := filepath.Join(tmp, "legacy-gal-launcher")
	if err := os.MkdirAll(filepath.Join(legacyUD, "library"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyUD, "library", "games.json"), []byte(`{
		"version": 1,
		"games": [{
			"id": "legacy-1",
			"title": "CLANNAD",
			"status": "已通关",
			"tags": ["催泪"],
			"totalPlaySeconds": 3600,
			"playCount": 4
		}],
		"bookshelves": []
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GAL_LAUNCHER_V2_LEGACY_USER_DATA", legacyUD)

	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "v2-ud"),
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	detected := c.Backup.DetectLegacyV3Library()
	if !detected.Found || detected.GameCount != 1 || detected.UserDataDir != legacyUD {
		t.Fatalf("expected DetectLegacyV3Library to locate %q with 1 game, got %+v", legacyUD, detected)
	}

	res, err := c.Backup.ImportLegacyV3Library(detected.GamesFilePath)
	if err != nil || res == nil || len(res.Games) != 1 || res.Games[0].Title != "CLANNAD" {
		t.Fatalf("ImportLegacyV3Library failed: %+v err=%v", res, err)
	}
}

func TestP2_7_ManualSaveBackupAndRestoreExpandGameDir(t *testing.T) {
	tmp := t.TempDir()
	gameDir := filepath.Join(tmp, "MyVisualNovel")
	saveDir := filepath.Join(gameDir, "savedata")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(gameDir, "game.exe")
	if err := os.WriteFile(exePath, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	saveFile := filepath.Join(saveDir, "slot1.sav")
	if err := os.WriteFile(saveFile, []byte("chapter-1"), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	ctx := context.Background()
	for _, tc := range []struct {
		id          string
		installPath string
	}{
		{id: "g-with-install", installPath: gameDir},
		{id: "g-fallback-exe-dir", installPath: ""},
	} {
		if err := c.Repo.UpsertGame(ctx, domain.Game{
			ID:             tc.id,
			Title:          tc.id,
			ExecutablePath: exePath,
			InstallPath:    tc.installPath,
			SavePaths:      []string{`%GAME_DIR%\savedata`},
			Status:         domain.StatusInProgress,
			Tags:           []string{},
			CreatedAt:      "2026-01-01T00:00:00Z",
			UpdatedAt:      "2026-01-01T00:00:00Z",
		}); err != nil {
			t.Fatal(err)
		}

		backup, err := c.Backup.CreateSaveBackup(tc.id)
		if err != nil || backup.ID == "" {
			t.Fatalf("[%s] CreateSaveBackup with %%GAME_DIR%% failed: %+v err=%v", tc.id, backup, err)
		}

		if err := os.WriteFile(saveFile, []byte("corrupted-or-chapter-9"), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := c.Backup.RestoreSaveBackup(tc.id, backup.ID)
		if err != nil {
			t.Fatalf("[%s] RestoreSaveBackup with %%GAME_DIR%% failed: %v", tc.id, err)
		}
		if res.PreRestoreBackup.ID == "" {
			t.Fatalf("[%s] expected pre-restore snapshot ID", tc.id)
		}
		restored, err := os.ReadFile(saveFile)
		if err != nil || string(restored) != "chapter-1" {
			t.Fatalf("[%s] expected restored save 'chapter-1', got %q err=%v", tc.id, restored, err)
		}
	}
}

type blockingReadDirFS struct {
	inner     launcher.FSAdapter
	blockDir1 string
	entered1  chan struct{}
	once1     sync.Once
	release1  chan struct{}

	blockDir2 string
	entered2  chan struct{}
	once2     sync.Once
	release2  chan struct{}
}

func (f *blockingReadDirFS) Stat(p string) (fs.FileInfo, error) {
	return f.inner.Stat(p)
}

func (f *blockingReadDirFS) Open(p string) (*os.File, error) {
	return f.inner.Open(p)
}

func (f *blockingReadDirFS) ReadDir(p string) ([]fs.DirEntry, error) {
	clean := filepath.Clean(p)
	if f.blockDir1 != "" && strings.EqualFold(clean, filepath.Clean(f.blockDir1)) {
		f.once1.Do(func() { close(f.entered1) })
		<-f.release1
	} else if f.blockDir2 != "" && strings.EqualFold(clean, filepath.Clean(f.blockDir2)) {
		f.once2.Do(func() { close(f.entered2) })
		<-f.release2
	}
	return f.inner.ReadDir(p)
}

func TestP2_6_HungReadDirCancelsAndTimesOutAndNewScanSurvivesOldExit(t *testing.T) {
	tmp := t.TempDir()
	dir1 := filepath.Join(tmp, "scan-1")
	dir2 := filepath.Join(tmp, "scan-2")
	for _, d := range []string{dir1, dir2} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "game.exe"), []byte("MZ"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	bfs := &blockingReadDirFS{
		inner:     launcher.OSFS{},
		blockDir1: dir1,
		entered1:  make(chan struct{}),
		release1:  make(chan struct{}),
		blockDir2: dir2,
		entered2:  make(chan struct{}),
		release2:  make(chan struct{}),
	}
	defer func() {
		select {
		case <-bfs.release1:
		default:
			close(bfs.release1)
		}
		select {
		case <-bfs.release2:
		default:
			close(bfs.release2)
		}
	}()

	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
		FSAdapter:        bfs,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	// 1. Timeout on stalled ReadDir must return promptly with TimeLimitReached=true.
	tStart := time.Now()
	tRes, err := c.Import.ScanLaunchCandidates(dir1, &domain.LaunchScanOptions{MaxDurationMs: 60})
	if err != nil {
		t.Fatalf("timed-out scan returned unexpected error: %v", err)
	}
	if !tRes.TimeLimitReached || !tRes.LimitReached {
		t.Fatalf("expected TimeLimitReached=true on stalled ReadDir, got %+v", tRes)
	}
	if elapsed := time.Since(tStart); elapsed > 1500*time.Millisecond {
		t.Fatalf("expected timeout to interrupt stalled ReadDir quickly, took %s", elapsed)
	}

	// Reset once1/entered1 for cancellation + scanSeq race test.
	bfs.once1 = sync.Once{}
	bfs.entered1 = make(chan struct{})

	type scanOutcome struct {
		res domain.LaunchScanResult
		err error
	}
	ch1 := make(chan scanOutcome, 1)
	go func() {
		r, e := c.Import.ScanLaunchCandidates(dir1, nil)
		ch1 <- scanOutcome{r, e}
	}()
	select {
	case <-bfs.entered1:
	case <-time.After(2 * time.Second):
		t.Fatal("Scan #1 did not enter blocked ReadDir")
	}

	// Start Scan #2 while Scan #1 is still blocked inside ReadDir. Scan #1 is cancelled by Scan #2,
	// returns immediately without waiting for release1, and MUST NOT clear Scan #2's cancel handle!
	select {
	case out1 := <-ch1:
		t.Fatalf("Scan #1 should still be blocking before Scan #2 starts, got %+v", out1)
	default:
	}

	ch2 := make(chan scanOutcome, 1)
	go func() {
		r, e := c.Import.ScanLaunchCandidates(dir2, nil)
		ch2 <- scanOutcome{r, e}
	}()
	select {
	case out1 := <-ch1:
		if out1.err != nil || !out1.res.Cancelled {
			t.Fatalf("expected Scan #1 cancelled cleanly upon Scan #2 start, got %+v", out1)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Scan #1 failed to return promptly while ReadDir remained blocked")
	}

	select {
	case <-bfs.entered2:
	case <-time.After(2 * time.Second):
		t.Fatal("Scan #2 did not enter blocked ReadDir")
	}

	// Unblock Scan #1 goroutine AFTER Scan #2 started (no-op for scanCancel because scanSeq changed).
	close(bfs.release1)
	time.Sleep(30 * time.Millisecond)

	// Cancel Scan #2 explicitly -> CancelLaunchScan MUST still hold Scan #2's cancel handle!
	if !c.Import.CancelLaunchScan() {
		t.Fatal("expected CancelLaunchScan() to return true for active Scan #2 even after Scan #1 unwound")
	}
	select {
	case out2 := <-ch2:
		if out2.err != nil || !out2.res.Cancelled {
			t.Fatalf("expected Scan #2 cancelled promptly while ReadDir stalled, got %+v", out2)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Scan #2 hung instead of cancelling immediately")
	}
	close(bfs.release2)
}

type payloadCaptureEmitter struct {
	mu      sync.Mutex
	records []emittedEvent
}

type emittedEvent struct {
	name    string
	payload map[string]any
}

func (e *payloadCaptureEmitter) Emit(name string, data ...any) {
	rec := emittedEvent{name: name}
	if len(data) > 0 {
		raw, _ := json.Marshal(data[0])
		_ = json.Unmarshal(raw, &rec.payload)
	}
	e.mu.Lock()
	e.records = append(e.records, rec)
	e.mu.Unlock()
}

func (e *payloadCaptureEmitter) list(name string) []map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []map[string]any
	for _, r := range e.records {
		if r.name == name {
			out = append(out, r.payload)
		}
	}
	return out
}

func TestP2_4_And_P2_5_MetadataProgressIncludesUpdatedGameAndCancelEmitsStopped(t *testing.T) {
	tmp := t.TempDir()
	enteredSecond := make(chan struct{})
	var secondOnce sync.Once
	releaseSecond := make(chan struct{})
	defer func() {
		select {
		case <-releaseSecond:
		default:
			close(releaseSecond)
		}
	}()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Filters []string `json:"filters"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		query := ""
		if len(body.Filters) >= 3 {
			query = strings.ToLower(body.Filters[2])
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(query, "holdme") {
			secondOnce.Do(func() { close(enteredSecond) })
			<-releaseSecond
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{
					"id":       "v99",
					"title":    "CLANNAD",
					"alttitle": "クラナド",
					"titles":   []map[string]any{{"title": "CLANNAD 权威中文名", "lang": "zh-Hans", "official": true, "main": false}},
					"released": "2004-04-28",
					"developers": []map[string]any{
						{"name": "Key", "original": "Key"},
					},
				},
			},
		})
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test"})
	emitter := &payloadCaptureEmitter{}
	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		SkipStartupAsync: true,
		Emitter:          emitter,
		Dialogs:          &stubDialogs{},
		NetClient:        nc,
		MetadataService: &metadata.Service{
			VNDB: &metadata.VNDBClient{Client: nc, BaseURL: srv.URL},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	ctx := context.Background()
	if _, err := c.Repo.SaveMachinePreferences(ctx, domain.MachinePreferences{
		MetadataProviders: domain.ProviderSettings{
			Disabled: []string{"steam", "steamgriddb", "ymgal", "bangumi", "community", "dlsite", "galgamewiki"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	for _, g := range []domain.Game{
		{ID: "g-first", Title: "clannad", Status: domain.StatusNotStarted, Tags: []string{}, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"},
		{ID: "g-hold-1", Title: "holdme-1", Status: domain.StatusNotStarted, Tags: []string{}, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"},
		{ID: "g-hold-2", Title: "holdme-2", Status: domain.StatusNotStarted, Tags: []string{}, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"},
		{ID: "g-pending", Title: "after-cancel", Status: domain.StatusNotStarted, Tags: []string{}, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"},
	} {
		if err := c.Repo.UpsertGame(ctx, g); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := c.MetadataSvc.EnqueueMetadata([]string{"g-first"}); err != nil {
		t.Fatal(err)
	}

	// Wait for g-first auto-completed metadata:progress event and verify payload carries updated game object!
	deadline := time.Now().Add(3 * time.Second)
	var matchedPayload map[string]any
	for time.Now().Before(deadline) {
		for _, p := range emitter.list("metadata:progress") {
			taskMap, _ := p["task"].(map[string]any)
			if taskMap != nil && taskMap["gameId"] == "g-first" && taskMap["status"] == "auto-completed" {
				matchedPayload = p
				break
			}
		}
		if matchedPayload != nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if matchedPayload == nil {
		t.Fatalf("did not receive auto-completed metadata:progress event for g-first")
	}
	gameMap, _ := matchedPayload["game"].(map[string]any)
	if gameMap == nil || gameMap["title"] != "CLANNAD 权威中文名" || gameMap["developer"] != "Key" {
		t.Fatalf("expected metadata:progress to include updated authoritative game object, got %+v", matchedPayload["game"])
	}

	// Enqueue 3 items (2 fill concurrency while g-pending sits in pending), then CancelMetadataQueue.
	if _, err := c.MetadataSvc.EnqueueMetadata([]string{"g-hold-1", "g-hold-2", "g-pending"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-enteredSecond:
	case <-time.After(2 * time.Second):
		t.Fatal("background metadata worker did not hit holdme server")
	}
	cancelSum, err := c.MetadataSvc.CancelMetadataQueue()
	if err != nil {
		t.Fatal(err)
	}
	if !cancelSum.Cancelled {
		t.Fatalf("expected CancelMetadataQueue to mark cancelled=true, got %+v", cancelSum)
	}

	// Verify CancelMetadataQueue also emitted a metadata:progress event with cancelled=true.
	foundCancelledEvent := false
	for _, p := range emitter.list("metadata:progress") {
		if b, _ := p["cancelled"].(bool); b {
			foundCancelledEvent = true
			break
		}
	}
	if !foundCancelledEvent {
		t.Fatalf("expected CancelMetadataQueue to emit metadata:progress with cancelled=true")
	}
	close(releaseSecond)

	// ResumeMetadataQueue resumes cleanly without stale cancelled flag.
	resumed, err := c.MetadataSvc.ResumeMetadataQueue()
	if err != nil || resumed.Cancelled {
		t.Fatalf("expected ResumeMetadataQueue to clear cancelled, got %+v err=%v", resumed, err)
	}
}
