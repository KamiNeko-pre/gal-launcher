package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/integration"
	"gal-launcher-v2/internal/netclient"
	"gal-launcher-v2/internal/session"
	"gal-launcher-v2/internal/win32"
)

type spyMagpieBridge struct {
	mu           sync.Mutex
	isRunningHit int
	startHit     int
	waitHit      int
	scaleHit     int
	scaleDone    chan uint32
}

func (s *spyMagpieBridge) IsMagpieRunning(string) (bool, error) {
	s.mu.Lock()
	s.isRunningHit++
	s.mu.Unlock()
	return false, nil
}
func (s *spyMagpieBridge) StartMagpie(string) error {
	s.mu.Lock()
	s.startHit++
	s.mu.Unlock()
	return nil
}
func (s *spyMagpieBridge) WaitForGameWindow(context.Context, uint32) (integration.WindowProbeState, error) {
	s.mu.Lock()
	s.waitHit++
	s.mu.Unlock()
	return integration.WindowProbeState{HasWindow: true, Windowed: true, PID: 7001}, nil
}
func (s *spyMagpieBridge) InvokeScaling(_ context.Context, _ string, targetPID uint32) (integration.ScalingResult, error) {
	s.mu.Lock()
	s.scaleHit++
	s.mu.Unlock()
	if s.scaleDone != nil {
		select {
		case s.scaleDone <- targetPID:
		default:
		}
	}
	return integration.ScalingResult{Scaled: true, ProcessID: targetPID}, nil
}

type captureEmitter struct {
	mu     sync.Mutex
	events map[string][]any
}

func newCaptureEmitter() *captureEmitter {
	return &captureEmitter{events: make(map[string][]any)}
}

func (e *captureEmitter) Emit(name string, data ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(data) > 0 {
		e.events[name] = append(e.events[name], data[0])
	} else {
		e.events[name] = append(e.events[name], nil)
	}
}

type choiceDialogs struct {
	choice int
	calls  int
}

func (d *choiceDialogs) OpenFile(string, string, []DialogFilter) (string, error) { return "", nil }
func (d *choiceDialogs) SaveFile(string, string, string, []DialogFilter) (string, error) {
	return "", nil
}
func (d *choiceDialogs) OpenDirectory(string, string) (string, error) { return "", nil }
func (d *choiceDialogs) ConfirmChoice(string, string, []string, int, int) (int, error) {
	d.calls++
	return d.choice, nil
}

type staticFS struct {
	dirs  map[string]bool
	files map[string]bool
}

func (f *staticFS) Stat(p string) (fs.FileInfo, error) {
	clean := filepath.Clean(p)
	if f.dirs[clean] {
		return staticFileInfo{name: filepath.Base(clean), dir: true}, nil
	}
	if f.files[clean] {
		return staticFileInfo{name: filepath.Base(clean), dir: false}, nil
	}
	return nil, os.ErrNotExist
}
func (f *staticFS) ReadDir(string) ([]fs.DirEntry, error) { return nil, nil }
func (f *staticFS) Open(string) (*os.File, error)         { return nil, os.ErrNotExist }

type staticFileInfo struct {
	name string
	dir  bool
}

func (i staticFileInfo) Name() string       { return i.name }
func (i staticFileInfo) Size() int64        { return 128 }
func (i staticFileInfo) Mode() fs.FileMode  { return 0o644 }
func (i staticFileInfo) ModTime() time.Time { return time.Now() }
func (i staticFileInfo) IsDir() bool        { return i.dir }
func (i staticFileInfo) Sys() any           { return nil }

type staticProcessAdapter struct {
	snapshot []domain.ProcessIdentity
	owners   []uint32
}

func (p *staticProcessAdapter) Snapshot() ([]domain.ProcessIdentity, error) {
	return p.snapshot, nil
}
func (p *staticProcessAdapter) WindowOwnerPIDs([]uint32) ([]uint32, error) {
	return p.owners, nil
}

