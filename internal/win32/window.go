//go:build windows

package win32

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"gal-launcher-v2/internal/domain"
	"golang.org/x/sys/windows"
)

var (
	modUser32                   = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows             = modUser32.NewProc("EnumWindows")
	procIsWindowVisible         = modUser32.NewProc("IsWindowVisible")
	procIsWindow                = modUser32.NewProc("IsWindow")
	procIsIconic                = modUser32.NewProc("IsIconic")
	procGetWindowRect           = modUser32.NewProc("GetWindowRect")
	procGetWindowThreadPID      = modUser32.NewProc("GetWindowThreadProcessId")
	procGetWindowLongPtrW       = modUser32.NewProc("GetWindowLongPtrW")
	procFindWindowExW           = modUser32.NewProc("FindWindowExW")
	procGetPropW                = modUser32.NewProc("GetPropW")
	procSetForegroundWindow     = modUser32.NewProc("SetForegroundWindow")
	procGetForegroundWindow     = modUser32.NewProc("GetForegroundWindow")
	procBringWindowToTop        = modUser32.NewProc("BringWindowToTop")
	procAllowSetForegroundWindow = modUser32.NewProc("AllowSetForegroundWindow")
	procAttachThreadInput       = modUser32.NewProc("AttachThreadInput")
	procShowWindowAsync         = modUser32.NewProc("ShowWindowAsync")
	procSendMessageTimeoutW     = modUser32.NewProc("SendMessageTimeoutW")
	procPostMessageW            = modUser32.NewProc("PostMessageW")
	procMonitorFromWindow       = modUser32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW         = modUser32.NewProc("GetMonitorInfoW")
	procMessageBoxW             = modUser32.NewProc("MessageBoxW")
)

const (
	gwlStyle            = -16
	wsPopup       int64 = 0x80000000
	swRestore           = 9
	wmClose             = 0x0010
	wmHotkey            = 0x0312
	smtoAbortIfHung     = 0x0002
	monitorDefaultNear  = 2
	hwndMessage   uintptr = ^uintptr(2) // HWND_MESSAGE = (HWND)-3
	magpieScalingClass    = "Window_Magpie_967EB565-6F73-4E94-AE53-00CC42592A22"
	magpieHotkeyClass     = "Magpie_Hotkey"
	magpieSrcHWNDProp     = "Magpie.SrcHWND"
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type monitorInfo struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
}

// WindowInfo describes a visible top-level window belonging to a process.
type WindowInfo struct {
	HWND       uintptr
	PID        uint32
	Width      int32
	Height     int32
	Style      int64
	IsWindowed bool
}

// WindowOwnerPIDs filters pids down to those currently owning at least one visible top-level window.
func WindowOwnerPIDs(pids []uint32) ([]uint32, error) {
	if len(pids) == 0 {
		return nil, nil
	}
	allowed := make(map[uint32]struct{}, len(pids))
	for _, pid := range pids {
		if pid > 0 {
			allowed[pid] = struct{}{}
		}
	}
	if len(allowed) == 0 {
		return nil, nil
	}

	found := make(map[uint32]struct{})
	err := enumTopLevelWindows(func(hwnd uintptr) {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return
		}
		var owner uint32
		_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&owner)))
		if _, ok := allowed[owner]; ok {
			found[owner] = struct{}{}
		}
	})
	if err != nil {
		return nil, err
	}

	var out []uint32
	for _, pid := range pids {
		if _, ok := found[pid]; ok {
			out = append(out, pid)
			delete(found, pid)
		}
	}
	return out, nil
}

// FindLargestVisibleWindow returns the largest non-minimized visible window owned by pid.
func FindLargestVisibleWindow(pid uint32) (WindowInfo, bool, error) {
	if pid == 0 {
		return WindowInfo{}, false, nil
	}
	var best WindowInfo
	var bestArea int64
	var hasBest bool

	err := enumTopLevelWindows(func(hwnd uintptr) {
		var owner uint32
		_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&owner)))
		if owner != pid {
			return
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return
		}
		iconic, _, _ := procIsIconic.Call(hwnd)
		if iconic != 0 {
			return
		}
		var r winRect
		ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		if ok == 0 {
			return
		}
		w := max(int64(0), int64(r.Right-r.Left))
		h := max(int64(0), int64(r.Bottom-r.Top))
		area := w * h
		if area > bestArea {
			bestArea = area
			styleIdx := int(gwlStyle)
			stylePtr, _, _ := procGetWindowLongPtrW.Call(hwnd, uintptr(styleIdx))
			style := int64(stylePtr)
			best = WindowInfo{
				HWND:       hwnd,
				PID:        owner,
				Width:      int32(w),
				Height:     int32(h),
				Style:      style,
				IsWindowed: isWindowedOnMonitor(hwnd, int32(w), int32(h), style),
			}
			hasBest = true
		}
	})
	if err != nil {
		return WindowInfo{}, false, err
	}
	return best, hasBest, nil
}

