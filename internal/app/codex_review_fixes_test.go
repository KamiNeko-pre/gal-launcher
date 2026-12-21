package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

type spyEventEmitter struct {
	mu     sync.Mutex
	events map[string][]any
	ch     chan string
}

func newSpyEventEmitter() *spyEventEmitter {
	return &spyEventEmitter{
		events: make(map[string][]any),
		ch:     make(chan string, 32),
	}
}

func (e *spyEventEmitter) Emit(name string, data ...any) {
	e.mu.Lock()
	var payload any
	if len(data) > 0 {
		payload = data[0]
	}
	e.events[name] = append(e.events[name], payload)
	e.mu.Unlock()
	select {
	case e.ch <- name:
	default:
	}
}

func TestUnreadableDPAPIDoesNotBlockLaunchOrGeneralPreferences(t *testing.T) {
	tmp := t.TempDir()
	gameExe := filepath.Join(tmp, "game.exe")
	if err := os.WriteFile(gameExe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := NewContainer(Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		SkipStartupAsync: true,
		Emitter:          newSpyEventEmitter(),
		ProcessAdapter: &staticProcessAdapter{
			snapshot: []domain.ProcessIdentity{{PID: 8123, CreationTime: 999999999999999999, ImagePath: gameExe}},
			owners:   []uint32{8123},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	if err := c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:               "g-dpapi",
		Title:            "DPAPI Resilient Game",
		ExecutablePath:   gameExe,
		WorkingDirectory: tmp,
		Status:           domain.StatusNotStarted,
		Tags:             []string{},
		CreatedAt:        "2026-01-01T00:00:00Z",
		UpdatedAt:        "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	// Plant a machine_preferences row with a DPAPI envelope that cannot be decrypted on this Windows account.
	if _, err := c.Repo.DB().Exec(
		`INSERT OR REPLACE INTO app_settings (key, value_json) VALUES ('machine_preferences', ?)`,
		`{"themeId":"aurora","displayLanguage":"zh","providerCredentialsDPAPIV1":"bm90LWEtdmFsaWQtZHBhcGktYmxvYg==","metadataProviders":{"disabled":[]}}`,
	); err != nil {
		t.Fatal(err)
	}

	c.Session.launchTargetFn = func(win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
		return win32.LaunchProcessInfo{ProcessID: 8123}, nil
	}

	// Launching a game must NOT fail when optional provider secrets are unreadable.
	res, err := c.Session.LaunchGame("g-dpapi", nil)
	if err != nil || !res.Launched {
		t.Fatalf("LaunchGame must succeed despite unreadable provider DPAPI envelope, got res=%+v err=%v", res, err)
	}
	_ = c.Sessions.FinishSession(context.Background(), res.SessionID)

	// Reading & updating general preferences (theme) must succeed.
	got, err := c.Window.GetMachinePreferences()
	if err != nil || got.ThemeID != "aurora" {
		t.Fatalf("Window.GetMachinePreferences failed: %+v err=%v", got, err)
	}
	nextTheme := "monolux"
	saved, err := c.Window.SetMachinePreferences(MachinePreferencesPatch{ThemeID: &nextTheme})
	if err != nil || saved.ThemeID != "monolux" {
		t.Fatalf("Window.SetMachinePreferences(ThemeID) failed: %+v err=%v", saved, err)
	}

	// Provider settings read & patch must still fail closed with kind="provider-unlock" for recovery UI.
	if _, err := c.Window.GetProviderSettings(); err == nil {
		t.Fatal("Window.GetProviderSettings must fail with provider-unlock")
	} else {
		var de *domain.DomainError
		if !errors.As(err, &de) || de.Kind != "provider-unlock" {
			t.Fatalf("expected provider-unlock error, got %v", err)
		}
	}
	disabled := []string{"steam"}
	if _, err := c.Window.PatchProviderSettings(ProviderSettingsPatch{Disabled: &disabled}); err == nil {
		t.Fatal("Window.PatchProviderSettings must refuse to overwrite unreadable credentials")
	}
}

func TestSteamEligibleTargetsHonorsExplicitBindingAndFiltersAutoHeuristics(t *testing.T) {
	root := filepath.Join(t.TempDir(), "MyVN")
	patchExe := filepath.Join(root, "sub", "game_patch.exe")
	configExe := filepath.Join(root, "config.exe")
	mainExe := filepath.Join(root, "VisualNovel.exe")
	outsideExe := filepath.Join(filepath.Dir(root), "other.exe")

	// Reported case: explicit user-bound LaunchTargetPath matching NeedsReview heuristic must be honored.
	explicit := steamEligibleTargets(root, []string{configExe, mainExe}, patchExe)
	if !explicit[strings.ToLower(filepath.Clean(patchExe))] || len(explicit) != 1 {
		t.Fatalf("expected explicit user target %q to be honored despite NeedsReview name, got %+v", patchExe, explicit)
	}

	// Sibling case: auto-discovered candidates still exclude config.exe and retain VisualNovel.exe.
	auto := steamEligibleTargets(root, []string{configExe, mainExe}, "")
	if !auto[strings.ToLower(filepath.Clean(mainExe))] || auto[strings.ToLower(filepath.Clean(configExe))] || len(auto) != 1 {
		t.Fatalf("expected only VisualNovel.exe in auto targets, got %+v", auto)
	}

	// Security counterexample: explicit path outside the verified Steam install directory is rejected.
	escaped := steamEligibleTargets(root, []string{mainExe}, outsideExe)
	if len(escaped) != 0 {
		t.Fatalf("expected out-of-root LaunchTargetPath to be rejected, got %+v", escaped)
	}
}

func TestSteamLaunchDoesNotBlockSynchronouslyAndEmitsUnobservedOnTimeout(t *testing.T) {
	emitter := newSpyEventEmitter()
	c, err := NewContainer(Config{
		UserDataDir:      t.TempDir(),
		SkipStartupAsync: true,
		Emitter:          emitter,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	// Create a real local Steam layout with appmanifest_777001.acf and an executable.
	steamRoot := t.TempDir()
	gameDir := filepath.Join(steamRoot, "steamapps", "common", "AsyncVN")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(steamRoot, "steamapps", "appmanifest_777001.acf"), []byte(
		`"AppState" { "appid" "777001" "name" "AsyncVN" "installdir" "AsyncVN" }`,
	), 0o644); err != nil {
		t.Fatal(err)
	}
	gameExe := filepath.Join(gameDir, "AsyncVN.exe")
	if err := os.WriteFile(gameExe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:             "g-steam-async",
		Title:          "AsyncVN",
		ExecutablePath: "steam://rungameid/777001",
		InstallPath:    gameDir,
		Status:         domain.StatusNotStarted,
		Tags:           []string{},
		CreatedAt:      "2026-01-01T00:00:00Z",
		UpdatedAt:      "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	c.Session.openURLFn = func(string) error { return nil }
	c.Session.steamRootFn = func() string { return steamRoot }
	c.Session.steamObserveTimeout = 400 * time.Millisecond
	c.Session.steamObservePoll = 50 * time.Millisecond

	start := time.Now()
	res, err := c.Session.LaunchGame("g-steam-async", nil)
	elapsed := time.Since(start)
	if err != nil || !res.Launched || res.IntegrationWarning != "" {
		t.Fatalf("expected immediate clean Steam launch, got res=%+v err=%v", res, err)
	}
	if elapsed >= 250*time.Millisecond {
		t.Fatalf("LaunchGame blocked synchronously for %v (must observe Steam asynchronously)", elapsed)
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-emitter.ch:
			if ev == "session:steamUnobserved" {
				return
			}
		case <-deadline:
			t.Fatal("expected session:steamUnobserved event after async observer timed out")
		}
	}
}

func TestSteamLaunchAsyncObservesExplicitNeedsReviewTarget(t *testing.T) {
	steamRoot := t.TempDir()
	gameDir := filepath.Join(steamRoot, "steamapps", "common", "PatchVN")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(steamRoot, "steamapps", "appmanifest_777002.acf"), []byte(
		`"AppState" { "appid" "777002" "name" "PatchVN" "installdir" "PatchVN" }`,
	), 0o644); err != nil {
		t.Fatal(err)
	}
	patchExe := filepath.Join(gameDir, "game_patch.exe")
	if err := os.WriteFile(patchExe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}

	steamExe := filepath.Join(steamRoot, "steam.exe")
	var mu sync.Mutex
	launched := false
	proc := &dynamicSteamProc{
		mu:       &mu,
		launched: &launched,
		steamExe: steamExe,
		gameExe:  patchExe,
	}
	emitter := newSpyEventEmitter()
	c, err := NewContainer(Config{
		UserDataDir:      t.TempDir(),
		SkipStartupAsync: true,
		Emitter:          emitter,
		ProcessAdapter:   proc,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	if err := c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:               "g-steam-explicit",
		Title:            "PatchVN",
		ExecutablePath:   "steam://rungameid/777002",
		InstallPath:      gameDir,
		LaunchTargetPath: patchExe,
		Status:           domain.StatusNotStarted,
		Tags:             []string{},
		CreatedAt:        "2026-01-01T00:00:00Z",
		UpdatedAt:        "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	c.Session.openURLFn = func(string) error {
		mu.Lock()
		launched = true
		mu.Unlock()
		return nil
	}
	c.Session.steamRootFn = func() string { return steamRoot }
	c.Session.steamObserveTimeout = 2 * time.Second
	c.Session.steamObservePoll = 25 * time.Millisecond

	res, err := c.Session.LaunchGame("g-steam-explicit", nil)
	if err != nil || !res.Launched || res.IntegrationWarning != "" {
		t.Fatalf("expected immediate Steam launch, got res=%+v err=%v", res, err)
	}

	deadline := time.After(2 * time.Second)
	for {
		if obs, ok := c.Sessions.Observation("g-steam-explicit"); ok && obs.SessionID != "" {
			_ = c.Sessions.FinishSession(context.Background(), obs.SessionID)
			return
		}
		select {
		case <-deadline:
			t.Fatal("expected async Steam observer to start a tracked session for explicit NeedsReview LaunchTargetPath")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

type dynamicSteamProc struct {
	mu       *sync.Mutex
	launched *bool
	steamExe string
	gameExe  string
}

func (p *dynamicSteamProc) Snapshot() ([]domain.ProcessIdentity, error) {
	p.mu.Lock()
	started := *p.launched
	p.mu.Unlock()
	rows := []domain.ProcessIdentity{
		{PID: 4000, ParentPID: 1, CreationTime: 100, ImagePath: p.steamExe},
	}
	if started {
		rows = append(rows, domain.ProcessIdentity{
			PID: 4001, ParentPID: 4000, CreationTime: 999999999999999999, ImagePath: p.gameExe,
		})
	}
	return rows, nil
}

func (p *dynamicSteamProc) WindowOwnerPIDs(pids []uint32) ([]uint32, error) {
	p.mu.Lock()
	started := *p.launched
	p.mu.Unlock()
	if !started {
		return nil, nil
	}
	for _, id := range pids {
		if id == 4001 {
			return []uint32{4001}, nil
		}
	}
	return nil, nil
}

func TestApplyRootRebindUnnestingCleansPreviousOwners(t *testing.T) {
	c := newWave2TestContainer(t)
	root := t.TempDir()
	gamesRoot := filepath.Join(root, "Games")
	oldRoot := filepath.Join(gamesRoot, "Sub")
	nestedDir := filepath.Join(oldRoot, "Sub")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	topExe := filepath.Join(gamesRoot, "game.exe")
	midExe := filepath.Join(oldRoot, "game.exe")
	lowExe := filepath.Join(nestedDir, "game.exe")
	for _, p := range []string{topExe, midExe, lowExe} {
		if err := os.WriteFile(p, []byte("MZ"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	gB := domain.Game{
		ID: "g-b", Title: "B", ExecutablePath: midExe, InstallPath: oldRoot,
		Status: domain.StatusNotStarted, Tags: []string{}, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}
	gA := domain.Game{
		ID: "g-a", Title: "A", ExecutablePath: lowExe, InstallPath: nestedDir,
		Status: domain.StatusNotStarted, Tags: []string{}, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}
	for _, g := range []domain.Game{gB, gA} {
		if err := c.Repo.UpsertGame(context.Background(), g); err != nil {
			t.Fatal(err)
		}
	}

	// Un-nest oldRoot (Games\Sub) -> newRoot (Games): B moves out of midExe, then A moves into midExe.
	res, err := c.Import.ApplyRootRebind(oldRoot, gamesRoot, []RebindSelection{
		{ID: gB.ID, OldPath: gB.ExecutablePath, UpdatedAt: gB.UpdatedAt, NewPath: topExe},
		{ID: gA.ID, OldPath: gA.ExecutablePath, UpdatedAt: gA.UpdatedAt, NewPath: midExe},
	})
	if err != nil {
		t.Fatalf("ApplyRootRebind failed: %v", err)
	}
	if len(res.Failures) != 0 || len(res.Games) != 2 {
		t.Fatalf("expected both chained un-nesting rebinds to succeed, got games=%d failures=%+v", len(res.Games), res.Failures)
	}
}
