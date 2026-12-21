package integration

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gal-launcher-v2/internal/domain"
)

type mapFS struct {
	files map[string][]byte
	dirs  map[string]bool
}

func newMapFS() *mapFS {
	return &mapFS{files: make(map[string][]byte), dirs: make(map[string]bool)}
}

func normFS(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return strings.ToLower(filepath.Clean(p))
	}
	return strings.ToLower(filepath.Clean(abs))
}

func (m *mapFS) Exists(p string) bool {
	k := normFS(p)
	_, ok := m.files[k]
	return ok || m.dirs[k]
}
func (m *mapFS) ReadFile(p string) ([]byte, error) {
	v, ok := m.files[normFS(p)]
	if !ok {
		return nil, os.ErrNotExist
	}
	return v, nil
}
func (m *mapFS) WriteFile(p string, d []byte, _ fs.FileMode) error {
	m.files[normFS(p)] = append([]byte(nil), d...)
	return nil
}
func (m *mapFS) MkdirAll(p string, _ fs.FileMode) error {
	m.dirs[normFS(p)] = true
	return nil
}
func (m *mapFS) Rename(o, n string) error {
	ko, kn := normFS(o), normFS(n)
	if v, ok := m.files[ko]; ok {
		m.files[kn] = v
		delete(m.files, ko)
		return nil
	}
	return os.ErrNotExist
}
func (m *mapFS) RemoveAll(string) error { return nil }

type explodingFS struct{ mapFS }

func (explodingFS) Exists(string) bool             { panic("disabled mode must not inspect fs") }
func (explodingFS) ReadFile(string) ([]byte, error) { panic("disabled mode must not read fs") }

type fakeMagpieBridge struct {
	running     bool
	started     int
	windowState WindowProbeState
	scaleResult ScalingResult
	scaledPID   uint32
}

func (b *fakeMagpieBridge) IsMagpieRunning(string) (bool, error) { return b.running, nil }
func (b *fakeMagpieBridge) StartMagpie(string) error {
	b.started++
	b.running = true
	return nil
}
func (b *fakeMagpieBridge) WaitForGameWindow(context.Context, uint32) (WindowProbeState, error) {
	return b.windowState, nil
}
func (b *fakeMagpieBridge) InvokeScaling(_ context.Context, _ string, targetPID uint32) (ScalingResult, error) {
	b.scaledPID = targetPID
	return b.scaleResult, nil
}

