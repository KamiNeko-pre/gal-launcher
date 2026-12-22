package app

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/cover"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/integration"
	"gal-launcher-v2/internal/iso"
	"gal-launcher-v2/internal/launcher"
	"gal-launcher-v2/internal/media"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
	"gal-launcher-v2/internal/session"
	"gal-launcher-v2/internal/storage"
	"gal-launcher-v2/internal/updater"
	"gal-launcher-v2/internal/win32"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Config configures the v2 backend application container.
type Config struct {
	UserDataDir      string
	Version          string
	PerfLogPath      string
	Emitter          EventEmitter
	Dialogs          DialogProvider
	NetClient        *netclient.Client
	MetadataService  *metadata.Service
	CoverSources     *cover.Orchestrator
	ISOBackend       win32.VirtDiskBackend
	ProcessAdapter   launcher.ProcessAdapter
	SnapshotProvider session.SnapshotProvider
	FSAdapter        launcher.FSAdapter
	ShortcutReader   launcher.ShortcutReader
	IconExtractor    launcher.IconExtractor
	MagpieBridge     integration.MagpieBridge
	HTTPDoer         integration.HTTPDoer
	Updater          *updater.Manager
	NextAssetHandler http.Handler
	RecycleFn        func(string) error
	SkipStartupAsync bool
}

// Container owns all backend subsystems and the 8 Wails service structs.
type Container struct {
	cfg           Config
	userDataDir   string
	libraryRoot   string
	dbPath        string
	cacheRoot     string
	repoMu        sync.RWMutex
	Repo          *storage.Repository
	blockedErr    *domain.DomainError
	Archiver      *media.Archiver
	Thumbs        *media.ThumbnailCache
	MediaHandler  http.Handler
	Net           *netclient.Client
	Metadata      *metadata.Service
	MetaQueue     *metadata.Queue
	Cover         *cover.Orchestrator
	CoverCache    *cover.CacheStore
	Sessions      *session.Manager
	ISO           *iso.LifecycleManager
	Tools         *integration.ToolManager
	Updater       *updater.Manager
	MagpieBridge  integration.MagpieBridge
	emitter       EventEmitter
	dialogs       DialogProvider

	Library     *LibraryService
	Session     *SessionService
	Import      *ImportService
	MetadataSvc *MetadataService
	CoverSvc    *CoverService
	Backup      *BackupService
	Integration *IntegrationService
	Window      *WindowService

	ctxMu         sync.RWMutex
	wailsCtx      context.Context
	bgOnce        sync.Once
	scanMu        sync.Mutex
	scanCancel    context.CancelFunc
	scanSeq       uint64
	instanceLock  io.Closer
	perfStart     time.Time
	mediaMu       sync.RWMutex
	cacheMu       sync.RWMutex
	cacheInUseMu  sync.RWMutex
	cacheInUseSet map[string]bool
	saveFailMu    sync.Mutex
	failedSaves   map[string]failedSessionSave
}

type failedSessionSave struct {
	GameID          string
	DurationSeconds int64
	Err             string
}

// ResolveUserDataDir returns GAL_LAUNCHER_V2_USER_DATA if set, otherwise
// %APPDATA%/gal-launcher-v2 (isolated from legacy electron userData).
func ResolveUserDataDir(override string) (string, error) {
	if trimmed := strings.TrimSpace(override); trimmed != "" {
		return filepath.Abs(trimmed)
	}
	if env := strings.TrimSpace(os.Getenv("GAL_LAUNCHER_V2_USER_DATA")); env != "" {
		return filepath.Abs(env)
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "gal-launcher-v2"), nil
}

