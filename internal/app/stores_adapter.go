package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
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
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
	"gal-launcher-v2/internal/session"
	"gal-launcher-v2/internal/storage"
	"gal-launcher-v2/internal/updater"
	"gal-launcher-v2/internal/win32"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (c *Container) initSubsystems(cfg Config, cacheLimitBytes int64) error {
	netCli := cfg.NetClient
	if netCli == nil {
		netCli = netclient.NewClient(netclient.Config{
			Version:             cfg.Version,
			ProxyResolver:       win32ProxyAdapter{inner: win32.NewWinHTTPProxyResolver()},
			EnvFallbackResolver: envProxyAdapter{},
		})
	}
	c.Net = netCli

	if cfg.MetadataService != nil {
		c.Metadata = cfg.MetadataService
	} else {
		c.Metadata = &metadata.Service{
			VNDB:        &metadata.VNDBClient{Client: netCli},
			YmGal:       &metadata.YmGalClient{Client: netCli},
			Bangumi:     &metadata.BangumiClient{Client: netCli},
			Steam:       &metadata.SteamClient{Client: netCli},
			DLsite:      &metadata.DLsiteClient{Client: netCli},
			GalgameWiki: &metadata.GalgameWikiClient{Client: netCli},
			Translator: &metadata.Translator{
				Primary:  &metadata.GoogleTranslateProvider{Client: netCli},
				Fallback: &metadata.MyMemoryTranslateProvider{Client: netCli},
				Cache:    metadata.NewMemoryTranslationCache(),
			},
		}
	}

	c.CoverCache = &cover.CacheStore{
		Root:       c.cacheRoot,
		LimitBytes: cacheLimitBytes,
		IsInUse:    c.isCachePathInUse,
	}
	if cfg.CoverSources != nil {
		c.Cover = cfg.CoverSources
	} else {
		steamCover := &cover.SteamCoverSource{Client: netCli}
		c.Cover = &cover.Orchestrator{
			Client:      netCli,
			Cache:       c.CoverCache,
			Gateway:     &cover.GatewayCoverSource{Client: netCli},
			Steam:       steamCover,
			SteamGridDB: &cover.SteamGridDBCoverSource{Client: netCli},
			IGDB:        &cover.IGDBCoverSource{Client: netCli},
			CnGal:       &cover.CnGalCoverSource{Client: netCli},
			YmGal:       &cover.YmGalCoverSource{Client: netCli, YmGal: c.Metadata.YmGal, Steam: steamCover},
			VNDB:        &cover.VNDBCoverSource{Client: netCli, VNDB: c.Metadata.VNDB, Steam: steamCover},
			Bangumi:     &cover.BangumiCoverSource{Bangumi: c.Metadata.Bangumi},
			Community:   &cover.CommunityCoverSource{Client: netCli, VNDB: c.Metadata.VNDB, DLsite: c.Metadata.DLsite},
			WebSearch:   &cover.WebSearchCoverSource{Client: netCli},
		}
	}

	if cfg.MagpieBridge != nil {
		c.MagpieBridge = cfg.MagpieBridge
	} else {
		c.MagpieBridge = integration.NewWin32MagpieBridge()
	}

	toolHTTPDoer := cfg.HTTPDoer
	if toolHTTPDoer == nil {
		toolHTTPDoer = newToolHTTPDoer(
			netCli.UserAgent(),
			win32ProxyAdapter{inner: win32.NewWinHTTPProxyResolver()},
			envProxyAdapter{},
		)
	}
	c.Tools = integration.NewToolManager(integration.ToolManagerConfig{
		RootPath:             filepath.Join(c.userDataDir, "tools"),
		HTTPClient:           toolHTTPDoer,
		PrepareLocaleRuntime: integration.DefaultPrepareLocaleRuntime,
	})

	if cfg.Updater != nil {
		c.Updater = cfg.Updater
	} else {
		c.Updater = updater.NewManager(updater.Config{
			CurrentVersion: cfg.Version,
			UpdatesDir:     filepath.Join(c.userDataDir, "updates"),
			HTTPClient:     toolHTTPDoer,
			OnProgress: func(ev updater.ProgressEvent) {
				c.emitter.Emit("updater:progress", ev)
			},
			HasActiveSessionsFn: func() bool {
				return c.Sessions != nil && len(c.Sessions.ActiveSessions()) > 0
			},
			RequestQuitFn: func() {
				if ctx := c.wailsContext(); ctx != nil {
					wailsruntime.Quit(ctx)
				}
			},
		})
	}

	return c.wireRepoSubsystems(c.Repo)
}