func isRealWin32Error(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && errno != 0
}

func isWindowedOnMonitor(hwnd uintptr, width, height int32, style int64) bool {
	mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultNear)
	if mon == 0 {
		return true
	}
	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
	if ok == 0 {
		return true
	}
	monW := mi.Monitor.Right - mi.Monitor.Left
	monH := mi.Monitor.Bottom - mi.Monitor.Top
	isBorderlessFullscreen := width >= monW && height >= monH && (style&wsPopup) != 0
	return !isBorderlessFullscreen
}

// IsWindowAliveVisible reports whether hwnd is still a valid visible window.
func IsWindowAliveVisible(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	ok, _, _ := procIsWindow.Call(hwnd)
	if ok == 0 {
		return false
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	return vis != 0
}

// FindMagpieScalingWindow returns the active Magpie scaling window and its owner PID, if any.
func FindMagpieScalingWindow() (hwnd uintptr, ownerPID uint32, active bool) {
	cls, _ := windows.UTF16PtrFromString(magpieScalingClass)
	h, _, _ := procFindWindowExW.Call(0, 0, uintptr(unsafe.Pointer(cls)), 0)
	if h == 0 {
		return 0, 0, false
	}
	_, _, _ = procGetWindowThreadPID.Call(h, uintptr(unsafe.Pointer(&ownerPID)))
	return h, ownerPID, true
}

// MagpieScalingSourceHWND reads Magpie.SrcHWND from a Magpie scaling output window.
func MagpieScalingSourceHWND(scalingHWND uintptr) uintptr {
	prop, _ := windows.UTF16PtrFromString(magpieSrcHWNDProp)
	val, _, _ := procGetPropW.Call(scalingHWND, uintptr(unsafe.Pointer(prop)))
	return val
}

// FindMagpieHotkeyWindow searches message-only windows for Magpie_Hotkey owned by magpiePID.
func FindMagpieHotkeyWindow(magpiePID uint32) uintptr {
	cls, _ := windows.UTF16PtrFromString(magpieHotkeyClass)
	var cursor uintptr
	for {
		next, _, _ := procFindWindowExW.Call(hwndMessage, cursor, uintptr(unsafe.Pointer(cls)), 0)
		if next == 0 {
			return 0
		}
		var owner uint32
		_, _, _ = procGetWindowThreadPID.Call(next, uintptr(unsafe.Pointer(&owner)))
		if owner == magpiePID {
			return next
		}
		cursor = next
	}
}

// ActivateAndSendScaleHotkey brings targetHWND to foreground and dispatches WM_HOTKEY Scale=0 to hotkeyHWND.
func ActivateAndSendScaleHotkey(hotkeyHWND, targetHWND uintptr) error {
	if hotkeyHWND == 0 || targetHWND == 0 {
		return errors.New("hotkey or target window handle is zero")
	}
	// GetCurrentThreadId/AttachThreadInput/SetForegroundWindow must all run on the same OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	tryActivate := func() {
		if iconic, _, _ := procIsIconic.Call(targetHWND); iconic != 0 {
			_, _, _ = procShowWindowAsync.Call(targetHWND, swRestore)
		}
		fore, _, _ := procGetForegroundWindow.Call()
		var forePID uint32
		var targetPID uint32
		foreThread, _, _ := procGetWindowThreadPID.Call(fore, uintptr(unsafe.Pointer(&forePID)))
		targetThread, _, _ := procGetWindowThreadPID.Call(targetHWND, uintptr(unsafe.Pointer(&targetPID)))
		currThread := windows.GetCurrentThreadId()

		_, _, _ = procAllowSetForegroundWindow.Call(^uintptr(0))
		attachedFore := foreThread != 0 && uint32(foreThread) != currThread
		if attachedFore {
			res, _, _ := procAttachThreadInput.Call(uintptr(currThread), foreThread, 1)
			attachedFore = res != 0
		}
		attachedTarget := targetThread != 0 && uint32(targetThread) != currThread && targetThread != foreThread
		if attachedTarget {
			res, _, _ := procAttachThreadInput.Call(uintptr(currThread), targetThread, 1)
			attachedTarget = res != 0
		}

		_, _, _ = procBringWindowToTop.Call(targetHWND)
		_, _, _ = procSetForegroundWindow.Call(targetHWND)

		if attachedTarget {
			_, _, _ = procAttachThreadInput.Call(uintptr(currThread), targetThread, 0)
		}
		if attachedFore {
			_, _, _ = procAttachThreadInput.Call(uintptr(currThread), foreThread, 0)
		}
	}

	var nowFore uintptr
	for attempt := 0; attempt < 2; attempt++ {
		tryActivate()
		time.Sleep(150 * time.Millisecond)
		nowFore, _, _ = procGetForegroundWindow.Call()
		if nowFore == targetHWND {
			break
		}
	}
	if nowFore != targetHWND {
		return errors.New("Windows 拒绝将游戏窗口切到前台；为避免把 Magpie 热键发给其他窗口，本次没有触发超分")
	}

	var msgResult uintptr
	sent, _, err := procSendMessageTimeoutW.Call(
		hotkeyHWND,
		wmHotkey,
		0,
		0,
		smtoAbortIfHung,
		3000,
		uintptr(unsafe.Pointer(&msgResult)),
	)
	if sent == 0 {
		return fmt.Errorf("无法向 Magpie 发送缩放消息: %w", err)
	}
	return nil
}

