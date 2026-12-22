package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gal-launcher-v2/internal/cover"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/media"
)

// CoverService exposes cover candidate discovery, application, and cache management.
type CoverService struct {
	c            *Container
	cleanupMu    sync.Mutex
	searchMu     sync.Mutex
	searchGen    uint64
	searchCancel context.CancelFunc
}

// ArchiveRemoteCoverFailure describes a single game cover/background URL that failed archival.
type ArchiveRemoteCoverFailure struct {
	GameID    string `json:"gameId,omitempty"`
	GameTitle string `json:"gameTitle,omitempty"`
	Field     string `json:"field,omitempty"` // "cover" | "background"
	URL       string `json:"url"`
	Reason    string `json:"reason"`
}

// ArchiveRemoteCoversResult summarizes a batch archival of remote cover/background URLs.
type ArchiveRemoteCoversResult struct {
	Archived     int                         `json:"archived"`
	Failed       int                         `json:"failed"`
	UpdatedGames int                         `json:"updatedGames"`
	Failures     []ArchiveRemoteCoverFailure `json:"failures,omitempty"`
}

func formatFailureReason(err error) string {
	if err == nil {
		return "未知错误"
	}
	var de *domain.DomainError
	if errors.As(err, &de) && de != nil && strings.TrimSpace(de.Message) != "" {
		return de.Message
	}
	return err.Error()
}

func isRemoteHTTPURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// ArchiveRemoteCovers downloads all remote http(s) CoverPath/BackgroundPath URLs in the library
// into local SHA256-archived assets and updates games with PatchModeSystem (preserving manualFields).
func (s *CoverService) ArchiveRemoteCovers() (ArchiveRemoteCoversResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return ArchiveRemoteCoversResult{}, bErr
	}
	ctx := s.c.Context()
	games, err := repo.ListGames(ctx)
	if err != nil {
		return ArchiveRemoteCoversResult{}, err
	}

	libSvc := &LibraryService{c: s.c}
	// Collect unique remote URLs first and download them concurrently with a bounded worker pool.
	uniqueURLs := make([]string, 0)
	seenURL := make(map[string]struct{})
	addURL := func(raw string) {
		u := strings.TrimSpace(raw)
		if !isRemoteHTTPURL(u) {
			return
		}
		if _, dup := seenURL[u]; dup {
			return
		}
		seenURL[u] = struct{}{}
		uniqueURLs = append(uniqueURLs, u)
	}
	for _, g := range games {
		addURL(g.CoverPath)
		addURL(g.BackgroundPath)
	}

	resolved := make(map[string]string, len(uniqueURLs))
	failedReasons := make(map[string]string)
	var result ArchiveRemoteCoversResult
	if len(uniqueURLs) > 0 {
		workers := 6
		if workers > len(uniqueURLs) {
			workers = len(uniqueURLs)
		}
		jobs := make(chan string, len(uniqueURLs))
		for _, u := range uniqueURLs {
			jobs <- u
		}
		close(jobs)

		var mu sync.Mutex
		var wg sync.WaitGroup
		wg.Add(workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer wg.Done()
				for u := range jobs {
					if ctx.Err() != nil {
						return
					}
					local, aErr := libSvc.archiveRemoteImage(ctx, u)
					mu.Lock()
					if aErr == nil {
						resolved[u] = local
						result.Archived++
					} else {
						failedReasons[u] = formatFailureReason(aErr)
						result.Failed++
					}
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
	}

	for _, g := range games {
		if ctx.Err() != nil {
			break
		}
		var patch domain.GamePatch
		changed := false
		coverURL := strings.TrimSpace(g.CoverPath)
		if local, ok := resolved[coverURL]; ok {
			p := local
			patch.CoverPath = &p
			changed = true
		} else if reason, failed := failedReasons[coverURL]; failed {
			result.Failures = append(result.Failures, ArchiveRemoteCoverFailure{
				GameID:    g.ID,
				GameTitle: g.Title,
				Field:     "cover",
				URL:       coverURL,
				Reason:    reason,
			})
		}
		bgURL := strings.TrimSpace(g.BackgroundPath)
		if local, ok := resolved[bgURL]; ok {
			p := local
			patch.BackgroundPath = &p
			changed = true
		} else if reason, failed := failedReasons[bgURL]; failed {
			result.Failures = append(result.Failures, ArchiveRemoteCoverFailure{
				GameID:    g.ID,
				GameTitle: g.Title,
				Field:     "background",
				URL:       bgURL,
				Reason:    reason,
			})
		}
		if !changed {
			continue
		}
		patch.Mode = domain.PatchModeSystem
		if _, err := repo.PatchGame(ctx, g.ID, patch); err != nil {
			return result, err
		}
		result.UpdatedGames++
	}
	return result, nil
}

// FindCoverCandidates finds cover artwork honoring provider image toggles and cache TTL.
// Re-triggering cancels any older in-flight search so stale requests do not pile up.
func (s *CoverService) FindCoverCandidates(gameId string, forceRefresh bool) ([]domain.CoverCandidate, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	baseCtx := s.c.Context()
	game, err := repo.GetGame(baseCtx, gameId)
	if err != nil {
		return nil, err
	}
	prefs, err := repo.GetMachinePreferences(baseCtx)
	if err != nil {
		return nil, err
	}

	s.searchMu.Lock()
	if s.searchCancel != nil {
		s.searchCancel()
	}
	s.searchGen++
	gen := s.searchGen
	searchCtx, cancel := context.WithCancel(baseCtx)
	s.searchCancel = cancel
	s.searchMu.Unlock()

	defer func() {
		cancel()
		s.searchMu.Lock()
		if s.searchGen == gen {
			s.searchCancel = nil
		}
		s.searchMu.Unlock()
	}()

	candidates, diag, err := s.c.Cover.FindCandidatesWithDiagnostics(searchCtx, game, prefs.MetadataProviders, cover.SearchOptions{
		ForceRefresh: forceRefresh,
	})
	if !errors.Is(err, context.Canceled) {
		if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrCancelled {
			s.c.emitter.Emit("cover:searchDiagnostics", diag)
		}
	}
	return candidates, err
}

// CancelCoverSearch aborts any active FindCoverCandidates request immediately.
func (s *CoverService) CancelCoverSearch() {
	s.searchMu.Lock()
	cancel := s.searchCancel
	s.searchCancel = nil
	s.searchMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// TestCoverGateway verifies connectivity and enabled capabilities on a self-hosted cover gateway.
func (s *CoverService) TestCoverGateway(rawURL, token string) (domain.GatewayHealthStatus, error) {
	if token == configuredSecret {
		repo, blocked := s.c.requireRepo()
		if blocked != nil {
			return domain.GatewayHealthStatus{}, blocked
		}
		prefs, err := repo.GetMachinePreferencesStrict(s.c.Context())
		if err != nil {
			return domain.GatewayHealthStatus{}, err
		}
		if endpointKey(rawURL) != endpointKey(prefs.MetadataProviders.CoverGatewayURL) {
			return domain.GatewayHealthStatus{}, domain.NewError(domain.ErrValidation, "网关地址已更改，请重新填写该地址的令牌，或清空令牌后匿名测试。")
		}
		token = prefs.MetadataProviders.CoverGatewayToken
	}
	return cover.ProbeGatewayHealth(s.c.Context(), s.c.Net, rawURL, token)
}

// ApplyCover archives a chosen cover path by SHA256 and patches CoverPath only
// without clobbering the game's BackgroundPath hero artwork.
func (s *CoverService) ApplyCover(gameId, imagePath string) (domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Game{}, bErr
	}
	trimmed := strings.TrimSpace(imagePath)
	if trimmed == "" {
		return domain.Game{}, domain.NewError(domain.ErrValidation, "请选择有效的封面图片")
	}
	lower := strings.ToLower(trimmed)
	libSvc := &LibraryService{c: s.c}
	var archived string
	var err error
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		archived, err = libSvc.archiveRemoteImage(s.c.Context(), trimmed)
		if err != nil {
			return domain.Game{}, err
		}
	} else {
		if !strings.HasPrefix(lower, "data:") &&
			!strings.HasPrefix(lower, "blob:") &&
			!strings.HasPrefix(lower, "sha256:") {
			if st, statErr := os.Stat(trimmed); statErr != nil {
				if errors.Is(statErr, os.ErrNotExist) {
					return domain.Game{}, domain.NewError(domain.ErrNotFound, "找不到所选封面图片文件："+trimmed)
				}
				return domain.Game{}, domain.WrapError(domain.ErrIO, "stat-cover", "无法访问所选封面图片", trimmed, statErr)
			} else if st.IsDir() {
				return domain.Game{}, domain.NewError(domain.ErrPathInvalid, "封面路径不能是文件夹："+trimmed)
			}
		}
		archived, err = libSvc.archiveLocalImageIfPresent(trimmed)
		if err != nil {
			return domain.Game{}, err
		}
	}
	return repo.PatchGame(s.c.Context(), gameId, domain.GamePatch{
		Mode:      domain.PatchModeManual,
		CoverPath: &archived,
	})
}