func (c *Container) wireRepoSubsystems(repo *storage.Repository) error {
	var sessionStore session.SessionStore
	var journalStore session.JournalStore
	if repo != nil {
		sessionStore = repo
		journalStore = &sqliteJournalStore{repo: repo}
	}

	mountMgr := iso.NewMountManager(c.cfg.ISOBackend, nil)
	c.Sessions = session.NewManager(session.ManagerConfig{
		Store:    sessionStore,
		Journal:  journalStore,
		Snapshot: c.cfg.SnapshotProvider,
		OnObserved: func(obs domain.SessionObservation) {
			c.emitter.Emit("session:observed", obs)
		},
		OnEnded: func(ev domain.PlaySessionEndedEvent) {
			payload := map[string]any{
				"gameId":           ev.GameID,
				"sessionId":        ev.SessionID,
				"startedAt":        ev.StartedAt,
				"endedAt":          ev.EndedAt,
				"durationSeconds":  ev.DurationSeconds,
				"totalPlaySeconds": ev.TotalPlaySeconds,
				"sessions":         ev.Sessions,
			}
			if r, bErr := c.requireRepo(); bErr != nil {
				c.emitter.Emit("backup:autoFailed", map[string]any{
					"gameId":  ev.GameID,
					"message": "自动备份跳过：无法访问游戏库（" + bErr.Message + "）",
				})
			} else if g, gErr := r.GetGame(context.Background(), ev.GameID); gErr != nil {
				c.emitter.Emit("backup:autoFailed", map[string]any{
					"gameId":  ev.GameID,
					"message": "自动备份跳过：读取游戏信息失败（" + gErr.Error() + "）",
				})
			} else {
				payload["game"] = g
				if len(g.SavePaths) > 0 {
					c.startAutoBackupOnExit(g)
				}
			}
			c.emitter.Emit("session:ended", payload)
		},
		OnSaveFailed: func(gameID, sessionID string, durationSeconds int64, err error) {
			c.recordSaveFailure(gameID, sessionID, durationSeconds, err)
			c.emitter.Emit("session:saveFailed", map[string]any{
				"gameId":          gameID,
				"sessionId":       sessionID,
				"durationSeconds": durationSeconds,
				"error":           err.Error(),
			})
		},
		OnSnapshotWarning: func(sessionID, stage string, err error) {
			gameID := ""
			if c.Sessions != nil {
				for _, obs := range c.Sessions.ActiveSessions() {
					if obs.SessionID == sessionID {
						gameID = obs.GameID
						break
					}
				}
			}
			msg := "游玩时长快照写入异常"
			if strings.TrimSpace(stage) != "" {
				msg += "（" + stage + "）"
			}
			if err != nil {
				msg += "：" + err.Error()
			}
			c.emitter.Emit("session:snapshotWarning", map[string]any{
				"gameId":    gameID,
				"sessionId": sessionID,
				"message":   msg,
			})
		},
		ISOLeaseProof:   mountMgr.LeaseProof,
		RestoreISOLease: mountMgr.RestoreLease,
		OnISORelease: func(leaseID string) {
			if c.ISO != nil {
				res := c.ISO.Release(leaseID)
				c.emitISOReleasePendingIfNeeded(leaseID, res)
			}
		},
		OnISOLeaseRetained: func(leaseID string) {
			if c.ISO != nil {
				c.ISO.RetainUncertain(leaseID)
			}
		},
	})

	c.ISO = iso.NewLifecycleManager(iso.LifecycleConfig{
		Mounts:   mountMgr,
		Sessions: c.Sessions,
		OnPendingUI: func(leaseID, errMsg string) {
			c.emitter.Emit("iso:releasePending", map[string]any{
				"leaseId": leaseID,
				"error":   errMsg,
			})
		},
	})

	if repo == nil {
		c.MetaQueue = nil
		return nil
	}

	qStore := &sqliteQueueStore{repo: repo, container: c}
	q, err := metadata.NewQueue(context.Background(), qStore, func(ctx context.Context, game domain.Game) (domain.BulkMetadataEnrichmentResult, error) {
		prefs, pErr := repo.GetMachinePreferences(ctx)
		if pErr != nil {
			return domain.BulkMetadataEnrichmentResult{}, pErr
		}
		return c.Metadata.EnrichBulk(ctx, game, prefs.MetadataProviders)
	}, metadata.QueueOptions{Concurrency: 2})
	if err != nil {
		return err
	}
	c.MetaQueue = q
	return nil
}

