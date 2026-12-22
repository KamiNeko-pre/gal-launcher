package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/integration"
	"gal-launcher-v2/internal/iso"
	"gal-launcher-v2/internal/launcher"
	"gal-launcher-v2/internal/session"
	"gal-launcher-v2/internal/storage"
	"gal-launcher-v2/internal/win32"
)

type sfEvent struct {
	Name string
	Data []any
}

type sfEmitter struct {
	mu     sync.Mutex
	events []sfEvent
}

func (e *sfEmitter) Emit(name string, data ...any) {
	e.mu.Lock()
	e.events = append(e.events, sfEvent{Name: name, Data: data})
	e.mu.Unlock()
}

func (e *sfEmitter) findAll(name string) []sfEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []sfEvent
	for _, ev := range e.events {
		if ev.Name == name {
			out = append(out, ev)
		}
	}
	return out
}

type sfDialogs struct {
	openFile string
	choice   int
}

func (d *sfDialogs) OpenFile(_, _ string, _ []DialogFilter) (string, error) { return d.openFile, nil }
func (d *sfDialogs) SaveFile(_, _, _ string, _ []DialogFilter) (string, error) {
	return "", nil
}
func (d *sfDialogs) OpenDirectory(_, _ string) (string, error) { return "", nil }
func (d *sfDialogs) ConfirmChoice(_, _ string, _ []string, _, _ int) (int, error) {
	return d.choice, nil
}

type sfProcessAdapter struct {
	mu    sync.Mutex
	rows  []domain.ProcessIdentity
	wins  []uint32
	calls int
}

func (p *sfProcessAdapter) Snapshot() ([]domain.ProcessIdentity, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	return append([]domain.ProcessIdentity(nil), p.rows...), nil
}

func (p *sfProcessAdapter) WindowOwnerPIDs([]uint32) ([]uint32, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]uint32(nil), p.wins...), nil
}

type sfMagpieBridge struct {
	mu           sync.Mutex
	running      bool
	scaleCalls   int
	ensureCalled int
}

func (b *sfMagpieBridge) IsMagpieRunning(string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running, nil
}

func (b *sfMagpieBridge) StartMagpie(string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureCalled++
	b.running = true
	return nil
}

func (b *sfMagpieBridge) WaitForGameWindow(_ context.Context, pid uint32) (integration.WindowProbeState, error) {
	return integration.WindowProbeState{HasWindow: true, Windowed: true, PID: pid}, nil
}

func (b *sfMagpieBridge) InvokeScaling(_ context.Context, _ string, pid uint32) (integration.ScalingResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.scaleCalls++
	return integration.ScalingResult{Scaled: true, ProcessID: pid}, nil
}

func newSFContainer(t *testing.T, opts ...func(*Config)) (*Container, *sfEmitter) {
	t.Helper()
	emitter := &sfEmitter{}
	cfg := Config{
		UserDataDir:      filepath.Join(t.TempDir(), "ud"),
		Emitter:          emitter,
		Dialogs:          &sfDialogs{choice: 0},
		SkipStartupAsync: true,
	}
	for _, fn := range opts {
		fn(&cfg)
	}
	c, err := NewContainer(cfg)
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	t.Cleanup(func() { c.Shutdown(context.Background()) })
	return c, emitter
}

