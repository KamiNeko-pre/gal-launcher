//go:build windows

package integration

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"

	"gal-launcher-v2/internal/win32"
)

const (
	magpieStartupTimeout      = 15 * time.Second
	magpieHotkeyReadyTimeout  = 5 * time.Second
	magpieGameWindowTimeout   = 10 * time.Second
	magpieFirstScaleWait      = 500 * time.Millisecond
	magpieRetryScaleWait      = 25 * time.Second
	magpieStabilizeDelay      = 700 * time.Millisecond
	magpieRetryBetweenDelay   = 500 * time.Millisecond
	magpiePollInterval        = 150 * time.Millisecond
	magpieStartupPollInterval = 100 * time.Millisecond
)

// Win32MagpieBridge implements MagpieBridge using native Windows APIs.
type Win32MagpieBridge struct{}

// NewWin32MagpieBridge constructs the production Win32 Magpie bridge.
func NewWin32MagpieBridge() *Win32MagpieBridge {
	return &Win32MagpieBridge{}
}

// IsMagpieRunning reports whether an instance matching magpiePath is currently running.
func (b *Win32MagpieBridge) IsMagpieRunning(magpiePath string) (bool, error) {
	v := ValidateMagpiePath(magpiePath, nil)
	if !v.OK {
		return false, &IntegrationError{Code: v.Code, Message: v.Message}
	}
	expected, err := filepath.Abs(v.Path)
	if err != nil {
		return false, err
	}
	snap, err := win32.ProcessSnapshot()
	if err != nil {
		return false, err
	}
	return len(win32.MatchProcessesByExePath(snap, expected)) > 0, nil
}

// StartMagpie starts Magpie at the launcher's integrity level (RunAsInvoker) and waits
// until its Magpie_Hotkey message-only window is ready.
func (b *Win32MagpieBridge) StartMagpie(magpiePath string) error {
	v := ValidateMagpiePath(magpiePath, nil)
	if !v.OK {
		return &IntegrationError{Code: v.Code, Message: v.Message}
	}
	expected, err := filepath.Abs(v.Path)
	if err != nil {
		return err
	}

	snap, err := win32.ProcessSnapshot()
	if err != nil {
		return err
	}
	if matches := win32.MatchProcessesByExePath(snap, expected); len(matches) > 0 {
		if waitForMagpieHotkey(context.Background(), expected, matches[0].PID, magpieHotkeyReadyTimeout) != 0 {
			return nil
		}
		return &IntegrationError{Code: "magpie_not_ready", Message: "Magpie 未就绪或版本不支持当前联动接口"}
	}
	for _, p := range snap {
		if p.ImagePath != "" && strings.EqualFold(filepath.Base(p.ImagePath), "Magpie.exe") {
			return &IntegrationError{Code: "magpie_conflict", Message: "另一份 Magpie 正在运行，请退出它或在启动器中选择该 Magpie.exe"}
		}
	}

	info, err := win32.LaunchTarget(win32.LaunchSpec{
		FilePath:         expected,
		Arguments:        "-t",
		WorkingDirectory: filepath.Dir(expected),
		HideWindow:       true,
		ExtraEnv:         map[string]string{"__COMPAT_LAYER": "RunAsInvoker"},
	})
	if err != nil {
		return err
	}

	return waitForMagpieAfterLaunch(context.Background(), expected, info, defaultMagpieLaunchProbeOps())
}

type magpieLaunchProbeOps struct {
	startupTimeout  time.Duration
	pollInterval    time.Duration
	findLivePID     func(magpieExe string) uint32
	isProcessDead   func(pid uint32) bool
	findHotkeyHWND  func(pid uint32) uintptr
	sleepWithCtx    func(ctx context.Context, d time.Duration) error
}