func TestRestartMagpieAsAdminGuardrails(t *testing.T) {
	svc := &SessionService{}
	ops := svc.adminOps()

	// 1. Unknown Magpie PID (0) skips Magpie cleanly with clear Chinese warning.
	use, uac, warn := svc.restartMagpieAsAdmin(context.Background(), filepath.Join(t.TempDir(), "Magpie.exe"), integration.AdminMagpieProbe{
		State:     integration.AdminMagpieIncompatible,
		MagpiePID: 0,
	}, ops)
	if use || uac || !strings.Contains(warn, "无法确认") {
		t.Fatalf("expected skip warning for PID 0, got use=%v uac=%v warn=%q", use, uac, warn)
	}

	// 2. Non-existent PID fails CloseProcessMainWindows cleanly without force-killing or panicking.
	use, uac, warn = svc.restartMagpieAsAdmin(context.Background(), filepath.Join(t.TempDir(), "Magpie.exe"), integration.AdminMagpieProbe{
		State:     integration.AdminMagpieIncompatible,
		MagpiePID: 999999,
	}, ops)
	if use || uac || !strings.Contains(warn, "未能正常关闭旧版 Magpie") {
		t.Fatalf("expected graceful close failure warning, got use=%v uac=%v warn=%q", use, uac, warn)
	}
}

