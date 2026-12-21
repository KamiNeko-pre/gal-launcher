//go:build !windows

package app

import (
	"fmt"
	"io"
	"os"
	"syscall"

	"gal-launcher-v2/internal/domain"
)

type unixInstanceLock struct {
	file *os.File
	path string
}

func acquireInstanceLock(userDataDir string) (io.Closer, error) {
	lockPath := instanceLockPath(userDataDir)
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "instance-lock", "打开书库实例锁失败", lockPath, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		buf := make([]byte, 128)
		n, _ := f.ReadAt(buf, 0)
		pid := parseInstanceLockPID(string(buf[:n]))
		_ = f.Close()
		return nil, domain.WrapError(domain.ErrConflict, "instance-locked", formatInstanceConflictMessage(lockPath, pid), lockPath, err)
	}
	_ = f.Truncate(0)
	_, _ = f.Seek(0, io.SeekStart)
	_, _ = fmt.Fprintf(f, "pid=%d\n", os.Getpid())
	return &unixInstanceLock{file: f, path: lockPath}, nil
}

func (l *unixInstanceLock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	err := l.file.Close()
	l.file = nil
	return err
}