// GetCacheStats returns aggregated cover + thumbnail cache stats plus protected storage usage.
func (s *CoverService) GetCacheStats() (domain.CacheStats, error) {
	s.c.cacheMu.RLock()
	coverCache := s.c.CoverCache
	thumbs := s.c.Thumbs
	s.c.cacheMu.RUnlock()

	stats, err := coverCache.Stats()
	if err != nil {
		return domain.CacheStats{}, err
	}
	if thumbs != nil {
		thumbStats, tErr := thumbs.Stats()
		if tErr != nil {
			return domain.CacheStats{}, tErr
		}
		stats.Directories = append(stats.Directories, thumbStats)
		stats.TotalFiles += thumbStats.FileCount
		stats.TotalBytes += thumbStats.Bytes
	}
	stats.ProtectedStorage = s.protectedStorageStats()
	return stats, nil
}

// SetCacheLimit persists the cache eviction limit and enforces it if exceeded.
func (s *CoverService) SetCacheLimit(limitBytes int64) (domain.CacheStats, error) {
	if limitBytes < 0 {
		return domain.CacheStats{}, domain.NewError(domain.ErrValidation, "缓存上限不能为负数")
	}
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.CacheStats{}, bErr
	}
	ctx := s.c.Context()
	settings, err := repo.GetStorageSettings(ctx)
	if err != nil {
		return domain.CacheStats{}, err
	}
	settings.CacheLimitBytes = limitBytes
	if _, err := repo.SaveStorageSettings(ctx, settings); err != nil {
		return domain.CacheStats{}, err
	}

	s.c.cacheMu.Lock()
	s.c.CoverCache.SetLimitBytes(limitBytes)
	thumbs := s.c.Thumbs
	if thumbs != nil {
		thumbs.SetLimitBytes(limitBytes)
	}
	s.c.cacheMu.Unlock()

	if _, err := s.CleanCache(limitBytes); err != nil {
		return domain.CacheStats{}, err
	}
	return s.GetCacheStats()
}

// CleanCache evicts oldest non-in-use cover and thumbnail cache files down to limitBytes.
func (s *CoverService) CleanCache(limitBytes int64) (domain.CacheCleanupResult, error) {
	return s.cleanShared(limitBytes, "", false)
}

func (s *CoverService) afterCacheWrite(justWritten string) error {
	_, err := s.cleanShared(0, justWritten, true)
	return err
}

