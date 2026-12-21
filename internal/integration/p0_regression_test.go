//go:build windows

package integration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

func TestWin32MagpieBridgeAndLocaleRuntimeClosure(t *testing.T) {
	bridge := NewWin32MagpieBridge()
	if bridge == nil {
		t.Fatal("expected non-nil Win32MagpieBridge")
	}

	if _, err := bridge.IsMagpieRunning(filepath.Join(t.TempDir(), "Magpie.exe")); err == nil {
		t.Fatal("expected error for missing Magpie.exe")
	}
	if st, err := bridge.WaitForGameWindow(context.Background(), 0); err != nil || st.HasWindow {
		t.Fatalf("expected empty WindowProbeState for PID 0, got %+v err=%v", st, err)
	}
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := bridge.WaitForGameWindow(cancelledCtx, 12345); err == nil {
		t.Fatal("expected cancelled context error")
	}

	// ToolManager must default PrepareLocaleRuntime when omitted.
	tm := NewToolManager(ToolManagerConfig{RootPath: t.TempDir()})
	if tm.cfg.PrepareLocaleRuntime == nil {
		t.Fatal("expected NewToolManager to default PrepareLocaleRuntime")
	}

	leDir := t.TempDir()
	// Missing LECommonLibrary.dll gives clear Chinese diagnostic.
	for _, f := range []string{"LEProc.exe", "LEInstaller.exe", "LoaderDll.dll", "LocaleEmulator.dll"} {
		if err := os.WriteFile(filepath.Join(leDir, f), []byte("stub"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	val := ValidateLocaleEmulator(filepath.Join(leDir, "LEProc.exe"), nil)
	if val.OK || val.Code != "missing-tool-dependency" || !strings.Contains(val.Message, "LECommonLibrary.dll") || !strings.Contains(val.Message, "缺少运行库文件") {
		t.Fatalf("expected Chinese missing-tool-dependency diagnostic, got %+v", val)
	}

	// DefaultPrepareLocaleRuntime succeeds immediately when valid LECommonLibrary.dll is present.
	if err := os.WriteFile(filepath.Join(leDir, "LECommonLibrary.dll"), make([]byte, 128), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := DefaultPrepareLocaleRuntime(context.Background(), leDir); err != nil {
		t.Fatalf("expected nil when LECommonLibrary.dll already present, got %v", err)
	}

	// Missing LEInstaller.exe & LECommonLibrary.dll returns missing-tool-dependency.
	emptyDir := t.TempDir()
	err := DefaultPrepareLocaleRuntime(context.Background(), emptyDir)
	if err == nil {
		t.Fatal("expected error when LEInstaller.exe is missing")
	}
	if ie, ok := err.(*IntegrationError); !ok || ie.Code != "missing-tool-dependency" {
		t.Fatalf("expected IntegrationError missing-tool-dependency, got %v", err)
	}
	_ = domain.ToolLocaleEmulator
}

func TestWaitForMagpieEarlyExitDiagnosesImmediately(t *testing.T) {
	exitCode := int32(-1073741515) // 0xC0000135 STATUS_DLL_NOT_FOUND (missing VC++ runtime)
	start := time.Now()
	err := waitForMagpieAfterLaunch(context.Background(), `D:\Tools\Magpie\Magpie.exe`, win32.LaunchProcessInfo{
		ProcessID: 1234,
		Exited:    true,
		ExitCode:  &exitCode,
	}, magpieLaunchProbeOps{
		startupTimeout: 15 * time.Second,
		findLivePID:    func(string) uint32 { return 0 },
	})
	elapsed := time.Since(start)
	var ie *IntegrationError
	if !errors.As(err, &ie) || ie.Code != "magpie_exited_early" || !strings.Contains(ie.Message, "Visual C++ 2015") || !strings.Contains(ie.Message, "0xC0000135") {
		t.Fatalf("expected immediate magpie_exited_early VC++ diagnostic, got %v", err)
	}
	if elapsed > time.Second {
		t.Fatalf("early-exit diagnosis took too long: %s", elapsed)
	}

	// Mid-startup exit during polling must also fail fast without waiting full 15s.
	polls := 0
	errMid := waitForMagpieReadyWithOps(context.Background(), `D:\Tools\Magpie\Magpie.exe`, 5555, magpieLaunchProbeOps{
		startupTimeout: 15 * time.Second,
		pollInterval:   time.Millisecond,
		findHotkeyHWND: func(uint32) uintptr { return 0 },
		isProcessDead: func(uint32) bool {
			polls++
			return polls >= 2
		},
		findLivePID:  func(string) uint32 { return 0 },
		sleepWithCtx: func(context.Context, time.Duration) error { return nil },
	})
	if !errors.As(errMid, &ie) || ie.Code != "magpie_exited_early" {
		t.Fatalf("expected mid-startup magpie_exited_early, got %v", errMid)
	}

	// Counterexample: if Magpie exited to self-relaunch elevated, adopt the live PID and succeed.
	errAdopted := waitForMagpieAfterLaunch(context.Background(), `D:\Tools\Magpie\Magpie.exe`, win32.LaunchProcessInfo{
		ProcessID: 1234,
		Exited:    true,
	}, magpieLaunchProbeOps{
		startupTimeout: time.Second,
		pollInterval:   time.Millisecond,
		findLivePID:    func(string) uint32 { return 9999 },
		findHotkeyHWND: func(pid uint32) uintptr {
			if pid == 9999 {
				return 0x1234
			}
			return 0
		},
		isProcessDead: func(uint32) bool { return false },
		sleepWithCtx:  func(context.Context, time.Duration) error { return nil },
	})
	if errAdopted != nil {
		t.Fatalf("expected self-relaunch PID adoption to succeed, got %v", errAdopted)
	}
}
