//go:build windows

package win32

import (
	"fmt"
	"sync"
	"syscall"
)

// Go permanently caps syscall.NewCallback allocations (about 2,000 per process), so every
// EnumWindows caller shares one package-level trampoline. Per-call state is looked up by the
// opaque lParam token instead of being captured in a fresh callback.
var (
	enumWindowsMu       sync.Mutex
	enumWindowsNextID   uintptr
	enumWindowsVisitors = map[uintptr]func(hwnd uintptr){}
	enumWindowsCallback = syscall.NewCallback(dispatchEnumWindows)
)

func dispatchEnumWindows(hwnd, token uintptr) uintptr {
	enumWindowsMu.Lock()
	visit := enumWindowsVisitors[token]
	enumWindowsMu.Unlock()
	if visit == nil {
		return 0
	}
	visit(hwnd)
	return 1
}

// enumTopLevelWindows calls visit for every top-level window on the current desktop.
func enumTopLevelWindows(visit func(hwnd uintptr)) error {
	enumWindowsMu.Lock()
	enumWindowsNextID++
	token := enumWindowsNextID
	enumWindowsVisitors[token] = visit
	enumWindowsMu.Unlock()

	defer func() {
		enumWindowsMu.Lock()
		delete(enumWindowsVisitors, token)
		enumWindowsMu.Unlock()
	}()

	ret, _, err := procEnumWindows.Call(enumWindowsCallback, token)
	// On an empty/isolated desktop EnumWindows returns 0 with ERROR_SUCCESS; that is not a failure.
	if ret == 0 && isRealWin32Error(err) {
		return fmt.Errorf("EnumWindows failed: %w", err)
	}
	return nil
}
