package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/storage"
)

func libraryOpenError(path string, err error) *domain.DomainError {
	var de *domain.DomainError
	if errors.As(err, &de) && de.Code == domain.ErrFutureVersion {
		return de
	}
	return domain.WrapError(domain.ErrLibraryCorrupt, "corrupt-database", "游戏库数据库已损坏或无法读取，原文件已保留。请重新读取或从备份恢复。", path, err)
}

func (c *Container) tryReopenRepo() (*storage.Repository, *domain.DomainError) {
	c.repoMu.Lock()
	defer c.repoMu.Unlock()
	if c.Repo != nil && c.blockedErr == nil {
		return c.Repo, nil
	}
	repo, err := storage.Open(c.dbPath)
	if err != nil {
		c.blockedErr = libraryOpenError(c.dbPath, err)
		return nil, c.blockedErr
	}
	c.Repo = repo
	c.blockedErr = nil
	_ = c.wireRepoSubsystems(repo)
	return repo, nil
}

// archiveCorruptAndResetRepo preserves the unreadable library.db (+ wal/shm) as a
// timestamped .corrupt.*.bak copy and opens a clean fresh SQLite repository for recovery.
func (c *Container) archiveCorruptAndResetRepo() (*storage.Repository, error) {
	c.repoMu.Lock()
	defer c.repoMu.Unlock()
	if c.blockedErr != nil && c.blockedErr.Code == domain.ErrFutureVersion {
		return nil, c.blockedErr // a newer database is not a broken database
	}
	if c.Repo != nil {
		_ = c.Repo.Close()
		c.Repo = nil
	}
	ts := time.Now().UTC().Format("20060102T150405Z")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		src := c.dbPath + suffix
		if _, err := os.Stat(src); err == nil {
			bak := fmt.Sprintf("%s.corrupt.%s.bak%s", c.dbPath, ts, suffix)
			if rErr := os.Rename(src, bak); rErr != nil {
				return nil, domain.WrapError(domain.ErrIO, "archive-corrupt-db", "无法保全损坏的数据库副本", src, rErr)
			}
		}
	}
	repo, err := storage.Open(c.dbPath)
	if err != nil {
		return nil, err
	}
	c.Repo = repo
	c.blockedErr = nil
	if err := c.wireRepoSubsystems(repo); err != nil {
		return nil, err
	}
	return repo, nil
}

// BeforeClose snapshots active sessions and runs safe ISO cleanup before exit.
func (c *Container) BeforeClose(ctx context.Context) bool {
	if c.Sessions != nil {
		_ = c.Sessions.ShutdownSnapshot()
	}
	if c.ISO != nil {
		_ = c.ISO.BeforeQuit(ctx)
	}
	return false
}

// Shutdown releases SQLite and runtime resources cleanly.
func (c *Container) Shutdown(_ context.Context) {
	c.scanMu.Lock()
	if c.scanCancel != nil {
		c.scanCancel()
		c.scanCancel = nil
	}
	c.scanMu.Unlock()
	c.repoMu.Lock()
	if c.Repo != nil {
		_ = c.Repo.Close()
		c.Repo = nil
	}
	c.repoMu.Unlock()
	if c.instanceLock != nil {
		_ = c.instanceLock.Close()
		c.instanceLock = nil
	}
}

// ServeMediaHTTP routes /media/{thumb,hero,raw} through the active MediaHandler
// and delegates all non-media requests to next (Wails SPA asset handler).
func (c *Container) ServeMediaHTTP(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if strings.HasPrefix(r.URL.Path, "/media/") {
		c.mediaMu.RLock()
		h := c.MediaHandler
		c.mediaMu.RUnlock()
		if h != nil {
			h.ServeHTTP(w, r)
			return
		}
	}
	if next != nil {
		next.ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}

// Services returns the 8 Wails service structs to pass into options.App.Bind.
func (c *Container) Services() []any {
	return []any{
		c.Library,
		c.Session,
		c.Import,
		c.MetadataSvc,
		c.CoverSvc,
		c.Backup,
		c.Integration,
		c.Window,
	}
}

// RecordPerfMark appends a timing mark when GAL_LAUNCHER_V2_PERF_LOG is configured.
func (c *Container) RecordPerfMark(name string) {
	logPath := strings.TrimSpace(c.cfg.PerfLogPath)
	if logPath == "" {
		logPath = strings.TrimSpace(os.Getenv("GAL_LAUNCHER_V2_PERF_LOG"))
	}
	if logPath == "" {
		return
	}
	elapsedMs := float64(time.Since(c.perfStart).Microseconds()) / 1000.0
	line := fmt.Sprintf("%s\t%.2fms\t%s\n", time.Now().UTC().Format(time.RFC3339Nano), elapsedMs, name)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}
