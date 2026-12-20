//go:build windows

package app

import (
	"fmt"
	"io"
	"os"
	"strings"

	"gal-launcher-v2/internal/domain"
	"golang.org/x/sys/windows"
)

const (
	// Lock 1 byte past the PID header so other processes can still read the PID while the lock is held.
	instanceLockByteOffset uint32 = 4096
)

type windowsInstanceLock struct {
	handle windows.Handle
	path   string
}

func acquireInstanceLock(userDataDir string) (io.Closer, error) {
	lockPath := instanceLockPath(userDataDir)
	ptr, err := windows.UTF16PtrFromString(lockPath)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "instance-lock", "无法解析实例锁路径", lockPath, err)
	}

	h, err := windows.CreateFile(
		ptr,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_ALWAYS,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "instance-lock", "打开书库实例锁失败", lockPath, err)
	}

	var ol windows.Overlapped
	ol.Offset = instanceLockByteOffset
	if err := windows.LockFileEx(
		h,
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&ol,
	); err != nil {
		pid := readWindowsLockPID(h)
		_ = windows.CloseHandle(h)
		return nil, domain.WrapError(domain.ErrConflict, "instance-locked", formatInstanceConflictMessage(lockPath, pid), lockPath, err)
	}

	writeWindowsLockPID(h, os.Getpid())
	return &windowsInstanceLock{handle: h, path: lockPath}, nil
}

func readWindowsLockPID(h windows.Handle) int {
	var buf [128]byte
	if _, err := windows.Seek(h, 0, io.SeekStart); err != nil {
		return 0
	}
	var n uint32
	if err := windows.ReadFile(h, buf[:], &n, nil); err != nil || n == 0 {
		return 0
	}
	return parseInstanceLockPID(strings.TrimRight(string(buf[:n]), "\x00"))
}

func writeWindowsLockPID(h windows.Handle, pid int) {
	if _, err := windows.Seek(h, 0, io.SeekStart); err != nil {
		return
	}
	_ = windows.SetEndOfFile(h)
	payload := []byte(fmt.Sprintf("pid=%d\n", pid))
	var written uint32
	_ = windows.WriteFile(h, payload, &written, nil)
}

func (l *windowsInstanceLock) Close() error {
	if l == nil || l.handle == 0 || l.handle == windows.InvalidHandle {
		return nil
	}
	var ol windows.Overlapped
	ol.Offset = instanceLockByteOffset
	_ = windows.UnlockFileEx(l.handle, 0, 1, 0, &ol)
	err := windows.CloseHandle(l.handle)
	l.handle = windows.InvalidHandle
	return err
}