func (c *Container) isCachePathInUse(p string) bool {
	c.cacheInUseMu.RLock()
	defer c.cacheInUseMu.RUnlock()
	return c.cacheInUseSet[filepath.Clean(p)]
}

func (c *Container) recordSaveFailure(gameID, sessionID string, durationSeconds int64, err error) {
	c.saveFailMu.Lock()
	defer c.saveFailMu.Unlock()
	c.failedSaves[sessionID] = failedSessionSave{
		GameID:          gameID,
		DurationSeconds: durationSeconds,
		Err:             err.Error(),
	}
}

func (c *Container) fsAdapter() launcher.FSAdapter {
	if c.cfg.FSAdapter != nil {
		return c.cfg.FSAdapter
	}
	return launcher.OSFS{}
}

func (c *Container) processAdapter() launcher.ProcessAdapter {
	if c.cfg.ProcessAdapter != nil {
		return c.cfg.ProcessAdapter
	}
	return launcher.Win32ProcessAdapter{}
}

func (c *Container) shortcutReader() launcher.ShortcutReader {
	if c.cfg.ShortcutReader != nil {
		return c.cfg.ShortcutReader
	}
	return win32.ParseShortcut
}

func (c *Container) iconExtractor() launcher.IconExtractor {
	if c.cfg.IconExtractor != nil {
		return c.cfg.IconExtractor
	}
	return win32.ExtractIconDataURL
}

func (c *Container) recyclePath(targetDir string) error {
	if c != nil && c.cfg.RecycleFn != nil {
		return c.cfg.RecycleFn(targetDir)
	}
	return win32.MoveToRecycleBin(targetDir)
}

func pickRouteProxyURL(route win32.ProxyRoute, scheme string) (*url.URL, error) {
	if route.Mode == "direct" {
		return nil, nil
	}
	raw := strings.TrimSpace(route.ProxyURL)
	if strings.EqualFold(scheme, "https") && strings.TrimSpace(route.HTTPSProxy) != "" {
		raw = strings.TrimSpace(route.HTTPSProxy)
	} else if strings.EqualFold(scheme, "http") && strings.TrimSpace(route.HTTPProxy) != "" {
		raw = strings.TrimSpace(route.HTTPProxy)
	}
	if raw == "" {
		return nil, nil
	}
	return url.Parse(raw)
}

type win32ProxyAdapter struct {
	inner *win32.WinHTTPProxyResolver
}

func (a win32ProxyAdapter) ResolveProxy(ctx context.Context, target *url.URL) (*url.URL, error) {
	if a.inner == nil || target == nil {
		return nil, nil
	}
	route, err := a.inner.ResolveProxy(ctx, target.String())
	if err != nil {
		return nil, err
	}
	return pickRouteProxyURL(route, target.Scheme)
}