func TestEnhancementTogglesAndMagpieLaunchPaths(t *testing.T) {
	base := domain.Game{
		ID:             "g1",
		ExecutablePath: `C:\Games\game.exe`,
		LocaleEmulator: &domain.LocaleEmulatorConfig{Enabled: false, ExecutablePath: `C:\Tools\LEProc.exe`},
	}
	withMagpie, err := SetGameEnhancement(base, domain.ToolMagpie, true, nil)
	if err != nil || !withMagpie.MagpieEnabled || withMagpie.LocaleEmulator.Enabled {
		t.Fatalf("unexpected magpie toggle: %+v err=%v", withMagpie, err)
	}
	lePath := `D:\Tools\LEProc.exe`
	withLE, err := SetGameEnhancement(withMagpie, domain.ToolLocaleEmulator, true, &lePath)
	if err != nil || !withLE.LocaleEmulator.Enabled || withLE.LocaleEmulator.ExecutablePath != lePath {
		t.Fatalf("unexpected LE toggle: %+v err=%v", withLE, err)
	}
	leOff, _ := SetGameEnhancement(withLE, domain.ToolLocaleEmulator, false, nil)
	if leOff.LocaleEmulator.Enabled || leOff.LocaleEmulator.ExecutablePath != lePath {
		t.Fatalf("disabling LE must preserve executablePath: %+v", leOff.LocaleEmulator)
	}

	adminExe := domain.Game{ExecutablePath: `C:\Games\admin.exe`, MagpieEnabled: true, RunAsAdministrator: true}
	if ShouldUseWarmMagpieLaunch(adminExe, false) || !ShouldTriggerMagpieAfterLaunch(adminExe, false) {
		t.Fatalf("admin EXE must use post-launch path instead of warm launch")
	}
	ordinaryExe := domain.Game{ExecutablePath: `C:\Games\game.exe`, MagpieEnabled: true}
	if !ShouldUseWarmMagpieLaunch(ordinaryExe, false) || ShouldTriggerMagpieAfterLaunch(ordinaryExe, true) {
		t.Fatalf("ordinary EXE should use warm launch")
	}

	mfs := newMapFS()
	_ = mfs.WriteFile(`E:\magpie\Magpie.exe`, []byte("stub"), 0o644)
	if !ValidateMagpiePath(`E:\magpie\Magpie.exe`, mfs).OK {
		t.Fatal("expected valid Magpie.exe")
	}
	if ValidateMagpiePath(`E:\magpie\other.exe`, mfs).Code != "filename" {
		t.Fatal("expected filename error")
	}

	bridge := &fakeMagpieBridge{
		windowState: WindowProbeState{HasWindow: true, Windowed: true, PID: 99},
		scaleResult: ScalingResult{Scaled: true, ProcessID: 99},
	}
	started, _, err := EnsureMagpieRunning(`E:\magpie\Magpie.exe`, mfs, bridge)
	if err != nil || !started || bridge.started != 1 {
		t.Fatalf("expected Magpie started once: started=%v count=%d err=%v", started, bridge.started, err)
	}
	started2, _, _ := EnsureMagpieRunning(`E:\magpie\Magpie.exe`, mfs, bridge)
	if started2 || bridge.started != 1 {
		t.Fatalf("expected already-running Magpie reused without restart")
	}
	res, err := PrepareMagpieScaling(context.Background(), 42, domain.IntegrationSettings{MagpieEnabled: true, MagpiePath: `E:\magpie\Magpie.exe`}, bridge)
	if err != nil || bridge.scaledPID != 99 || res.ProcessID != 99 {
		t.Fatalf("expected scaling to target window owner PID 99, got res=%+v err=%v", res, err)
	}

	// Reject fullscreen or unverified scaling output.
	bridge.windowState.Windowed = false
	if _, err := PrepareMagpieScaling(context.Background(), 42, domain.IntegrationSettings{MagpieEnabled: true}, bridge); err == nil || err.(*IntegrationError).Code != "window_mode_required" {
		t.Fatalf("expected window_mode_required, got %v", err)
	}
	bridge.windowState.Windowed = true
	bridge.scaleResult = ScalingResult{Scaled: true, ProcessID: 123}
	if _, err := PrepareMagpieScaling(context.Background(), 42, domain.IntegrationSettings{MagpieEnabled: true}, bridge); err == nil || err.(*IntegrationError).Code != "scaling_unverified" {
		t.Fatalf("expected scaling_unverified for mismatched PID, got %v", err)
	}
}

func TestMagpiePresetsAndAdminConflictPolicy(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "Magpie.exe")
	cfgDir := filepath.Join(root, "config")
	cfgPath := filepath.Join(cfgDir, "config.json")
	_ = os.MkdirAll(cfgDir, 0o755)
	_ = os.WriteFile(exe, []byte("exe"), 0o644)
	_ = os.WriteFile(cfgPath, []byte(`{
		"shortcuts": {"scale": 2370},
		"scalingModes": [{"name": "User FSR", "effects": [{"name": "FSR\\FSR_EASU"}]}],
		"profiles": [{"scalingMode": 0, "captureMethod": 2}]
	}`), 0o644)

	first, err := ApplyMagpiePreset(exe, domain.MagpiePresetQuality, nil, "")
	if err != nil || !first.Changed || first.ScalingMode != 3 {
		t.Fatalf("ApplyMagpiePreset failed: %+v err=%v", first, err)
	}
	second, err := ApplyMagpiePreset(exe, domain.MagpiePresetQuality, nil, "")
	if err != nil || second.Changed {
		t.Fatalf("expected idempotent second apply, got %+v err=%v", second, err)
	}
	rawCfg, _ := os.ReadFile(cfgPath)
	var parsed map[string]any
	_ = json.Unmarshal(rawCfg, &parsed)
	modes := parsed["scalingModes"].([]any)
	if len(modes) != 5 || modes[0].(map[string]any)["name"] != "User FSR" {
		t.Fatalf("expected user mode preserved + 4 presets, got %+v", modes)
	}
	if _, err := ApplyMagpiePreset(exe, "ultra-secret", nil, ""); err == nil || err.(*IntegrationError).Code != "unknown-magpie-preset" {
		t.Fatalf("expected unknown-magpie-preset error, got %v", err)
	}

	// Admin conflict matrix
	if NeedsAdminMagpieChoice(AdminMagpieProbe{State: AdminMagpieNone}) || NeedsAdminMagpieChoice(AdminMagpieProbe{State: AdminMagpieCompatible}) {
		t.Fatal("none and compatible states must not prompt user")
	}
	pIdle := AdminMagpieProbe{State: AdminMagpieIncompatible, ActiveScaling: false}
	if d := BuildAdminMagpieConflictDialog(pIdle); len(d.Buttons) != 3 || ResolveAdminMagpieChoice(pIdle, 0) != ChoiceRestart || ResolveAdminMagpieChoice(pIdle, 1) != ChoiceSkip || ResolveAdminMagpieChoice(pIdle, 2) != ChoiceCancel {
		t.Fatalf("unexpected 3-button dialog policy")
	}
	pBusy := AdminMagpieProbe{State: AdminMagpieIncompatible, ActiveScaling: true}
	if d := BuildAdminMagpieConflictDialog(pBusy); len(d.Buttons) != 2 || ResolveAdminMagpieChoice(pBusy, 0) != ChoiceSkip || ResolveAdminMagpieChoice(pBusy, 1) != ChoiceCancel {
		t.Fatalf("active scaling must remove restart option")
	}
	// Live Win32 Magpie probe against a non-existent path returns unknown without panic.
	if probe := InspectMagpieForAdminLaunch(filepath.Join(root, "missing", "Magpie.exe"), nil); probe.State != AdminMagpieUnknown {
		t.Fatalf("expected unknown probe for missing Magpie.exe, got %+v", probe)
	}
}

