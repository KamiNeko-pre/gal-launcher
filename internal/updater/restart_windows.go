//go:build windows

package updater

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// WaitForProcessExit blocks up to timeout until pid exits so the newly launched
// updated executable does not race with the exiting old process over the instance
// lock, SQLite WAL files, or WebView2 user-data directory.
func WaitForProcessExit(pid int, timeout time.Duration) {
	if pid <= 0 || pid == os.Getpid() {
		return
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil || h == 0 {
		return
	}
	defer windows.CloseHandle(h)

	waitMs := uint32(timeout.Milliseconds())
	if waitMs == 0 {
		waitMs = 5000
	}
	_, _ = windows.WaitForSingleObject(h, waitMs)
}

// CleanupOldExecutable removes leftover .old / .new artifacts next to the current
// executable after a successful in-place self-update.
func CleanupOldExecutable() {
	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		return
	}
	exePath = filepath.Clean(exePath)
	for _, suffix := range []string{".old", ".new"} {
		candidate := exePath + suffix
		if _, statErr := os.Stat(candidate); statErr == nil {
			_ = os.Remove(candidate)
		}
	}
}
