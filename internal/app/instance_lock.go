package app

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

const instanceLockFileName = "library.lock"

func instanceLockPath(userDataDir string) string {
	return filepath.Join(userDataDir, instanceLockFileName)
}

func parseInstanceLockPID(raw string) int {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "pid=") {
			if pid, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "pid="))); err == nil && pid > 0 {
				return pid
			}
		}
	}
	return 0
}

func formatInstanceConflictMessage(lockPath string, holderPID int) string {
	if holderPID > 0 {
		return fmt.Sprintf("当前书库目录已有另一个 Gal Launcher 实例正在运行（PID %d），请先关闭现有窗口后再启动（锁文件：%s）。", holderPID, lockPath)
	}
	return fmt.Sprintf("当前书库目录已有另一个 Gal Launcher 实例正在运行，请先关闭现有窗口后再启动（锁文件：%s）。", lockPath)
}

type noopInstanceLock struct{}

func (noopInstanceLock) Close() error { return nil }

var _ io.Closer = noopInstanceLock{}