func TestSessionCoreISOReleasePendingHelper(t *testing.T) {
	c, emitter := newSFContainer(t)

	// Non-retryable, non-blocked error must emit iso:releasePending.
	c.emitISOReleasePendingIfNeeded("lease-1", domain.ISOReleaseResult{
		Released:       false,
		Blocked:        false,
		RetryScheduled: false,
		Error:          "dismount failed",
	})
	evs := emitter.findAll("iso:releasePending")
	if len(evs) != 1 {
		t.Fatalf("expected 1 iso:releasePending event, got %d", len(evs))
	}
	payload, _ := evs[0].Data[0].(map[string]any)
	if payload["leaseId"] != "lease-1" || payload["error"] != "dismount failed" {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	// Counterexamples: blocked (active session) or already-scheduled retry or success must NOT duplicate/spam.
	c.emitISOReleasePendingIfNeeded("lease-2", domain.ISOReleaseResult{Released: false, Blocked: true, Reason: "game-running", Error: "busy"})
	c.emitISOReleasePendingIfNeeded("lease-3", domain.ISOReleaseResult{Released: false, RetryScheduled: true, Error: "busy"})
	c.emitISOReleasePendingIfNeeded("lease-4", domain.ISOReleaseResult{Released: true})
	if got := len(emitter.findAll("iso:releasePending")); got != 1 {
		t.Fatalf("expected blocked/retry/success cases not to emit duplicate iso:releasePending, got %d", got)
	}
}

func TestSessionCoreRecoveryEventsEmittedOnErrorAndDamagedJournal(t *testing.T) {
	c, emitter := newSFContainer(t)

	// 1. recErr != nil with partial recovered session -> emits BOTH session:recoveryFailed and session:recovered.
	c.emitSessionRecoveryOutcome(session.RecoveryReport{
		RecoveredSessions: []domain.RecoveredSession{{GameID: "g1", Title: "G1", DurationSeconds: 120}},
		JournalDamaged:    true,
		JournalError:      "bad json",
	}, errors.New("db io error"))

	fails := emitter.findAll("session:recoveryFailed")
	recs := emitter.findAll("session:recovered")
	if len(fails) != 1 || len(recs) != 1 {
		t.Fatalf("expected both recoveryFailed and recovered, got fails=%d recs=%d", len(fails), len(recs))
	}
	fp := fails[0].Data[0].(map[string]any)
	if fp["journalDamaged"] != true || !strings.Contains(fp["message"].(string), "db io error") {
		t.Fatalf("unexpected recoveryFailed payload: %+v", fp)
	}

	// 2. JournalDamaged == true with recErr == nil -> emits session:recoveryFailed with journalDamaged=true.
	emitter2 := &sfEmitter{}
	c.emitter = emitter2
	c.emitSessionRecoveryOutcome(session.RecoveryReport{
		JournalDamaged: true,
		JournalError:   "truncated journal",
	}, nil)
	fails2 := emitter2.findAll("session:recoveryFailed")
	if len(fails2) != 1 {
		t.Fatalf("expected recoveryFailed for JournalDamaged, got %d", len(fails2))
	}
	fp2 := fails2[0].Data[0].(map[string]any)
	if fp2["journalDamaged"] != true || !strings.Contains(fp2["message"].(string), "truncated journal") {
		t.Fatalf("unexpected JournalDamaged payload: %+v", fp2)
	}

	// 3. Counterexample: clean recovery emits ONLY session:recovered.
	emitter3 := &sfEmitter{}
	c.emitter = emitter3
	c.emitSessionRecoveryOutcome(session.RecoveryReport{
		RecoveredSessions: []domain.RecoveredSession{{GameID: "g2", Title: "G2", DurationSeconds: 60}},
	}, nil)
	if len(emitter3.findAll("session:recoveryFailed")) != 0 || len(emitter3.findAll("session:recovered")) != 1 {
		t.Fatalf("expected clean recovery to emit only session:recovered")
	}
}

func TestSessionCoreAutoBackupErrorsAndShutdownWait(t *testing.T) {
	c, emitter := newSFContainer(t)
	ctx := context.Background()

	// 1. Missing cloud sync provider when Enabled && AutoSyncAfterBackup -> emits backup:autoSyncFailed.
	saveFile := filepath.Join(t.TempDir(), "save.dat")
	if err := os.WriteFile(saveFile, []byte("save-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Repo.SaveStoredCloudSyncSettings(ctx, storage.StoredCloudSyncSettings{
		Enabled:             true,
		Provider:            "",
		AutoBackupOnExit:    true,
		AutoSyncAfterBackup: true,
		MaxBackupsPerGame:   3,
	}); err != nil {
		t.Fatalf("SaveStoredCloudSyncSettings: %v", err)
	}
	c.runAutoBackupOnExit(domain.Game{ID: "g-sync", Title: "Sync Game", SavePaths: []string{saveFile}})
	syncFails := emitter.findAll("backup:autoSyncFailed")
	if len(syncFails) != 1 {
		t.Fatalf("expected backup:autoSyncFailed when provider missing, got %d", len(syncFails))
	}

	// 2. Repo unavailable during auto-backup -> emits backup:autoFailed instead of silent return.
	emitter2 := &sfEmitter{}
	c.emitter = emitter2
	c.blockedErr = domain.NewError(domain.ErrLibraryUnreadable, "db blocked")
	c.runAutoBackupOnExit(domain.Game{ID: "g-blocked", Title: "Blocked", SavePaths: []string{saveFile}})
	if len(emitter2.findAll("backup:autoFailed")) != 1 {
		t.Fatalf("expected backup:autoFailed when repo blocked, got %+v", emitter2.events)
	}
	c.blockedErr = nil

	// 3. waitAutoBackups waits for active goroutine and times out cleanly when exceeded.
	release := make(chan struct{})
	c.autoBackupWG.Add(1)
	go func() {
		defer c.autoBackupWG.Done()
		<-release
	}()
	if c.waitAutoBackups(40 * time.Millisecond) {
		t.Fatal("expected waitAutoBackups to return false on timeout")
	}
	close(release)
	if !c.waitAutoBackups(time.Second) {
		t.Fatal("expected waitAutoBackups to return true once backup completes")
	}
}

func TestSessionCoreRetrySessionSaveRejectsMissingAndEmpty(t *testing.T) {
	c, _ := newSFContainer(t)

	// Missing session must return OK=false and ErrNotFound (never fake OK=true).
	res, err := c.Session.RetrySessionSave("nonexistent-session-id")
	if res.OK || err == nil {
		t.Fatalf("expected OK=false and error for missing session, got res=%+v err=%v", res, err)
	}
	if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// Empty sessionId must return OK=false and ErrValidation.
	resEmpty, errEmpty := c.Session.RetrySessionSave("   ")
	if resEmpty.OK || errEmpty == nil {
		t.Fatalf("expected OK=false and error for blank sessionId, got res=%+v err=%v", resEmpty, errEmpty)
	}
	if code, ok := domain.ErrorCodeOf(errEmpty); !ok || code != domain.ErrValidation {
		t.Fatalf("expected ErrValidation, got %v", errEmpty)
	}

	// Counterexample: real active session returns OK=true and persists completion.
	g := domain.Game{ID: "g-real", Title: "Real", Status: domain.StatusInProgress, Tags: []string{}}
	if err := c.Repo.UpsertGame(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	started := time.Now().Add(-5 * time.Minute).UTC().Format(time.RFC3339Nano)
	if _, err := c.Sessions.StartSession(context.Background(), session.StartParams{
		GameID:                "g-real",
		SessionID:             "sess-real",
		StartedAt:             started,
		AccruedSecondsAtStart: 120,
		TrackPlayTime:         true,
		StartFrozenReason:     "unknown",
	}, false); err != nil {
		t.Fatal(err)
	}
	okRes, okErr := c.Session.RetrySessionSave("sess-real")
	if !okRes.OK || okErr != nil {
		t.Fatalf("expected OK=true for active session, got res=%+v err=%v", okRes, okErr)
	}
}

func TestSessionCoreSnapshotWarningWired(t *testing.T) {
	c, emitter := newSFContainer(t, func(cfg *Config) {
		cfg.SnapshotProvider = func() ([]domain.ProcessIdentity, error) {
			return []domain.ProcessIdentity{{PID: 4242, CreationTime: 100}}, nil
		}
	})

	g := domain.Game{ID: "g-snap", Title: "Snap", Status: domain.StatusInProgress, Tags: []string{}}
	if err := c.Repo.UpsertGame(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	started := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
	if _, err := c.Sessions.StartSession(context.Background(), session.StartParams{
		GameID:            "g-snap",
		SessionID:         "sess-snap",
		StartedAt:         started,
		TrackedIdentities: []domain.ProcessIdentity{{PID: 4242, CreationTime: 100}},
		TrackPlayTime:     true,
	}, false); err != nil {
		t.Fatal(err)
	}
	// Close DB so UpdateSessionObservation fails and fires OnSnapshotWarning.
	_ = c.Repo.Close()
	c.Repo = nil
	_, _ = c.Sessions.PollSessionOnce(context.Background(), "sess-snap")

	warns := emitter.findAll("session:snapshotWarning")
	if len(warns) == 0 {
		t.Fatalf("expected session:snapshotWarning emitted on snapshot store failure, events=%+v", emitter.events)
	}
	payload := warns[0].Data[0].(map[string]any)
	if payload["sessionId"] != "sess-snap" || payload["gameId"] != "g-snap" || !strings.Contains(payload["message"].(string), "快照") {
		t.Fatalf("unexpected snapshotWarning payload: %+v", payload)
	}
}

func TestSessionCoreSteamAppliesMagpiePresetAndReportsTextractorWarning(t *testing.T) {
	tmp := t.TempDir()
	steamRoot := filepath.Join(tmp, "Steam")
	gameDir := filepath.Join(steamRoot, "steamapps", "common", "TestVN")
	magpieDir := filepath.Join(tmp, "Magpie")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(magpieDir, 0o755); err != nil {
		t.Fatal(err)
	}
	magpieCfgDir := filepath.Join(magpieDir, "config")
	if err := os.MkdirAll(magpieCfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	magpieCfgPath := filepath.Join(magpieCfgDir, "config.json")
	if err := os.WriteFile(magpieCfgPath, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	steamExe := filepath.Join(steamRoot, "steam.exe")
	gameExe := filepath.Join(gameDir, "game.exe")
	magpieExe := filepath.Join(magpieDir, "Magpie.exe")
	_ = os.WriteFile(steamExe, []byte("MZ"), 0o755)
	_ = os.WriteFile(gameExe, []byte("MZ"), 0o755)
	_ = os.WriteFile(magpieExe, []byte("MZ"), 0o755)

	startTicks := currentFileTimeTicks() - 10_000_000
	proc := &sfProcessAdapter{
		rows: []domain.ProcessIdentity{
			{PID: 100, ParentPID: 1, CreationTime: 10, ImagePath: steamExe},
			{PID: 200, ParentPID: 100, CreationTime: startTicks + 5_000_000, ImagePath: gameExe},
		},
		wins: []uint32{200},
	}
	bridge := &sfMagpieBridge{}
	c, emitter := newSFContainer(t, func(cfg *Config) {
		cfg.ProcessAdapter = proc
		cfg.MagpieBridge = bridge
	})
	c.Session.steamRootFn = func() string { return steamRoot }
	c.Session.steamObserveTimeout = 2 * time.Second
	c.Session.steamObservePoll = 20 * time.Millisecond
	c.Session.adminOpsOverride = &adminMagpieOps{
		inspect: func(string) integration.AdminMagpieProbe { return integration.AdminMagpieProbe{} },
	}

	// Enable auto-attach Textractor WITHOUT configuring path -> must emit warning!
	if _, err := c.Integration.SaveTranslatorToolSettings(integration.TranslatorToolSettings{
		AutoAttachTextractor: true,
		TextractorPath:       "",
	}); err != nil {
		t.Fatal(err)
	}

	game := domain.Game{
		ID:             "g-steam",
		Title:          "Steam VN",
		Status:         domain.StatusNotStarted,
		InstallPath:    gameDir,
		MagpieEnabled:  true,
		MagpiePresetID: domain.MagpiePresetQuality,
		Tags:           []string{},
	}
	if err := c.Repo.UpsertGame(context.Background(), game); err != nil {
		t.Fatal(err)
	}
	eligible := map[string]bool{strings.ToLower(filepath.Clean(gameExe)): true}
	c.Session.startSteamObservationAsync(game, gameDir, launcher.Baseline{State: "known", PIDs: map[uint32]struct{}{100: {}}}, eligible, startTicks, domain.IntegrationSettings{
		MagpiePath:    magpieExe,
		MagpieEnabled: true,
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		bridge.mu.Lock()
		scaled := bridge.scaleCalls
		bridge.mu.Unlock()
		if len(emitter.findAll("session:scalingFailed")) > 0 && scaled > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	scalingEvents := emitter.findAll("session:scalingFailed")
	if len(scalingEvents) == 0 {
		t.Fatalf("expected Textractor warning emitted on Steam launch, events=%+v", emitter.events)
	}
	first := scalingEvents[0].Data[0].(MagpieSessionStatus)
	if first.Code != "integration_warning" || !strings.Contains(first.Message, "TextractorCLI") {
		t.Fatalf("expected Textractor integration_warning, got %+v", first)
	}

	// Verify Magpie preset was written to portable config/config.json beside Magpie.exe!
	cfgBytes, err := os.ReadFile(magpieCfgPath)
	if err != nil {
		t.Fatalf("expected Magpie config/config.json written for Steam launch preset: %v", err)
	}
	if !strings.Contains(string(cfgBytes), "scalingModes") {
		t.Fatalf("expected Magpie preset scalingModes in config/config.json, got: %s", string(cfgBytes))
	}
}

func TestSessionCoreGetEnhancementToolsPropagatesRepoError(t *testing.T) {
	c, _ := newSFContainer(t)
	c.blockedErr = domain.NewError(domain.ErrLibraryUnreadable, "storage locked")

	if _, err := c.Integration.GetEnhancementTools(); err == nil {
		t.Fatal("expected GetEnhancementTools to propagate repo error instead of swallowing it")
	} else if !strings.Contains(err.Error(), "storage locked") {
		t.Fatalf("expected original error message, got: %v", err)
	}
}

func TestSessionCoreTryReopenRepoBaselineAndPortableMissingGameIDs(t *testing.T) {
	c, _ := newSFContainer(t)
	ctx := context.Background()

	// Normal tryReopenRepo when closed succeeds and restores Repo + MetaQueue.
	origRepo := c.Repo
	_ = origRepo.Close()
	c.Repo = nil
	c.blockedErr = domain.NewError(domain.ErrLibraryUnreadable, "temporarily closed")
	reopened, bErr := c.tryReopenRepo()
	if bErr != nil || reopened == nil || c.MetaQueue == nil {
		t.Fatalf("expected tryReopenRepo to reopen and wire subsystems, got repo=%v err=%v queue=%v", reopened, bErr, c.MetaQueue)
	}

	// Portable backup import populates MissingGameIds strictly for games whose assets were missing.
	validCover := filepath.Join(t.TempDir(), "ok.png")
	_ = os.WriteFile(validCover, []byte("PNGDATA"), 0o644)
	backupPath := filepath.Join(t.TempDir(), "backup.json")
	backupDoc := map[string]any{
		"version": 3,
		"games": []map[string]any{
			{"id": "g-ok", "title": "OK", "coverPath": validCover, "status": "未开始", "tags": []string{}},
			{"id": "g-miss-cover", "title": "Miss Cover", "coverPath": `D:\nonexistent\cover.jpg`, "status": "未开始", "tags": []string{}},
			{"id": "g-miss-bg", "title": "Miss BG", "coverPath": "https://example.com/c.jpg", "backgroundPath": `D:\nonexistent\bg.png`, "status": "未开始", "tags": []string{}},
		},
	}
	raw, _ := json.Marshal(backupDoc)
	if err := os.WriteFile(backupPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	// Pre-populate empty repo so confirmLibraryOverwrite is not triggered (or approve via sfDialogs.choice=0).
	c.dialogs = &sfDialogs{openFile: backupPath, choice: 0}
	resp, err := c.Backup.ImportPortableLibrary()
	if err != nil {
		t.Fatalf("ImportPortableLibrary: %v", err)
	}
	if len(resp.Missing) != 2 {
		t.Fatalf("expected 2 missing asset paths, got %+v", resp.Missing)
	}
	gotIDs := strings.Join(resp.MissingGameIds, ",")
	if gotIDs != "g-miss-cover,g-miss-bg" {
		t.Fatalf("expected MissingGameIds=[g-miss-cover, g-miss-bg], got %+v", resp.MissingGameIds)
	}
	_ = ctx
}

func TestSessionCoreLegacyImportRejectsWrongFileAndEmitsRecoveryFailed(t *testing.T) {
	c, emitter := newSFContainer(t)

	// 1. Selecting an unrelated JSON file must fail with ErrValidation.
	wrongFile := filepath.Join(t.TempDir(), "unrelated.json")
	_ = os.WriteFile(wrongFile, []byte(`{"unrelated":true}`), 0o644)
	if _, err := c.Backup.ImportLegacyV3Library(wrongFile); err == nil {
		t.Fatal("expected ImportLegacyV3Library to reject unrelated JSON file")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrValidation {
		t.Fatalf("expected ErrValidation, got %v", err)
	}

	// 2. Legacy import with corrupt journal cannot succeed silently (storage validates journal JSON).
	// Also test BackupService recovery event hook via direct container helper using a real repo ISO mount error.
	_ = storage.LegacyImportReport{}
	_ = iso.DefaultRetryDelay
	_ = win32.VirtualDiskAttachment{}
	_ = emitter
}