type envProxyAdapter struct{}

func (envProxyAdapter) ResolveProxy(ctx context.Context, target *url.URL) (*url.URL, error) {
	if target == nil {
		return nil, nil
	}
	route, ok, err := win32.EnvironmentProxyRoute(os.Getenv, target.Scheme, target.Hostname())
	if err != nil || !ok {
		return nil, err
	}
	return pickRouteProxyURL(route, target.Scheme)
}

const (
	toolDialTimeout           = 10 * time.Second
	toolTLSHandshakeTimeout   = 10 * time.Second
	toolResponseHeaderTimeout = 15 * time.Second
)

// proxyAwareToolHTTPDoer routes ToolManager downloads through WinHTTP system/PAC proxies
// with direct and environment-proxy fallbacks while leaving streaming response bodies
// free of whole-request timeouts so large tool archives (e.g. LunaTranslator ~67MB) complete.
type proxyAwareToolHTTPDoer struct {
	userAgent    string
	primaryProxy netclient.ProxyResolver
	envProxy     netclient.ProxyResolver
	directClient *http.Client
	mu           sync.Mutex
	proxyClients map[string]*http.Client
}

func newToolHTTPDoer(userAgent string, primaryProxy, envProxy netclient.ProxyResolver) *proxyAwareToolHTTPDoer {
	d := &proxyAwareToolHTTPDoer{
		userAgent:    strings.TrimSpace(userAgent),
		primaryProxy: primaryProxy,
		envProxy:     envProxy,
		proxyClients: make(map[string]*http.Client),
	}
	d.directClient = d.newStreamingClient(nil)
	return d
}

func (d *proxyAwareToolHTTPDoer) newStreamingClient(proxyURL *url.URL) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{
		Timeout:   toolDialTimeout,
		KeepAlive: 30 * time.Second,
	}).DialContext
	tr.TLSHandshakeTimeout = toolTLSHandshakeTimeout
	tr.ResponseHeaderTimeout = toolResponseHeaderTimeout
	if proxyURL != nil {
		fixed := *proxyURL
		tr.Proxy = http.ProxyURL(&fixed)
	} else {
		tr.Proxy = nil
	}
	return &http.Client{Transport: tr}
}

func (d *proxyAwareToolHTTPDoer) clientForProxy(proxyURL *url.URL) *http.Client {
	if proxyURL == nil {
		return d.directClient
	}
	key := proxyURL.String()
	d.mu.Lock()
	defer d.mu.Unlock()
	if existing, ok := d.proxyClients[key]; ok {
		return existing
	}
	created := d.newStreamingClient(proxyURL)
	d.proxyClients[key] = created
	return created
}

func (d *proxyAwareToolHTTPDoer) routeClients(ctx context.Context, target *url.URL) []*http.Client {
	var clients []*http.Client
	var primary *url.URL
	if d.primaryProxy != nil && target != nil {
		if p, err := d.primaryProxy.ResolveProxy(ctx, target); err == nil && p != nil {
			primary = p
			clients = append(clients, d.clientForProxy(p))
		}
	}
	clients = append(clients, d.directClient)
	if d.envProxy != nil && target != nil {
		if ep, err := d.envProxy.ResolveProxy(ctx, target); err == nil && ep != nil {
			if primary == nil || primary.String() != ep.String() {
				clients = append(clients, d.clientForProxy(ep))
			}
		}
	}
	return clients
}

func (d *proxyAwareToolHTTPDoer) Do(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	clients := d.routeClients(ctx, req.URL)
	var lastErr error
	for _, client := range clients {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		attemptReq := req.Clone(ctx)
		if req.GetBody != nil {
			if body, err := req.GetBody(); err == nil {
				attemptReq.Body = body
			}
		}
		if attemptReq.Header.Get("User-Agent") == "" && d.userAgent != "" {
			attemptReq.Header.Set("User-Agent", d.userAgent)
		}
		resp, err := client.Do(attemptReq)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if ctx.Err() != nil || !netclient.IsTransportFailure(err) {
			return nil, err
		}
	}
	return nil, lastErr
}