func defaultMagpieLaunchProbeOps() magpieLaunchProbeOps {
	return magpieLaunchProbeOps{
		startupTimeout: magpieStartupTimeout,
		pollInterval:   magpieStartupPollInterval,
		findLivePID:    findLiveMagpiePID,
		isProcessDead: func(pid uint32) bool {
			return win32.ReadProcessIdentity(pid, 0).State == win32.ProcessDead
		},
		findHotkeyHWND: win32.FindMagpieHotkeyWindow,
		sleepWithCtx:   sleepWithContext,
	}
}

func findLiveMagpiePID(magpieExe string) uint32 {
	snap, err := win32.ProcessSnapshot()
	if err != nil {
		return 0
	}
	if matches := win32.MatchProcessesByExePath(snap, magpieExe); len(matches) > 0 {
		return matches[0].PID
	}
	return 0
}

func newMagpieEarlyExitError(exitCode *int32) *IntegrationError {
	codeHint := ""
	if exitCode != nil {
		u := uint32(*exitCode)
		if u >= 0x80000000 {
			codeHint = fmt.Sprintf("（退出码 0x%08X）", u)
		} else {
			codeHint = fmt.Sprintf("（退出码 %d）", *exitCode)
		}
	}
	hint := "。请单独打开所选 Magpie.exe，按 Windows 或 Magpie 的具体提示处理后重试。"
	if exitCode != nil && uint32(*exitCode) == 0xC0000135 {
		hint = "。Windows 报告缺少 DLL。请先单独运行 Magpie 查看缺失文件名；如果提示缺少 VCRUNTIME140 或 MSVCP140，请安装对应架构的微软 Visual C++ 2015–2022 运行库，再重试。"
	}
	return &IntegrationError{
		Code:    "magpie_exited_early",
		Message: "Magpie 启动后立即退出" + codeHint + hint,
	}
}

func waitForMagpieAfterLaunch(ctx context.Context, magpieExe string, info win32.LaunchProcessInfo, ops magpieLaunchProbeOps) error {
	pid := info.ProcessID
	if info.Exited {
		if adopted := ops.findLivePID(magpieExe); adopted > 0 {
			pid = adopted
		} else {
			return newMagpieEarlyExitError(info.ExitCode)
		}
	}
	return waitForMagpieReadyWithOps(ctx, magpieExe, pid, ops)
}

// WaitForMagpieReady waits until the Magpie instance at magpiePath (or magpiePID) exposes
// its Magpie_Hotkey message-only window so scaling requests will not race startup.
func WaitForMagpieReady(ctx context.Context, magpiePath string, magpiePID uint32) error {
	v := ValidateMagpiePath(magpiePath, nil)
	if !v.OK {
		return &IntegrationError{Code: v.Code, Message: v.Message}
	}
	expected, err := filepath.Abs(v.Path)
	if err != nil {
		return err
	}
	return waitForMagpieReadyWithOps(ctx, expected, magpiePID, defaultMagpieLaunchProbeOps())
}

func waitForMagpieReadyWithOps(ctx context.Context, expected string, magpiePID uint32, ops magpieLaunchProbeOps) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if ops.startupTimeout <= 0 {
		ops.startupTimeout = magpieStartupTimeout
	}
	if ops.pollInterval <= 0 {
		ops.pollInterval = magpieStartupPollInterval
	}
	if ops.sleepWithCtx == nil {
		ops.sleepWithCtx = sleepWithContext
	}
	hwnd, exitedEarly := waitForMagpieHotkeyWithProbe(ctx, expected, magpiePID, ops.startupTimeout, ops)
	if hwnd != 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if exitedEarly {
		return newMagpieEarlyExitError(nil)
	}
	return &IntegrationError{Code: "magpie_not_ready", Message: "Magpie 未就绪或版本不支持当前联动接口"}
}