// NewContainer initializes SQLite WAL storage (entering blocked recovery mode rather
// than exiting if library.db is corrupt), media services, and all 8 Wails services.
func NewContainer(cfg Config) (*Container, error) {
	perfStart := time.Now()
	userDataDir, err := ResolveUserDataDir(cfg.UserDataDir)
	if err != nil {
		return nil, err
	}
	libraryRoot := filepath.Join(userDataDir, "library")
	if err := os.MkdirAll(libraryRoot, 0o755); err != nil {
		return nil, err
	}
	instanceLock, err := acquireInstanceLock(userDataDir)
	if err != nil {
		return nil, err
	}
	dbPath := filepath.Join(libraryRoot, "library.db")

	cacheRoot := libraryRoot
	cacheLimitBytes := domain.DefaultCacheLimitBytes

	var blockedErr *domain.DomainError
	repo, openErr := storage.Open(dbPath)
	if openErr != nil {
		blockedErr = libraryOpenError(dbPath, openErr)
	} else if ss, ssErr := repo.GetStorageSettings(context.Background()); ssErr == nil {
		if strings.TrimSpace(ss.CacheRoot) != "" {
			if absCache, absErr := filepath.Abs(ss.CacheRoot); absErr == nil {
				cacheRoot = absCache
			}
		}
		cacheLimitBytes = ss.CacheLimitBytes
	}

	archiver, err := media.NewArchiver(filepath.Join(libraryRoot, "assets"))
	if err != nil {
		if repo != nil {
			_ = repo.Close()
		}
		_ = instanceLock.Close()
		return nil, err
	}
	thumbs, err := media.NewThumbnailCache(filepath.Join(cacheRoot, "thumbnails"), cacheLimitBytes)
	if err != nil {
		if repo != nil {
			_ = repo.Close()
		}
		_ = instanceLock.Close()
		return nil, err
	}

	c := &Container{
		cfg:           cfg,
		userDataDir:   userDataDir,
		libraryRoot:   libraryRoot,
		dbPath:        dbPath,
		cacheRoot:     cacheRoot,
		Repo:          repo,
		blockedErr:    blockedErr,
		Archiver:      archiver,
		Thumbs:        thumbs,
		instanceLock:  instanceLock,
		perfStart:     perfStart,
		cacheInUseSet: make(map[string]bool),
		failedSaves:   make(map[string]failedSessionSave),
	}

	if cfg.Emitter != nil {
		c.emitter = cfg.Emitter
	} else {
		c.emitter = wailsEmitter{getCtx: c.wailsContext}
	}
	if cfg.Dialogs != nil {
		c.dialogs = cfg.Dialogs
	} else {
		c.dialogs = &wailsDialogProvider{getCtx: c.wailsContext}
	}

	c.MediaHandler = media.NewHandler(media.HandlerConfig{
		ThumbCache: thumbs,
		Archiver:   archiver,
		Next:       cfg.NextAssetHandler,
	})

	if err := c.initSubsystems(cfg, cacheLimitBytes); err != nil {
		if repo != nil {
			_ = repo.Close()
		}
		_ = instanceLock.Close()
		return nil, err
	}

	c.Library = &LibraryService{c: c}
	c.Session = &SessionService{c: c}
	c.Import = &ImportService{c: c}
	c.MetadataSvc = &MetadataService{c: c}
	c.CoverSvc = &CoverService{c: c}
	c.CoverCache.SharedCleanup = c.CoverSvc.afterCacheWrite
	thumbs.SetSharedCleanup(c.CoverSvc.afterCacheWrite)
	c.Backup = &BackupService{c: c}
	c.Integration = &IntegrationService{c: c}
	c.Window = &WindowService{c: c}

	if c.Repo != nil && c.blockedErr == nil && c.MetadataSvc != nil {
		_ = c.MetadataSvc.EnsureTranslatorConfigured()
	}

	c.RecordPerfMark("container-ready")
	return c, nil
}

func (c *Container) wailsContext() context.Context {
	c.ctxMu.RLock()
	ctx := c.wailsCtx
	c.ctxMu.RUnlock()
	return ctx
}

// Context returns the active Wails runtime context, or context.Background() in headless/test runs.
func (c *Container) Context() context.Context {
	if ctx := c.wailsContext(); ctx != nil {
		return ctx
	}
	return context.Background()
}

func (c *Container) requireRepo() (*storage.Repository, *domain.DomainError) {
	c.repoMu.RLock()
	defer c.repoMu.RUnlock()
	if c.blockedErr != nil {
		return nil, c.blockedErr
	}
	if c.Repo == nil {
		return nil, domain.NewError(domain.ErrLibraryUnreadable, "游戏库尚未就绪")
	}
	return c.Repo, nil
}

// Startup is invoked by Wails when the application host starts.
func (c *Container) Startup(ctx context.Context) {
	c.ctxMu.Lock()
	c.wailsCtx = ctx
	c.ctxMu.Unlock()
	c.RecordPerfMark("app-startup")

	wailsruntime.OnFileDrop(ctx, func(x, y int, paths []string) {
		if len(paths) == 0 {
			return
		}
		c.emitter.Emit("native:fileDrop", map[string]any{
			"x":     x,
			"y":     y,
			"paths": paths,
		})
	})

	if repo, bErr := c.requireRepo(); bErr == nil {
		if prefs, err := repo.GetMachinePreferences(ctx); err == nil && prefs.StartFullscreen {
			wailsruntime.WindowFullscreen(ctx)
			c.emitter.Emit("window:fullscreenChanged", true)
		}
	}
}

// DomReady is invoked by Wails once the initial DOM is loaded.
func (c *Container) DomReady(_ context.Context) {
	c.RecordPerfMark("dom-ready")
	c.TriggerStartupBackgroundTasks()
}

// TriggerStartupBackgroundTasks runs install-status checks, session recovery, and
// pending metadata queue recovery asynchronously off the cold-start critical path.
func (c *Container) TriggerStartupBackgroundTasks() {
	if c.cfg.SkipStartupAsync {
		return
	}
	c.bgOnce.Do(func() {
		go c.runStartupBackgroundTasks()
	})
}

func (c *Container) runStartupBackgroundTasks() {
	repo, bErr := c.requireRepo()
	if bErr != nil || repo == nil {
		return
	}
	ctx := c.Context()
	games, err := repo.ListGames(ctx)
	if err == nil && len(games) > 0 {
		deps := launcher.StatusDependencies{
			FS:           c.fsAdapter(),
			ReadShortcut: c.shortcutReader(),
		}
		results := launcher.InspectBatchAsync(ctx, games, 4, deps)
		updates := make([]map[string]any, 0, len(results))
		nowStr := time.Now().UTC().Format(time.RFC3339)
		for _, r := range results {
			updates = append(updates, map[string]any{
				"gameId":           r.GameID,
				"status":           r.Status,
				"executableExists": r.Status == "available",
				"checkedAt":        nowStr,
			})
		}
		c.emitter.Emit("library:installStatusBatch", updates)
	}

	if report, recErr := c.Sessions.RecoverSessions(ctx, true); recErr == nil && len(report.RecoveredSessions) > 0 {
		c.emitter.Emit("session:recovered", report.RecoveredSessions)
	}

	if c.MetaQueue != nil {
		summary := c.MetaQueue.Summary()
		if summary.Pending > 0 && !summary.Cancelled {
			c.startMetadataQueueBackground()
		}
	}
}
