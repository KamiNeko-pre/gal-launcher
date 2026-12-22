//go:build !windows

package updater

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// WaitForProcessExit is a no-op stub on non-Windows hosts.
func WaitForProcessExit(_ int, _ time.Duration) {}

// CleanupOldExecutable removes leftover .old / .new artifacts next to the current executable.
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