// WaitForGameWindow polls for a visible non-minimized window owned by processID or its
// descendant child processes (e.g. when launched through a wrapper such as LEProc.exe).
func (b *Win32MagpieBridge) WaitForGameWindow(ctx context.Context, processID uint32) (WindowProbeState, error) {
	if processID == 0 {
		return WindowProbeState{}, nil
	}
	deadline := time.Now().Add(magpieGameWindowTimeout)
	for {
		if err := ctx.Err(); err != nil {
			return WindowProbeState{}, err
		}
		info, ok, err := findVisibleWindowInTree(processID, win32.ProcessSnapshot, win32.FindLargestVisibleWindow)
		if err != nil {
			return WindowProbeState{}, err
		}
		if ok {
			return WindowProbeState{
				HasWindow: true,
				Windowed:  info.IsWindowed,
				PID:       info.PID,
			}, nil
		}
		if !time.Now().Before(deadline) {
			return WindowProbeState{HasWindow: false, PID: processID}, nil
		}
		if err := sleepWithContext(ctx, magpiePollInterval); err != nil {
			return WindowProbeState{}, err
		}
	}
}

func findVisibleWindowInTree(
	rootPID uint32,
	snapFn func() ([]domain.ProcessIdentity, error),
	findWinFn func(uint32) (win32.WindowInfo, bool, error),
) (win32.WindowInfo, bool, error) {
	if rootPID == 0 || findWinFn == nil {
		return win32.WindowInfo{}, false, nil
	}
	if info, ok, err := findWinFn(rootPID); err != nil || ok {
		return info, ok, err
	}
	if snapFn == nil {
		return win32.WindowInfo{}, false, nil
	}
	snap, err := snapFn()
	if err != nil || len(snap) == 0 {
		return win32.WindowInfo{}, false, nil
	}

	childrenByParent := make(map[uint32][]uint32)
	for _, p := range snap {
		if p.PID > 0 && p.ParentPID > 0 && p.PID != p.ParentPID {
			childrenByParent[p.ParentPID] = append(childrenByParent[p.ParentPID], p.PID)
		}
	}
	visited := map[uint32]bool{rootPID: true}
	queue := append([]uint32(nil), childrenByParent[rootPID]...)
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		if pid == 0 || visited[pid] {
			continue
		}
		visited[pid] = true
		if info, ok, err := findWinFn(pid); err != nil {
			return win32.WindowInfo{}, false, err
		} else if ok {
			return info, true, nil
		}
		queue = append(queue, childrenByParent[pid]...)
	}
	return win32.WindowInfo{}, false, nil
}

// InvokeScaling sends Magpie's scale hotkey to the game's largest visible window and verifies
// that Magpie's scaling output window stabilizes for that source window.
func (b *Win32MagpieBridge) InvokeScaling(ctx context.Context, magpiePath string, targetPID uint32) (ScalingResult, error) {
	return b.invokeScaling(ctx, magpiePath, targetPID, nil)
}