func TestLaunchGameChoiceRestartAndAdminMagpieNonePaths(t *testing.T) {
	tmp := t.TempDir()
	gameDir := filepath.Join(tmp, "game")
	gameExe := filepath.Join(gameDir, "game.exe")
	magpieExe := filepath.Join(tmp, "magpie", "Magpie.exe")
	fsStub := &staticFS{
		dirs:  map[string]bool{filepath.Clean(gameDir): true},
		files: map[string]bool{filepath.Clean(gameExe): true, filepath.Clean(magpieExe): true},
	}

	setupGame := func(t *testing.T, dlg *choiceDialogs, bridge *spyMagpieBridge, proc *staticProcessAdapter) *Container {
		t.Helper()
		c, err := NewContainer(Config{
			UserDataDir:      filepath.Join(tmp, "ud-"+t.Name()),
			Emitter:          newCaptureEmitter(),
			Dialogs:          dlg,
			FSAdapter:        fsStub,
			ProcessAdapter:   proc,
			MagpieBridge:     bridge,
			SkipStartupAsync: true,
		})
		if err != nil {
			t.Fatalf("NewContainer: %v", err)
		}
		t.Cleanup(func() { c.Shutdown(context.Background()) })

		if err := c.Repo.UpsertGame(context.Background(), domain.Game{
			ID:                 "g-admin",
			Title:              "Admin Game",
			ExecutablePath:     gameExe,
			WorkingDirectory:   gameDir,
			RunAsAdministrator: true,
			MagpieEnabled:      true,
			Status:             domain.StatusNotStarted,
			Tags:               []string{},
		}); err != nil {
			t.Fatal(err)
		}
		_, err = c.Repo.SaveMachinePreferences(context.Background(), domain.MachinePreferences{
			Integration: domain.IntegrationSettings{
				MagpieEnabled: true,
				MagpiePath:    magpieExe,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	// 1. ChoiceRestart full happy path: close old -> launch RunAsAdmin -> waitReady -> skip EnsureMagpieRunning -> launch game & scale.
	t.Run("ChoiceRestartSuccess", func(t *testing.T) {
		dlg := &choiceDialogs{choice: 0} // ChoiceRestart
		bridge := &spyMagpieBridge{scaleDone: make(chan uint32, 1)}
		proc := &staticProcessAdapter{
			snapshot: []domain.ProcessIdentity{{PID: 7001, CreationTime: 999999999999999999, ImagePath: gameExe}},
			owners:   []uint32{7001},
		}
		c := setupGame(t, dlg, bridge, proc)

		var closedPID uint32
		var adminLaunchSpec win32.LaunchSpec
		var waitedPID uint32
		var gameLaunchCount int
		c.Session.adminOpsOverride = &adminMagpieOps{
			inspect: func(string) integration.AdminMagpieProbe {
				return integration.AdminMagpieProbe{State: integration.AdminMagpieIncompatible, MagpiePID: 4242}
			},
			closeWindow: func(pid uint32, _ time.Duration) error {
				closedPID = pid
				return nil
			},
			launchAdmin: func(spec win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
				adminLaunchSpec = spec
				return win32.LaunchProcessInfo{ProcessID: 8888}, nil
			},
			waitReady: func(_ context.Context, _ string, pid uint32) error {
				waitedPID = pid
				return nil
			},
		}
		c.Session.launchTargetFn = func(spec win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
			gameLaunchCount++
			return win32.LaunchProcessInfo{ProcessID: 7001}, nil
		}

		res, err := c.Session.LaunchGame("g-admin", nil)
		if err != nil || !res.Launched || res.IntegrationWarning != "" {
			t.Fatalf("expected clean LaunchGame after ChoiceRestart, got res=%+v err=%v", res, err)
		}
		if dlg.calls != 1 || closedPID != 4242 || !adminLaunchSpec.RunAsAdmin || adminLaunchSpec.Arguments != "-t" || waitedPID != 8888 || gameLaunchCount != 1 {
			t.Fatalf("unexpected ChoiceRestart trace: dlg=%d closed=%d spec=%+v waited=%d launches=%d",
				dlg.calls, closedPID, adminLaunchSpec, waitedPID, gameLaunchCount)
		}
		select {
		case scaledPID := <-bridge.scaleDone:
			if scaledPID != 7001 {
				t.Fatalf("expected InvokeScaling for PID 7001, got %d", scaledPID)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for PrepareMagpieScaling")
		}
		bridge.mu.Lock()
		isRun, start := bridge.isRunningHit, bridge.startHit
		bridge.mu.Unlock()
		if isRun != 0 || start != 0 {
			t.Fatalf("expected EnsureMagpieRunning skipped after elevated restart, got isRunning=%d start=%d", isRun, start)
		}
	})

	// 2. ChoiceRestart UAC cancelled returns LaunchReasonUACCancelled and does not launch game.
	t.Run("ChoiceRestartUACCancelled", func(t *testing.T) {
		dlg := &choiceDialogs{choice: 0}
		bridge := &spyMagpieBridge{}
		c := setupGame(t, dlg, bridge, &staticProcessAdapter{})
		gameLaunchCount := 0
		c.Session.adminOpsOverride = &adminMagpieOps{
			inspect: func(string) integration.AdminMagpieProbe {
				return integration.AdminMagpieProbe{State: integration.AdminMagpieIncompatible, MagpiePID: 4242}
			},
			closeWindow: func(uint32, time.Duration) error { return nil },
			launchAdmin: func(win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
				return win32.LaunchProcessInfo{}, &win32.LaunchError{NativeCode: 1223, Message: "cancelled"}
			},
			waitReady: func(context.Context, string, uint32) error {
				t.Fatal("waitReady must not run when UAC cancelled")
				return nil
			},
		}
		c.Session.launchTargetFn = func(win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
			gameLaunchCount++
			return win32.LaunchProcessInfo{}, nil
		}

		res, err := c.Session.LaunchGame("g-admin", nil)
		if err != nil || res.Launched || res.Reason != domain.LaunchReasonUACCancelled || gameLaunchCount != 0 {
			t.Fatalf("expected LaunchReasonUACCancelled without launching game, got res=%+v launches=%d err=%v", res, gameLaunchCount, err)
		}
	})

	// 3. AdminMagpieNone + RunAsAdmin starts Magpie elevated (not RunAsInvoker) and waits ready.
	t.Run("AdminMagpieNoneElevatedStart", func(t *testing.T) {
		dlg := &choiceDialogs{choice: 2}
		bridge := &spyMagpieBridge{scaleDone: make(chan uint32, 1)}
		proc := &staticProcessAdapter{
			snapshot: []domain.ProcessIdentity{{PID: 7001, CreationTime: 999999999999999999, ImagePath: gameExe}},
			owners:   []uint32{7001},
		}
		c := setupGame(t, dlg, bridge, proc)

		var adminSpec win32.LaunchSpec
		var waitedPID uint32
		c.Session.adminOpsOverride = &adminMagpieOps{
			inspect: func(string) integration.AdminMagpieProbe {
				return integration.AdminMagpieProbe{State: integration.AdminMagpieNone}
			},
			launchAdmin: func(spec win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
				adminSpec = spec
				return win32.LaunchProcessInfo{ProcessID: 9001}, nil
			},
			waitReady: func(_ context.Context, _ string, pid uint32) error {
				waitedPID = pid
				return nil
			},
		}
		c.Session.launchTargetFn = func(win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
			return win32.LaunchProcessInfo{ProcessID: 7001}, nil
		}

		res, err := c.Session.LaunchGame("g-admin", nil)
		if err != nil || !res.Launched || dlg.calls != 0 || !adminSpec.RunAsAdmin || waitedPID != 9001 {
			t.Fatalf("expected direct elevated Magpie start without dialog, got res=%+v dlg=%d spec=%+v waited=%d err=%v",
				res, dlg.calls, adminSpec, waitedPID, err)
		}
		bridge.mu.Lock()
		isRun, start := bridge.isRunningHit, bridge.startHit
		bridge.mu.Unlock()
		if isRun != 0 || start != 0 {
			t.Fatalf("expected non-elevated EnsureMagpieRunning skipped for AdminMagpieNone+RunAsAdmin, got isRunning=%d start=%d", isRun, start)
		}
	})

	// 4. AdminMagpieNone + RunAsAdmin UAC cancelled returns LaunchReasonUACCancelled.
	t.Run("AdminMagpieNoneUACCancelled", func(t *testing.T) {
		dlg := &choiceDialogs{}
		c := setupGame(t, dlg, &spyMagpieBridge{}, &staticProcessAdapter{})
		c.Session.adminOpsOverride = &adminMagpieOps{
			inspect: func(string) integration.AdminMagpieProbe {
				return integration.AdminMagpieProbe{State: integration.AdminMagpieNone}
			},
			launchAdmin: func(win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
				return win32.LaunchProcessInfo{}, &win32.LaunchError{NativeCode: 1223, Message: "cancelled"}
			},
		}
		c.Session.launchTargetFn = func(win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
			t.Fatal("game must not launch when Magpie UAC is cancelled")
			return win32.LaunchProcessInfo{}, nil
		}

		res, err := c.Session.LaunchGame("g-admin", nil)
		if err != nil || res.Launched || res.Reason != domain.LaunchReasonUACCancelled {
			t.Fatalf("expected LaunchReasonUACCancelled, got res=%+v err=%v", res, err)
		}
	})
}

func TestRunStartupBackgroundTasksInstallStatusBatchIncludesStatus(t *testing.T) {
	tmp := t.TempDir()
	availExe := filepath.Join(tmp, "Games", "avail.exe")
	missExe := filepath.Join(tmp, "Games", "missing.exe")
	archExe := filepath.Join(tmp, "Games", "archived.exe")
	volRoot := filepath.VolumeName(tmp) + string(filepath.Separator)
	fsStub := &staticFS{
		dirs: map[string]bool{
			filepath.Clean(volRoot):                true,
			filepath.Clean(filepath.Join(tmp, "Games")): true,
		},
		files: map[string]bool{filepath.Clean(availExe): true},
	}

	em := newCaptureEmitter()
	c, err := NewContainer(Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		Emitter:          em,
		Dialogs:          &choiceDialogs{},
		FSAdapter:        fsStub,
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	games := []domain.Game{
		{ID: "g-avail", Title: "Available", ExecutablePath: availExe, Status: domain.StatusNotStarted, Tags: []string{}},
		{ID: "g-miss", Title: "Missing", ExecutablePath: missExe, Status: domain.StatusNotStarted, Tags: []string{}},
		{ID: "g-wish", Title: "Wishlist", Status: domain.StatusWantToPlay, Tags: []string{}},
		{ID: "g-arch", Title: "Archived", ExecutablePath: archExe, Archived: true, Status: domain.StatusCompleted, Tags: []string{}},
	}
	for _, g := range games {
		if err := c.Repo.UpsertGame(context.Background(), g); err != nil {
			t.Fatal(err)
		}
	}

	c.runStartupBackgroundTasks()

	em.mu.Lock()
	batchEvents := em.events["library:installStatusBatch"]
	em.mu.Unlock()
	if len(batchEvents) != 1 {
		t.Fatalf("expected 1 library:installStatusBatch event, got %d", len(batchEvents))
	}
	updates, ok := batchEvents[0].([]map[string]any)
	if !ok || len(updates) != 4 {
		t.Fatalf("unexpected batch payload: %#v", batchEvents[0])
	}

	byID := make(map[string]map[string]any, len(updates))
	for _, u := range updates {
		id, _ := u["gameId"].(string)
		byID[id] = u
	}

	expect := map[string]struct {
		status string
		exists bool
	}{
		"g-avail": {"available", true},
		"g-miss":  {"missing-executable", false},
		"g-wish":  {"wishlist", false},
		"g-arch":  {"archived", false},
	}
	for id, want := range expect {
		got, ok := byID[id]
		if !ok {
			t.Fatalf("missing status update for %s", id)
		}
		if got["status"] != want.status || got["executableExists"] != want.exists {
			t.Fatalf("game %s: got status=%v executableExists=%v, want status=%q executableExists=%v",
				id, got["status"], got["executableExists"], want.status, want.exists)
		}
	}
}

func TestToolManagerDefaultProxyAwareHTTPDoer(t *testing.T) {
	// 1. Default NewContainer (cfg.HTTPDoer == nil) must inject *proxyAwareToolHTTPDoer, NOT http.DefaultClient.
	c, err := NewContainer(Config{
		UserDataDir:      filepath.Join(t.TempDir(), "ud"),
		Emitter:          newCaptureEmitter(),
		Dialogs:          &choiceDialogs{},
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	// Inspect via reflect since Tools.cfg is unexported inside integration package.
	toolsVal := reflect.ValueOf(c.Tools).Elem()
	cfgVal := toolsVal.FieldByName("cfg")
	httpClientVal := cfgVal.FieldByName("HTTPClient")
	if httpClientVal.IsNil() || httpClientVal.Elem().Type().String() != "*app.proxyAwareToolHTTPDoer" {
		t.Fatalf("expected ToolManager HTTPClient to be *app.proxyAwareToolHTTPDoer, got %v", httpClientVal)
	}

	// 2. Proxy route is preferred when WinHTTP/primary resolver returns a proxy, and falls back to direct if proxy fails.
	var targetHits, proxyHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		fl, _ := w.(http.Flusher)
		for i := 0; i < 3; i++ {
			_, _ = w.Write([]byte("chunk-"))
			if fl != nil {
				fl.Flush()
			}
			time.Sleep(15 * time.Millisecond)
		}
	}))
	defer target.Close()

	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		resp, reqErr := http.Get(r.URL.String())
		if reqErr != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer proxySrv.Close()

	proxyURL, _ := url.Parse(proxySrv.URL)
	doer := newToolHTTPDoer("Gal Launcher/test", netclient.ProxyResolverFunc(func(context.Context, *url.URL) (*url.URL, error) {
		return proxyURL, nil
	}), nil)

	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, target.URL+"/tool.zip", nil)
	resp, err := doer.Do(req)
	if err != nil {
		t.Fatalf("proxyAwareToolHTTPDoer.Do via proxy failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "chunk-chunk-chunk-" || proxyHits.Load() != 1 || targetHits.Load() != 1 {
		t.Fatalf("expected request routed via proxy, body=%q proxyHits=%d targetHits=%d", string(body), proxyHits.Load(), targetHits.Load())
	}

	// Dead proxy falls back cleanly to direct.
	ln, lErr := net.Listen("tcp", "127.0.0.1:0")
	if lErr != nil {
		t.Fatal(lErr)
	}
	deadURL, _ := url.Parse("http://" + ln.Addr().String())
	_ = ln.Close()

	fallbackDoer := newToolHTTPDoer("Gal Launcher/test", netclient.ProxyResolverFunc(func(context.Context, *url.URL) (*url.URL, error) {
		return deadURL, nil
	}), nil)
	req2, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, target.URL+"/tool.zip", nil)
	resp2, err := fallbackDoer.Do(req2)
	if err != nil {
		t.Fatalf("expected direct fallback on dead proxy, got %v", err)
	}
	_ = resp2.Body.Close()
	if targetHits.Load() != 2 {
		t.Fatalf("expected direct fallback hit, targetHits=%d", targetHits.Load())
	}
}

type presetHotReloadBridge struct {
	mu      sync.Mutex
	running bool
	trace   *[]string
}

func (b *presetHotReloadBridge) IsMagpieRunning(string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running, nil
}
func (b *presetHotReloadBridge) StartMagpie(string) error {
	b.mu.Lock()
	b.running = true
	*b.trace = append(*b.trace, "start_magpie")
	b.mu.Unlock()
	return nil
}
func (b *presetHotReloadBridge) WaitForGameWindow(context.Context, uint32) (integration.WindowProbeState, error) {
	return integration.WindowProbeState{HasWindow: true, Windowed: true, PID: 7001}, nil
}
func (b *presetHotReloadBridge) InvokeScaling(context.Context, string, uint32) (integration.ScalingResult, error) {
	return integration.ScalingResult{Scaled: true, ProcessID: 7001}, nil
}

func TestMagpiePresetHotReloadClosesOldInstanceBeforeWritingConfig(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("LOCALAPPDATA", tmp)
	gameDir := filepath.Join(tmp, "game")
	gameExe := filepath.Join(gameDir, "game.exe")
	magpieDir := filepath.Join(tmp, "magpie")
	magpieExe := filepath.Join(magpieDir, "Magpie.exe")
	cfgPath := filepath.Join(magpieDir, "config", "config.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(magpieExe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Seed Magpie config with preset "light" (scalingMode = 0).
	if _, err := integration.ApplyMagpiePreset(magpieExe, domain.MagpiePresetLight, nil, ""); err != nil {
		t.Fatal(err)
	}

	fsStub := &staticFS{
		dirs:  map[string]bool{filepath.Clean(gameDir): true},
		files: map[string]bool{filepath.Clean(gameExe): true, filepath.Clean(magpieExe): true},
	}
	proc := &staticProcessAdapter{
		snapshot: []domain.ProcessIdentity{{PID: 7001, CreationTime: 999999999999999999, ImagePath: gameExe}},
		owners:   []uint32{7001},
	}

	var trace []string
	bridge := &presetHotReloadBridge{running: true, trace: &trace}
	c, err := NewContainer(Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		Emitter:          newCaptureEmitter(),
		Dialogs:          &choiceDialogs{},
		FSAdapter:        fsStub,
		ProcessAdapter:   proc,
		MagpieBridge:     bridge,
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	if err := c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:               "g-hotreload",
		Title:            "HotReload Game",
		ExecutablePath:   gameExe,
		WorkingDirectory: gameDir,
		MagpieEnabled:    true,
		MagpiePresetID:   domain.MagpiePresetQuality, // changed from light -> quality
		Status:           domain.StatusNotStarted,
		Tags:             []string{},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Repo.SaveMachinePreferences(context.Background(), domain.MachinePreferences{
		Integration: domain.IntegrationSettings{MagpieEnabled: true, MagpiePath: magpieExe},
	}); err != nil {
		t.Fatal(err)
	}

	c.Session.adminOpsOverride = &adminMagpieOps{
		inspect: func(string) integration.AdminMagpieProbe {
			return integration.AdminMagpieProbe{State: integration.AdminMagpieIncompatible, MagpiePID: 4242}
		},
		closeWindow: func(pid uint32, _ time.Duration) error {
			trace = append(trace, "close_old_magpie")
			// Simulate running Magpie overwriting config.json with its old in-memory preset on exit!
			_, _ = integration.ApplyMagpiePreset(magpieExe, domain.MagpiePresetLight, nil, "")
			bridge.mu.Lock()
			bridge.running = false
			bridge.mu.Unlock()
			return nil
		},
	}
	c.Session.launchTargetFn = func(win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
		trace = append(trace, "launch_game")
		return win32.LaunchProcessInfo{ProcessID: 7001}, nil
	}

	res, err := c.Session.LaunchGame("g-hotreload", nil)
	if err != nil || !res.Launched || res.IntegrationWarning != "" {
		t.Fatalf("expected clean LaunchGame with preset hot-reload, got res=%+v err=%v", res, err)
	}
	// Order must be: close_old_magpie -> ApplyMagpiePreset -> start_magpie -> launch_game.
	if len(trace) != 3 || trace[0] != "close_old_magpie" || trace[1] != "start_magpie" || trace[2] != "launch_game" {
		t.Fatalf("expected close_old_magpie -> start_magpie -> launch_game order, got %v", trace)
	}
	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(rawCfg, &parsed); err != nil {
		t.Fatal(err)
	}
	profiles := parsed["profiles"].([]any)
	modeFloat := profiles[0].(map[string]any)["scalingMode"].(float64)
	if int(modeFloat) != 2 { // light=0, balanced=1, quality=2
		t.Fatalf("expected final config.json to retain quality scalingMode=2 despite exit flush, got %v", modeFloat)
	}

	// Idempotent sibling case: launching again with same preset (quality) must NOT close or restart Magpie.
	_ = c.Sessions.FinishSession(context.Background(), res.SessionID)
	trace = nil
	res2, err := c.Session.LaunchGame("g-hotreload", nil)
	if err != nil || !res2.Launched || len(trace) != 1 || trace[0] != "launch_game" {
		t.Fatalf("expected no Magpie restart when preset unchanged, got trace=%v res=%+v err=%v", trace, res2, err)
	}
}

func TestTextractorAutoAttachAndWindowlessHangDiagnostic(t *testing.T) {
	tmp := t.TempDir()
	gameDir := filepath.Join(tmp, "oldgame")
	gameExe := filepath.Join(gameDir, "old.exe")
	fsStub := &staticFS{
		dirs:  map[string]bool{filepath.Clean(gameDir): true},
		files: map[string]bool{filepath.Clean(gameExe): true},
	}
	proc := &staticProcessAdapter{
		snapshot: []domain.ProcessIdentity{{PID: 6161, CreationTime: 999999999999999999, ImagePath: gameExe}},
		owners:   nil, // No visible window!
	}

	c, err := NewContainer(Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		Emitter:          newCaptureEmitter(),
		Dialogs:          &choiceDialogs{},
		FSAdapter:        fsStub,
		ProcessAdapter:   proc,
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	if err := c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:               "g-textractor",
		Title:            "Old Windowless Game",
		ExecutablePath:   gameExe,
		InstallPath:      gameDir,
		WorkingDirectory: gameDir,
		Status:           domain.StatusNotStarted,
		Tags:             []string{},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Integration.SaveTranslatorToolSettings(integration.TranslatorToolSettings{
		TextractorPath:       `D:\Tools\Textractor\TextractorCLI.exe`,
		AutoAttachTextractor: true,
	}); err != nil {
		t.Fatal(err)
	}

	c.Session.launchTargetFn = func(win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
		return win32.LaunchProcessInfo{ProcessID: 6161}, nil
	}
	var attachedPIDs []uint32
	var attachedPaths []string
	var attachErr error
	c.Session.launchTextractorFn = func(_ context.Context, cliPath string, pid uint32, _ string) (*exec.Cmd, error) {
		attachedPaths = append(attachedPaths, cliPath)
		attachedPIDs = append(attachedPIDs, pid)
		return nil, attachErr
	}

	res, err := c.Session.LaunchGame("g-textractor", nil)
	if err != nil || !res.Launched || res.IntegrationWarning != "" {
		t.Fatalf("expected clean LaunchGame with Textractor auto-attach, got res=%+v err=%v", res, err)
	}
	if len(attachedPIDs) != 1 || attachedPIDs[0] != 6161 || attachedPaths[0] != `D:\Tools\Textractor\TextractorCLI.exe` {
		t.Fatalf("expected Textractor attach on PID 6161, got pids=%v paths=%v", attachedPIDs, attachedPaths)
	}

	// Second launch attempt while process 6161 is running in background with 0 visible windows -> B6 windowless diagnosis.
	blocked, err := c.Session.LaunchGame("g-textractor", nil)
	if err != nil || blocked.Launched || !strings.Contains(blocked.Details, "未检测到可见窗口") {
		t.Fatalf("expected B6 windowless background hang diagnosis, got %+v err=%v", blocked, err)
	}

	// End session, then verify Textractor attach failure does NOT block launch and surfaces IntegrationWarning.
	_ = c.Sessions.FinishSession(context.Background(), res.SessionID)
	attachErr = errors.New("mock textractor start failed")
	resWarn, err := c.Session.LaunchGame("g-textractor", nil)
	if err != nil || !resWarn.Launched || !strings.Contains(resWarn.IntegrationWarning, "TextractorCLI") {
		t.Fatalf("expected non-blocking launch with Textractor failure warning, got %+v err=%v", resWarn, err)
	}

	// Ensure unused session import check passes cleanly.
	_ = session.SnapshotClockVersion
}

type multiPIDTestMagpieBridge struct {
	mu       sync.Mutex
	waited   []uint32
	scaled   uint32
	scaledCh chan uint32
}

func (b *multiPIDTestMagpieBridge) IsMagpieRunning(string) (bool, error) { return true, nil }
func (b *multiPIDTestMagpieBridge) StartMagpie(string) error             { return nil }
func (b *multiPIDTestMagpieBridge) WaitForGameWindow(_ context.Context, pid uint32) (integration.WindowProbeState, error) {
	b.mu.Lock()
	b.waited = append(b.waited, pid)
	b.mu.Unlock()
	if pid == 6202 {
		return integration.WindowProbeState{HasWindow: true, Windowed: true, PID: 6202}, nil
	}
	return integration.WindowProbeState{HasWindow: false, PID: pid}, nil
}
func (b *multiPIDTestMagpieBridge) InvokeScaling(_ context.Context, _ string, pid uint32) (integration.ScalingResult, error) {
	b.mu.Lock()
	b.scaled = pid
	b.mu.Unlock()
	select {
	case b.scaledCh <- pid:
	default:
	}
	return integration.ScalingResult{Scaled: true, ProcessID: pid, MagpiePID: 8888}, nil
}

func TestSessionLaunchForwardsAllTrackedPIDsToMagpieAndGuardsActiveScaling(t *testing.T) {
	tmp := t.TempDir()
	gameDir := filepath.Join(tmp, "game32dir")
	gameExe := filepath.Join(gameDir, "game32.exe")
	magpieDir := filepath.Join(tmp, "magpie")
	magpieExe := filepath.Join(magpieDir, "Magpie.exe")
	leExe := filepath.Join(tmp, "le", "LEProc.exe")

	// Write minimal PE32 (I386 = 0x014c) GUI binary so ValidateExecutableForLocale passes
	pe32 := make([]byte, 0x200)
	pe32[0], pe32[1] = 'M', 'Z'
	pe32[0x3c] = 0x80
	pe32[0x80], pe32[0x81] = 'P', 'E'
	pe32[0x84], pe32[0x85] = 0x4c, 0x01 // IMAGE_FILE_MACHINE_I386
	pe32[0x84+16] = 0x60
	pe32[0x98], pe32[0x99] = 0x0b, 0x01 // PE32
	pe32[0x98+68] = 0x02                // GUI

	for p, data := range map[string][]byte{
		gameExe:   pe32,
		magpieExe: pe32,
		leExe:     pe32,
		filepath.Join(tmp, "le", "LEInstaller.exe"):      []byte("le"),
		filepath.Join(tmp, "le", "LoaderDll.dll"):        []byte("le"),
		filepath.Join(tmp, "le", "LocaleEmulator.dll"):   []byte("le"),
		filepath.Join(tmp, "le", "LECommonLibrary.dll"):  []byte("le"),
		filepath.Join(magpieDir, "config", "config.json"): []byte(`{"profiles":[{"scalingMode":0}]}`),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Simulate wrapper (PID 6201, LEProc.exe) alive alongside child game (PID 6202, game32.exe).
	procAdapter := &staticProcessAdapter{
		snapshot: []domain.ProcessIdentity{
			{PID: 6201, ParentPID: 1, CreationTime: 999999999999999999, ImagePath: leExe},
			{PID: 6202, ParentPID: 6201, CreationTime: 999999999999999999, ImagePath: gameExe},
		},
		owners: []uint32{6202},
	}
	bridge := &multiPIDTestMagpieBridge{scaledCh: make(chan uint32, 1)}
	c, err := NewContainer(Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		Emitter:          newCaptureEmitter(),
		Dialogs:          &choiceDialogs{},
		ProcessAdapter:   procAdapter,
		MagpieBridge:     bridge,
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	ctx := context.Background()
	if _, err := c.Repo.SaveMachinePreferences(ctx, domain.MachinePreferences{
		Integration: domain.IntegrationSettings{
			MagpieEnabled:      true,
			MagpiePath:         magpieExe,
			LocaleEmulatorPath: leExe,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.Repo.UpsertGame(ctx, domain.Game{
		ID:               "g-le-mag",
		Title:            "LE + Magpie Game",
		Status:           domain.StatusNotStarted,
		InstallPath:      gameDir,
		ExecutablePath:   gameExe,
		WorkingDirectory: gameDir,
		MagpieEnabled:    true,
		MagpiePresetID:   domain.MagpiePresetQuality,
		LocaleEmulator:   &domain.LocaleEmulatorConfig{Enabled: true, ExecutablePath: leExe},
		Tags:             []string{},
		CreatedAt:        "2026-01-01T00:00:00Z",
		UpdatedAt:        "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	closeCalled := false
	c.Session.launchTargetFn = func(win32.LaunchSpec) (win32.LaunchProcessInfo, error) {
		return win32.LaunchProcessInfo{ProcessID: 6201}, nil
	}
	c.Session.adminOpsOverride = &adminMagpieOps{
		inspect: func(string) integration.AdminMagpieProbe {
			// Counterexample: Magpie actively scaling another window MUST block closing/terminating Magpie!
			return integration.AdminMagpieProbe{State: integration.AdminMagpieCompatible, MagpiePID: 8888, ActiveScaling: true}
		},
		closeWindow: func(uint32, time.Duration) error {
			closeCalled = true
			return nil
		},
	}

	res, err := c.Session.LaunchGame("g-le-mag", nil)
	if err != nil || !res.Launched {
		t.Fatalf("LaunchGame failed: res=%+v err=%v", res, err)
	}
	if closeCalled {
		t.Fatal("must NOT close or terminate Magpie when ActiveScaling=true")
	}
	if !strings.Contains(res.IntegrationWarning, "正在缩放其他窗口") {
		t.Fatalf("expected active-scaling preset warning, got %q", res.IntegrationWarning)
	}

	select {
	case scaled := <-bridge.scaledCh:
		if scaled != 6202 {
			t.Fatalf("expected Magpie scaling on child game PID 6202, got %d", scaled)
		}
	case <-time.After(3 * time.Second):
		bridge.mu.Lock()
		waited := append([]uint32(nil), bridge.waited...)
		bridge.mu.Unlock()
		t.Fatalf("timed out waiting for Magpie scaling on child PID 6202; waited=%v", waited)
	}
}