type sqliteJournalStore struct {
	repo *storage.Repository
}

func (s *sqliteJournalStore) ReadAll() (map[string]session.SessionSnapshot, error) {
	payloads, entries, err := s.repo.LoadJournalPayloads(context.Background())
	if err != nil {
		return nil, err
	}
	out := make(map[string]session.SessionSnapshot, len(entries))
	var damage error
	for _, e := range entries {
		if raw, ok := payloads[e.SessionID]; ok {
			var snap session.SessionSnapshot
			if uErr := json.Unmarshal([]byte(raw), &snap); uErr != nil || snap.SessionID != e.SessionID || snap.GameID != e.GameID {
				damage = domain.WrapError(domain.ErrJournalUnreadable, "journal-snap-corrupt", "游玩日志快照已损坏，已停止修改并保留原数据", "", uErr)
				continue
			}
			out[e.SessionID] = snap
			continue
		}
		out[e.SessionID] = session.LegacySnapshot(e.GameID, e.SessionID, e.StartedAt, e.SnapshotSeconds)
	}
	return out, damage
}

func (s *sqliteJournalStore) Upsert(snap session.SessionSnapshot) error {
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	startedMs := time.Now().UnixMilli()
	if t, tErr := time.Parse(time.RFC3339Nano, snap.StartedAt); tErr == nil {
		startedMs = t.UnixMilli()
	}
	return s.repo.SaveJournalPayload(
		context.Background(),
		snap.SessionID,
		snap.GameID,
		snap.StartedAt,
		startedMs,
		snap.SnapshotSeconds,
		string(raw),
	)
}

func (s *sqliteJournalStore) Remove(sessionID string) error {
	return s.repo.DeletePlaySessionJournal(context.Background(), sessionID)
}

func (s *sqliteJournalStore) PruneExcept(keep map[string]struct{}) error {
	return s.repo.PrunePlaySessionJournal(context.Background(), keep)
}

type sqliteQueueStore struct {
	repo      *storage.Repository
	container *Container
}

func (s *sqliteQueueStore) LoadQueue(ctx context.Context) ([]domain.MetadataQueueTask, bool, error) {
	tasks, _, err := s.repo.ListMetadataTasks(ctx)
	if err != nil {
		return nil, false, err
	}
	cancelled, err := s.repo.GetMetadataQueueCancelled(ctx)
	return tasks, cancelled, err
}

func (s *sqliteQueueStore) SaveTask(ctx context.Context, task domain.MetadataQueueTask) error {
	return s.repo.SaveMetadataTask(ctx, task)
}

func (s *sqliteQueueStore) SetQueueCancelled(ctx context.Context, cancelled bool) error {
	return s.repo.SetMetadataQueueCancelled(ctx, cancelled)
}

func (s *sqliteQueueStore) GetGame(ctx context.Context, gameID string) (domain.Game, error) {
	return s.repo.GetGame(ctx, gameID)
}

func (s *sqliteQueueStore) PatchGame(ctx context.Context, gameID string, patch domain.GamePatch) (domain.Game, error) {
	if s.container != nil {
		lib := &LibraryService{c: s.container}
		if patch.CoverPath != nil {
			archived, err := lib.archiveLocalImageIfPresent(*patch.CoverPath)
			if err != nil {
				return domain.Game{}, err
			}
			patch.CoverPath = &archived
		}
		if patch.BackgroundPath != nil {
			archived, err := lib.archiveLocalImageIfPresent(*patch.BackgroundPath)
			if err != nil {
				return domain.Game{}, err
			}
			patch.BackgroundPath = &archived
		}
	}
	return s.repo.PatchGame(ctx, gameID, patch)
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("id-%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]),
	)
}
