package integration

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

// WindowProbeState describes the observed window state of a game process for Magpie scaling.
type WindowProbeState struct {
	HasWindow bool   `json:"hasWindow"`
	Windowed  bool   `json:"windowed"`
	PID       uint32 `json:"pid"`
}

// ScalingResult reports the outcome of asking Magpie to scale a game window.
type ScalingResult struct {
	Scaled        bool   `json:"scaled"`
	ProcessID     uint32 `json:"processId"`
	MagpiePID     uint32 `json:"magpieProcessId,omitempty"`
	AlreadyScaled bool   `json:"alreadyScaling,omitempty"`
	Error         string `json:"error,omitempty"`
}

// MagpieBridge abstracts process and window interactions for Magpie integration tests.
type MagpieBridge interface {
	IsMagpieRunning(magpiePath string) (bool, error)
	StartMagpie(magpiePath string) error
	WaitForGameWindow(ctx context.Context, processID uint32) (WindowProbeState, error)
	InvokeScaling(ctx context.Context, magpiePath string, targetPID uint32) (ScalingResult, error)
}

// ShouldUseWarmMagpieLaunch reports whether an ordinary non-elevated EXE without Locale Emulator
// can launch directly through the warmed Magpie bridge.
func ShouldUseWarmMagpieLaunch(game domain.Game, hasLocalePlan bool) bool {
	return game.MagpieEnabled &&
		!hasLocalePlan &&
		strings.EqualFold(filepath.Ext(strings.TrimSpace(game.ExecutablePath)), ".exe") &&
		!game.RunAsAdministrator
}

// ShouldTriggerMagpieAfterLaunch reports whether Magpie scaling should run post-launch.
func ShouldTriggerMagpieAfterLaunch(game domain.Game, warmMagpieLaunch bool) bool {
	return game.MagpieEnabled && !warmMagpieLaunch
}

// ValidateMagpiePath validates that magpiePath points to an existing Magpie.exe file.
func ValidateMagpiePath(magpiePath string, fsAdapter FSAdapter) ValidationResult {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	val := strings.TrimSpace(magpiePath)
	if val == "" {
		return ValidationResult{OK: false, Code: "missing", Message: "未配置 Magpie.exe 路径"}
	}
	if !strings.EqualFold(filepath.Base(val), "Magpie.exe") {
		return ValidationResult{OK: false, Code: "filename", Message: "路径必须指向 Magpie.exe"}
	}
	if !fsAdapter.Exists(val) {
		return ValidationResult{OK: false, Code: "missing_file", Message: "找不到 Magpie.exe：" + val + "（请确认文件未被移动或被杀毒软件隔离）"}
	}
	return ValidationResult{OK: true, Path: val}
}

// EnsureMagpieRunning launches Magpie with RunAsInvoker if it is not already running.
func EnsureMagpieRunning(magpiePath string, fsAdapter FSAdapter, bridge MagpieBridge) (started bool, resolvedPath string, err error) {
	v := ValidateMagpiePath(magpiePath, fsAdapter)
	if !v.OK {
		return false, "", &IntegrationError{Code: v.Code, Message: v.Message}
	}
	if bridge != nil {
		running, err := bridge.IsMagpieRunning(v.Path)
		if err != nil {
			return false, "", err
		}
		if running {
			return false, v.Path, nil
		}
		if err := bridge.StartMagpie(v.Path); err != nil {
			return false, "", err
		}
		return true, v.Path, nil
	}
	snap, err := win32.ProcessSnapshot()
	if err == nil && len(win32.MatchProcessesByExePath(snap, v.Path)) > 0 {
		return false, v.Path, nil
	}
	_, err = win32.LaunchTarget(win32.LaunchSpec{
		FilePath:         v.Path,
		Arguments:        "-t",
		WorkingDirectory: filepath.Dir(v.Path),
		HideWindow:       true,
		ExtraEnv:         map[string]string{"__COMPAT_LAYER": "RunAsInvoker"},
	})
	if err != nil {
		return false, "", err
	}
	return true, v.Path, nil
}

// PrepareMagpieScaling validates a windowed game process, targets the window owner PID,
// and verifies that Magpie confirmed scaling output for that exact PID.
func PrepareMagpieScaling(
	ctx context.Context,
	processID uint32,
	settings domain.IntegrationSettings,
	bridge MagpieBridge,
) (ScalingResult, error) {
	if !settings.MagpieEnabled {
		return ScalingResult{}, nil
	}
	if bridge == nil {
		return ScalingResult{}, &IntegrationError{Code: "bridge_unavailable", Message: "Magpie 联动桥不可用"}
	}

	state, err := bridge.WaitForGameWindow(ctx, processID)
	if err != nil {
		return ScalingResult{}, err
	}
	return scaleFromProbeState(ctx, processID, state, settings, bridge)
}

// PrepareMagpieScalingForPIDs checks all candidate launch PIDs (e.g. a launcher wrapper plus
// spawned game children) until one exposes a windowed target, then invokes Magpie scaling.
func PrepareMagpieScalingForPIDs(
	ctx context.Context,
	processIDs []uint32,
	settings domain.IntegrationSettings,
	bridge MagpieBridge,
) (ScalingResult, error) {
	if !settings.MagpieEnabled {
		return ScalingResult{}, nil
	}
	if bridge == nil {
		return ScalingResult{}, &IntegrationError{Code: "bridge_unavailable", Message: "Magpie 联动桥不可用"}
	}
	clean := make([]uint32, 0, len(processIDs))
	seen := make(map[uint32]bool)
	for _, pid := range processIDs {
		if pid > 0 && !seen[pid] {
			seen[pid] = true
			clean = append(clean, pid)
		}
	}
	if len(clean) == 0 {
		return ScalingResult{}, &IntegrationError{Code: "invalid_pid", Message: "缺少游戏进程 ID"}
	}
	if len(clean) == 1 {
		return PrepareMagpieScaling(ctx, clean[0], settings, bridge)
	}
	for _, pid := range clean {
		probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		state, err := bridge.WaitForGameWindow(probeCtx, pid)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return ScalingResult{}, ctx.Err()
			}
			continue
		}
		if state.HasWindow {
			return scaleFromProbeState(ctx, pid, state, settings, bridge)
		}
	}
	return PrepareMagpieScaling(ctx, clean[0], settings, bridge)
}

func scaleFromProbeState(
	ctx context.Context,
	fallbackPID uint32,
	state WindowProbeState,
	settings domain.IntegrationSettings,
	bridge MagpieBridge,
) (ScalingResult, error) {
	if !state.HasWindow {
		return ScalingResult{}, &IntegrationError{Code: "window_missing", Message: "游戏没有创建可用窗口"}
	}
	if !state.Windowed {
		return ScalingResult{}, &IntegrationError{Code: "window_mode_required", Message: "游戏未以窗口模式启动，请先在游戏内设置为窗口模式"}
	}

	targetPID := fallbackPID
	if state.PID > 0 {
		targetPID = state.PID
	}
	res, err := bridge.InvokeScaling(ctx, settings.MagpiePath, targetPID)
	if err != nil {
		return ScalingResult{}, err
	}
	if !res.Scaled || res.ProcessID != targetPID {
		msg := strings.TrimSpace(res.Error)
		if msg == "" {
			msg = "Magpie 未能确认游戏缩放画面"
		}
		return ScalingResult{}, &IntegrationError{Code: "scaling_unverified", Message: msg}
	}
	return res, nil
}