func (s *CoverService) cleanShared(limit int64, justWritten string, automatic bool) (domain.CacheCleanupResult, error) {
	s.cleanupMu.Lock()
	defer s.cleanupMu.Unlock()
	s.c.cacheMu.RLock()
	defer s.c.cacheMu.RUnlock()
	cc, tc := s.c.CoverCache, s.c.Thumbs
	cs, err := cc.Stats()
	if err != nil {
		return domain.CacheCleanupResult{}, err
	}
	if automatic {
		limit = cs.LimitBytes
	}
	if limit < 0 {
		return domain.CacheCleanupResult{}, domain.NewError(domain.ErrValidation, "cache limit must be non-negative")
	}
	result := domain.CacheCleanupResult{LimitBytes: limit, BeforeBytes: cs.TotalBytes, Deleted: []string{}, Skipped: []string{}}
	var ts domain.CacheDirectoryStats
	if tc != nil {
		ts, err = tc.Stats()
		if err != nil {
			return result, err
		}
		result.BeforeBytes += ts.Bytes
	}
	result.AfterBytes = result.BeforeBytes
	if result.BeforeBytes <= limit || automatic && limit == 0 {
		return result, nil
	}
	if err := s.refreshCacheInUseSet(); err != nil {
		return result, err
	}
	merge := func(r domain.CacheCleanupResult) {
		result.AfterBytes -= r.BeforeBytes - r.AfterBytes
		result.Deleted = append(result.Deleted, r.Deleted...)
		result.Skipped = append(result.Skipped, r.Skipped...)
		result.SkipReasons = append(result.SkipReasons, r.SkipReasons...)
	}
	// Discard regenerable thumbnails first. Protected thumbnails still count when
	// deciding how much space the cover cache may keep.
	thumbRemaining := ts.Bytes
	if tc != nil {
		keep := s.thumbnailInUsePaths(tc)
		if justWritten != "" {
			keep[filepath.Clean(justWritten)] = true
		}
		r, e := tc.CleanToLimit(max(int64(0), limit-cs.TotalBytes), keep)
		merge(r)
		if e != nil {
			return result, e
		}
		thumbRemaining = r.AfterBytes
	}
	r, e := cc.CleanToLimitKeeping(max(int64(0), limit-thumbRemaining), justWritten)
	merge(r)
	if e != nil {
		return result, e
	}
	if result.AfterBytes > result.LimitBytes {
		deleteFailures := 0
		for _, sr := range result.SkipReasons {
			if sr.Reason == "delete-failed" {
				deleteFailures++
			}
		}
		if deleteFailures > 0 {
			return result, domain.WrapError(
				domain.ErrIO,
				"cache_cleanup_incomplete",
				fmt.Sprintf("缓存清理未完成：%d 个文件删除失败，当前仍超出上限", deleteFailures),
				"",
				nil,
			)
		}
	}
	return result, nil
}

// PickCacheFolder opens a directory picker for relocating cache storage.
func (s *CoverService) PickCacheFolder() (*string, error) {
	s.c.cacheMu.RLock()
	root := s.c.cacheRoot
	s.c.cacheMu.RUnlock()

	selected, err := s.c.dialogs.OpenDirectory("选择缓存目录", root)
	if err != nil || strings.TrimSpace(selected) == "" {
		return nil, err
	}
	return &selected, nil
}

// MigrateCache updates storage settings to use targetRoot for cover & thumbnail caches.
func (s *CoverService) MigrateCache(targetRoot string) (domain.CacheStats, error) {
	trimmed := strings.TrimSpace(targetRoot)
	if trimmed == "" {
		return domain.CacheStats{}, domain.NewError(domain.ErrValidation, "目标缓存目录不能为空")
	}
	absTarget, err := filepath.Abs(trimmed)
	if err != nil {
		return domain.CacheStats{}, domain.WrapError(domain.ErrPathInvalid, "cache-root", "无效缓存路径", trimmed, err)
	}

	s.cleanupMu.Lock()
	defer s.cleanupMu.Unlock()

	if st, statErr := os.Stat(absTarget); statErr == nil && !st.IsDir() {
		return domain.CacheStats{}, domain.NewError(domain.ErrPathInvalid, "目标缓存路径不是文件夹："+absTarget)
	}
	if err := os.MkdirAll(absTarget, 0o755); err != nil {
		return domain.CacheStats{}, domain.WrapError(domain.ErrIO, "mkdir-cache", "创建目标缓存目录失败", absTarget, err)
	}
	if err := verifyDirWritable(absTarget); err != nil {
		return domain.CacheStats{}, domain.WrapError(domain.ErrIO, "cache-not-writable", "目标缓存目录不可写", absTarget, err)
	}
	thumbDir := filepath.Join(absTarget, "thumbnails")
	if err := os.MkdirAll(thumbDir, 0o755); err != nil {
		return domain.CacheStats{}, domain.WrapError(domain.ErrIO, "mkdir-thumb-cache", "创建目标缩略图缓存目录失败", thumbDir, err)
	}
	if err := verifyDirWritable(thumbDir); err != nil {
		return domain.CacheStats{}, domain.WrapError(domain.ErrIO, "thumb-cache-not-writable", "目标缩略图缓存目录不可写", thumbDir, err)
	}

	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.CacheStats{}, bErr
	}
	ctx := s.c.Context()
	settings, err := repo.GetStorageSettings(ctx)
	if err != nil {
		return domain.CacheStats{}, err
	}

	newThumbs, tErr := media.NewThumbnailCache(thumbDir, settings.CacheLimitBytes)
	if tErr != nil {
		return domain.CacheStats{}, tErr
	}
	newThumbs.SetSharedCleanup(s.afterCacheWrite)

	settings.CacheRoot = absTarget
	if _, err := repo.SaveStorageSettings(ctx, settings); err != nil {
		return domain.CacheStats{}, err
	}

	s.c.cacheMu.Lock()
	s.c.cacheRoot = absTarget
	s.c.CoverCache.Root = absTarget
	s.c.Thumbs = newThumbs
	s.c.cacheMu.Unlock()

	s.c.mediaMu.Lock()
	s.c.MediaHandler = media.NewHandler(media.HandlerConfig{
		ThumbCache: newThumbs,
		Archiver:   s.c.Archiver,
		Next:       s.c.cfg.NextAssetHandler,
	})
	s.c.mediaMu.Unlock()

	return s.GetCacheStats()
}

func verifyDirWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".gal-write-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	closeErr := f.Close()
	rmErr := os.Remove(name)
	if closeErr != nil {
		return closeErr
	}
	return rmErr
}

func (s *CoverService) thumbnailInUsePaths(thumbs *media.ThumbnailCache) map[string]bool {
	s.c.cacheInUseMu.RLock()
	sources := make([]string, 0, len(s.c.cacheInUseSet))
	for k, v := range s.c.cacheInUseSet {
		if v {
			sources = append(sources, k)
		}
	}
	s.c.cacheInUseMu.RUnlock()

	inUse := make(map[string]bool, len(sources)*4)
	for _, src := range sources {
		inUse[src] = true
		resolved := src
		if s.c.Archiver != nil {
			if _, statErr := os.Stat(resolved); statErr != nil {
				trimmed := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(src)), "sha256:")
				ext := filepath.Ext(trimmed)
				hash := strings.TrimSuffix(trimmed, ext)
				if len(hash) == 64 {
					if archPath, ok := s.c.Archiver.ResolveHash(hash, ext); ok {
						resolved = archPath
					}
				}
			}
		}
		for _, thumbPath := range thumbs.CachedPathsForSource(resolved, media.DefaultThumbWidth, media.DefaultHeroWidth) {
			inUse[filepath.Clean(thumbPath)] = true
		}
	}
	return inUse
}

func (s *CoverService) refreshCacheInUseSet() error {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return bErr
	}
	games, err := repo.ListGames(s.c.Context())
	if err != nil {
		return err
	}
	next := make(map[string]bool, len(games)*2)
	for _, g := range games {
		if g.CoverPath != "" {
			next[filepath.Clean(g.CoverPath)] = true
		}
		if g.BackgroundPath != "" {
			next[filepath.Clean(g.BackgroundPath)] = true
		}
	}
	s.c.cacheInUseMu.Lock()
	s.c.cacheInUseSet = next
	s.c.cacheInUseMu.Unlock()
	return nil
}

func (s *CoverService) protectedStorageStats() *domain.ProtectedStorageStats {
	stats := &domain.ProtectedStorageStats{}
	cacheNames := map[string]bool{
		"cover-candidate-cache": true,
		"cover-candidates":      true,
		"thumbnails":            true,
	}
	_ = filepath.WalkDir(s.c.libraryRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if filepath.Dir(p) == s.c.libraryRoot && cacheNames[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if info, sErr := d.Info(); sErr == nil && info.Mode().IsRegular() {
			stats.FileCount++
			stats.Bytes += info.Size()
		}
		return nil
	})
	return stats
}