func (b *Win32MagpieBridge) invokeScaling(ctx context.Context, magpiePath string, targetPID uint32, validate func(uint32) error) (ScalingResult, error) {
	if targetPID == 0 {
		return ScalingResult{}, &IntegrationError{Code: "invalid_pid", Message: "缺少游戏进程 ID"}
	}
	v := ValidateMagpiePath(magpiePath, nil)
	if !v.OK {
		return ScalingResult{}, &IntegrationError{Code: v.Code, Message: v.Message}
	}
	expected, err := filepath.Abs(v.Path)
	if err != nil {
		return ScalingResult{}, err
	}

	snap, err := win32.ProcessSnapshot()
	if err != nil {
		return ScalingResult{}, err
	}
	matches := win32.MatchProcessesByExePath(snap, expected)
	if len(matches) == 0 {
		return ScalingResult{}, &IntegrationError{Code: "magpie_not_running", Message: "Magpie 未运行"}
	}
	magpiePID := matches[0].PID

	if err := assertMagpieIntegrityCompatible(targetPID, magpiePID); err != nil {
		return ScalingResult{}, err
	}

	hotkeyHWND := waitForMagpieHotkey(ctx, expected, magpiePID, magpieHotkeyReadyTimeout)
	if err := ctx.Err(); err != nil {
		return ScalingResult{}, err
	}
	if hotkeyHWND == 0 {
		return ScalingResult{}, &IntegrationError{Code: "magpie_not_ready", Message: "Magpie 未就绪或版本不支持当前联动接口"}
	}

	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return ScalingResult{}, err
		}
		winInfo, ok, err := win32.FindLargestVisibleWindow(targetPID)
		if err != nil {
			return ScalingResult{}, err
		}
		if !ok {
			return ScalingResult{}, &IntegrationError{Code: "window_missing", Message: "游戏窗口已关闭"}
		}

		if existingOut, ownerPID, active := win32.FindMagpieScalingWindow(); active {
			if ownerPID == magpiePID && win32.MagpieScalingSourceHWND(existingOut) == winInfo.HWND {
				return ScalingResult{
					Scaled:        true,
					ProcessID:     targetPID,
					MagpiePID:     magpiePID,
					AlreadyScaled: true,
				}, nil
			}
			return ScalingResult{}, &IntegrationError{Code: "magpie_busy", Message: "Magpie 正在缩放其他窗口，请先结束当前缩放"}
		}

		if validate != nil {
			if err := validate(targetPID); err != nil {
				return ScalingResult{}, err
			}
		}
		if err := win32.ActivateAndSendScaleHotkey(hotkeyHWND, winInfo.HWND); err != nil {
			return ScalingResult{}, err
		}

		waitDur := magpieFirstScaleWait
		if attempt > 0 {
			waitDur = magpieRetryScaleWait
		}
		outHWND, err := waitForMagpieScalingOutput(ctx, magpiePID, targetPID, winInfo.HWND, waitDur)
		if err != nil {
			return ScalingResult{}, err
		}
		if outHWND != 0 {
			return ScalingResult{
				Scaled:    true,
				ProcessID: targetPID,
				MagpiePID: magpiePID,
			}, nil
		}

		if attempt == 0 {
			if err := sleepWithContext(ctx, magpieRetryBetweenDelay); err != nil {
				return ScalingResult{}, err
			}
		}
	}

	return ScalingResult{
		Scaled:    false,
		ProcessID: targetPID,
		MagpiePID: magpiePID,
		Error:     "Magpie 未能建立游戏缩放画面，请检查捕获方式、缩放预设和显卡支持；游戏仍在运行",
	}, nil
}

func assertMagpieIntegrityCompatible(gamePID, magpiePID uint32) error {
	ctrlInt, ctrlErr := win32.ProcessIntegrityLevel(0)
	gameInt, gameErr := win32.ProcessIntegrityLevel(gamePID)
	magpieInt, magpieErr := win32.ProcessIntegrityLevel(magpiePID)
	return evaluateMagpieIntegrity(ctrlInt, ctrlErr, gameInt, gameErr, magpieInt, magpieErr)
}