func TestLocaleEmulatorValidationAndPEArchitecture(t *testing.T) {
	toolRoot := filepath.Join(t.TempDir(), "le")
	toolPath := filepath.Join(toolRoot, "LEProc.exe")
	targetPath := filepath.Join(toolRoot, "game.exe")

	// Disabled LE must never touch FS.
	if plan, err := PrepareLocaleEmulator(domain.Game{ExecutablePath: targetPath}, &explodingFS{}); plan != nil || err != nil {
		t.Fatalf("expected nil plan without FS access, got %+v err=%v", plan, err)
	}

	makePE := func(machine uint16) []byte {
		b := make([]byte, 128)
		binary.LittleEndian.PutUint16(b[0:2], 0x5a4d)
		binary.LittleEndian.PutUint32(b[0x3c:0x40], 0x40)
		binary.LittleEndian.PutUint32(b[0x40:0x44], 0x00004550)
		binary.LittleEndian.PutUint16(b[0x44:0x46], machine)
		return b
	}

	mfs := newMapFS()
	for _, f := range requiredLERuntimeFiles {
		_ = mfs.WriteFile(filepath.Join(toolRoot, f), []byte("dll"), 0o644)
	}
	_ = mfs.WriteFile(targetPath, makePE(0x014c), 0o644)

	plan, err := PrepareLocaleEmulator(domain.Game{
		ExecutablePath:   targetPath,
		WorkingDirectory: filepath.Join(toolRoot, "custom-cwd"),
		LocaleEmulator:   &domain.LocaleEmulatorConfig{Enabled: true, ExecutablePath: toolPath},
	}, mfs)
	if err != nil || plan.Bits != 32 || plan.ToolPath != toolPath {
		t.Fatalf("expected x86 LE plan, got %+v err=%v", plan, err)
	}

	// Reject x64 / ARM64 / non-exe / missing dependency with clear Chinese guidance.
	_ = mfs.WriteFile(targetPath, makePE(0x8664), 0o644)
	if _, err := PrepareLocaleEmulator(domain.Game{
		ExecutablePath: targetPath,
		LocaleEmulator: &domain.LocaleEmulatorConfig{Enabled: true, ExecutablePath: toolPath},
	}, mfs); err == nil || LocaleRecoveryAction(err) != domain.LaunchRecoveryLaunchWithoutLocale || !strings.Contains(err.Error(), "64 位") || !strings.Contains(err.Error(), "关闭转区") {
		t.Fatalf("expected Chinese 64-bit unsupported-architecture -> launch-without-locale, got %v", err)
	}

	delete(mfs.files, normFS(filepath.Join(toolRoot, "LoaderDll.dll")))
	if v := ValidateLocaleEmulator(toolPath, mfs); v.OK || v.Code != "missing-tool-dependency" || len(v.Missing) != 1 || v.Missing[0] != "LoaderDll.dll" {
		t.Fatalf("expected missing LoaderDll.dll, got %+v", v)
	}
}