// CloseProcessMainWindows sends WM_CLOSE to visible top-level windows owned by pid
// (falling back to hidden top-level windows owned by pid for tray apps like Magpie -t)
// and waits up to timeout for process exit without force-killing.
func CloseProcessMainWindows(pid uint32, timeout time.Duration) error {
	if pid == 0 {
		return errors.New("invalid process ID")
	}
	var visibleTargets []uintptr
	var hiddenTargets []uintptr
	err := enumTopLevelWindows(func(hwnd uintptr) {
		var owner uint32
		_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&owner)))
		if owner != pid {
			return
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis != 0 {
			visibleTargets = append(visibleTargets, hwnd)
		} else {
			hiddenTargets = append(hiddenTargets, hwnd)
		}
	})
	if err != nil {
		return err
	}
	targets := visibleTargets
	if len(targets) == 0 {
		targets = hiddenTargets
	}
	if len(targets) == 0 {
		return errors.New("process has no top-level window to close gracefully")
	}
	for _, hwnd := range targets {
		_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		obs := ReadProcessIdentity(pid, 0)
		if obs.State == ProcessDead {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	obs := ReadProcessIdentity(pid, 0)
	if obs.State == ProcessDead {
		return nil
	}
	return fmt.Errorf("process %d did not exit within %s after WM_CLOSE", pid, timeout)
}

// TerminateProcessByName terminates pid only if it is currently alive and its executable
// basename matches expectedBaseName, waiting up to timeout for handle termination.
// Used for tray-only helpers (such as idle `Magpie.exe -t` when switching presets) that ignore WM_CLOSE.
func TerminateProcessByName(pid uint32, expectedBaseName string, timeout time.Duration) error {
	if pid == 0 {
		return errors.New("invalid process ID")
	}
	obs := ReadProcessIdentity(pid, 0)
	if obs.State == ProcessDead {
		return nil
	}
	base := filepath.Base(strings.TrimSpace(obs.Identity.ImagePath))
	if expectedBaseName != "" && !strings.EqualFold(base, expectedBaseName) {
		return fmt.Errorf("process %d executable mismatch: got %q want %q", pid, base, expectedBaseName)
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err := windows.TerminateProcess(h, 0); err != nil {
		obsAfter := ReadProcessIdentity(pid, 0)
		if obsAfter.State == ProcessDead {
			return nil
		}
		return err
	}
	waitMs := uint32(timeout.Milliseconds())
	if waitMs == 0 {
		waitMs = 1500
	}
	event, err := windows.WaitForSingleObject(h, waitMs)
	if err != nil {
		return err
	}
	if event != uint32(windows.WAIT_OBJECT_0) {
		return fmt.Errorf("process %d did not terminate within %s", pid, timeout)
	}
	return nil
}

// ShowErrorBox displays a native Windows modal error dialog when startup fails before Wails initializes.
func ShowErrorBox(title, text string) {
	const mbIconError uintptr = 0x00000010
	const mbSetForeground uintptr = 0x00010000
	tPtr, _ := windows.UTF16PtrFromString(title)
	mPtr, _ := windows.UTF16PtrFromString(text)
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), mbIconError|mbSetForeground)
}

// MatchProcessesByExePath filters a snapshot for entries matching exePath (case-insensitive).
func MatchProcessesByExePath(snapshot []domain.ProcessIdentity, exePath string) []domain.ProcessIdentity {
	want := strings.ToLower(strings.TrimSpace(exePath))
	if want == "" {
		return nil
	}
	var matches []domain.ProcessIdentity
	for _, p := range snapshot {
		if strings.EqualFold(strings.TrimSpace(p.ImagePath), want) {
			matches = append(matches, p)
		}
	}
	return matches
}