func evaluateMagpieIntegrity(ctrlInt uint32, ctrlErr error, gameInt uint32, gameErr error, magpieInt uint32, magpieErr error) error {
	if magpieErr != nil && win32.IsErrAccessDenied(magpieErr) && ctrlErr == nil && !win32.IsHighIntegrity(ctrlInt) {
		return &IntegrationError{Code: "launcher_integrity_low", Message: "启动器权限低于 Magpie（无法访问高权限 Magpie 进程）。请退出 Magpie，用普通方式重新打开 Magpie，或让启动器与 Magpie 以相同权限运行后再重试超分。"}
	}
	if gameErr != nil && win32.IsErrAccessDenied(gameErr) && magpieErr == nil && !win32.IsHighIntegrity(magpieInt) {
		return &IntegrationError{Code: "magpie_integrity_low", Message: "游戏进程权限高于 Magpie，当前无法缩放。你可以原画游玩；下次若游戏不需要提权，请取消该游戏的管理员启动选项。"}
	}
	if gameErr == nil && magpieErr == nil && gameInt > magpieInt {
		return &IntegrationError{Code: "magpie_integrity_low", Message: "确认游戏进程的权限高于 Magpie，当前无法缩放。你可以原画游玩；下次若游戏不需要提权，请取消该游戏的管理员启动选项。"}
	}
	if magpieErr == nil && ctrlErr == nil && magpieInt > ctrlInt {
		return &IntegrationError{Code: "launcher_integrity_low", Message: "确认 Magpie 权限高于启动器。请退出 Magpie，用普通方式重新打开 Magpie，再重试超分。"}
	}
	if gameErr != nil || magpieErr != nil || ctrlErr != nil {
		return &IntegrationError{Code: "integrity_unknown", Message: "无法核对游戏、Magpie 与启动器的运行权限，未发送缩放指令。请确认三者是由同一 Windows 用户运行后重试。"}
	}
	return nil
}

func waitForMagpieHotkey(ctx context.Context, magpieExe string, magpiePID uint32, timeout time.Duration) uintptr {
	hwnd, _ := waitForMagpieHotkeyWithProbe(ctx, magpieExe, magpiePID, timeout, defaultMagpieLaunchProbeOps())
	return hwnd
}

func waitForMagpieHotkeyWithProbe(
	ctx context.Context,
	magpieExe string,
	magpiePID uint32,
	timeout time.Duration,
	ops magpieLaunchProbeOps,
) (uintptr, bool) {
	deadline := time.Now().Add(timeout)
	for {
		if ctx.Err() != nil {
			return 0, false
		}
		if magpiePID == 0 && ops.findLivePID != nil {
			magpiePID = ops.findLivePID(magpieExe)
		}
		if magpiePID > 0 {
			if ops.findHotkeyHWND != nil {
				if hwnd := ops.findHotkeyHWND(magpiePID); hwnd != 0 {
					return hwnd, false
				}
			}
			if ops.isProcessDead != nil && ops.isProcessDead(magpiePID) {
				if ops.findLivePID != nil {
					if adopted := ops.findLivePID(magpieExe); adopted > 0 && adopted != magpiePID {
						magpiePID = adopted
						continue
					}
				}
				return 0, true
			}
		}
		if !time.Now().Before(deadline) {
			return 0, false
		}
		if err := ops.sleepWithCtx(ctx, ops.pollInterval); err != nil {
			return 0, false
		}
	}
}

func waitForMagpieScalingOutput(
	ctx context.Context,
	magpiePID, gamePID uint32,
	sourceHWND uintptr,
	timeout time.Duration,
) (uintptr, error) {
	deadline := time.Now().Add(timeout)
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		outHWND, ownerPID, active := win32.FindMagpieScalingWindow()
		if active && ownerPID == magpiePID && win32.IsWindowAliveVisible(outHWND) && win32.MagpieScalingSourceHWND(outHWND) == sourceHWND {
			if err := sleepWithContext(ctx, magpieStabilizeDelay); err != nil {
				return 0, err
			}
			out2, _, active2 := win32.FindMagpieScalingWindow()
			if active2 && out2 == outHWND && win32.IsWindowAliveVisible(out2) {
				return outHWND, nil
			}
		}
		if !win32.IsWindowAliveVisible(sourceHWND) {
			return 0, nil
		}
		if nextWin, ok, _ := win32.FindLargestVisibleWindow(gamePID); ok && nextWin.HWND != sourceHWND {
			return 0, nil
		}
		if !time.Now().Before(deadline) {
			return 0, nil
		}
		if err := sleepWithContext(ctx, magpiePollInterval); err != nil {
			return 0, err
		}
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

var _ MagpieBridge = (*Win32MagpieBridge)(nil)
