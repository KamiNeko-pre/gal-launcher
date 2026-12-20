//go:build windows

package integration

import (
	"context"
	"errors"
	"testing"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

func TestFindVisibleWindowInTreeFindsChildOfWrapper(t *testing.T) {
	snap := []domain.ProcessIdentity{
		{PID: 100, ParentPID: 1, ImagePath: `D:\Tools\LEProc.exe`},
		{PID: 200, ParentPID: 100, ImagePath: `D:\Games\game32.exe`},
		// Cyclic/self-parent noise must never cause infinite loops
		{PID: 300, ParentPID: 300, ImagePath: `C:\noise1.exe`},
		{PID: 400, ParentPID: 401, ImagePath: `C:\noise2.exe`},
		{PID: 401, ParentPID: 400, ImagePath: `C:\noise3.exe`},
	}

	info, ok, err := findVisibleWindowInTree(100,
		func() ([]domain.ProcessIdentity, error) { return snap, nil },
		func(pid uint32) (win32.WindowInfo, bool, error) {
			if pid == 200 {
				return win32.WindowInfo{HWND: 0x1234, PID: 200, IsWindowed: true}, true, nil
			}
			return win32.WindowInfo{}, false, nil
		},
	)
	if err != nil || !ok || info.PID != 200 || !info.IsWindowed {
		t.Fatalf("expected child PID 200 window via LEProc tree, got info=%+v ok=%v err=%v", info, ok, err)
	}

	// Counterexample: cyclic graph with zero matching window terminates cleanly with ok=false.
	_, okNone, errNone := findVisibleWindowInTree(400,
		func() ([]domain.ProcessIdentity, error) { return snap, nil },
		func(uint32) (win32.WindowInfo, bool, error) { return win32.WindowInfo{}, false, nil },
	)
	if errNone != nil || okNone {
		t.Fatalf("expected clean ok=false for cyclic process tree, got ok=%v err=%v", okNone, errNone)
	}
}

func TestPrepareMagpieScalingForPIDsResolvesSiblingOrChildPID(t *testing.T) {
	var waited []uint32
	var scaledPID uint32
	bridge := &scriptedMagpieBridge{
		waitFn: func(_ context.Context, pid uint32) (WindowProbeState, error) {
			waited = append(waited, pid)
			if pid == 200 {
				return WindowProbeState{HasWindow: true, Windowed: true, PID: 200}, nil
			}
			return WindowProbeState{HasWindow: false, PID: pid}, nil
		},
		invokeFn: func(_ context.Context, _ string, pid uint32) (ScalingResult, error) {
			scaledPID = pid
			return ScalingResult{Scaled: true, ProcessID: pid, MagpiePID: 999}, nil
		},
	}

	cfg := domain.IntegrationSettings{MagpieEnabled: true, MagpiePath: `D:\Tools\Magpie.exe`}
	res, err := PrepareMagpieScalingForPIDs(context.Background(), []uint32{100, 200}, cfg, bridge)
	if err != nil || !res.Scaled || scaledPID != 200 {
		t.Fatalf("expected Magpie scaling to resolve child/sibling PID 200, got res=%+v scaledPID=%d err=%v", res, scaledPID, err)
	}
	if len(waited) != 2 || waited[0] != 100 || waited[1] != 200 {
		t.Fatalf("expected ordered probe across candidate PIDs [100 200], got %v", waited)
	}

	// Counterexample: all PIDs without windows fall back to window_missing error.
	noWinBridge := &scriptedMagpieBridge{
		waitFn: func(_ context.Context, pid uint32) (WindowProbeState, error) {
			return WindowProbeState{HasWindow: false, PID: pid}, nil
		},
		invokeFn: func(context.Context, string, uint32) (ScalingResult, error) {
			t.Fatal("InvokeScaling must not be called without a window")
			return ScalingResult{}, nil
		},
	}
	_, errNoWin := PrepareMagpieScalingForPIDs(context.Background(), []uint32{100, 200}, cfg, noWinBridge)
	var ie *IntegrationError
	if !errors.As(errNoWin, &ie) || ie.Code != "window_missing" {
		t.Fatalf("expected window_missing error, got %v", errNoWin)
	}
}

type scriptedMagpieBridge struct {
	waitFn   func(context.Context, uint32) (WindowProbeState, error)
	invokeFn func(context.Context, string, uint32) (ScalingResult, error)
}

func (b *scriptedMagpieBridge) IsMagpieRunning(string) (bool, error) { return true, nil }
func (b *scriptedMagpieBridge) StartMagpie(string) error             { return nil }
func (b *scriptedMagpieBridge) WaitForGameWindow(ctx context.Context, pid uint32) (WindowProbeState, error) {
	return b.waitFn(ctx, pid)
}
func (b *scriptedMagpieBridge) InvokeScaling(ctx context.Context, mp string, pid uint32) (ScalingResult, error) {
	return b.invokeFn(ctx, mp, pid)
}
