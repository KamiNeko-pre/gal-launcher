package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// DefaultThumbWidth is the plan-specified target width for shelf/catalog cards (§2.2, §3).
	DefaultThumbWidth = 480
	// DefaultHeroWidth is the plan-specified target width for selected game hero artwork (§2.2, §3).
	DefaultHeroWidth = 1600
	// DefaultJPEGQuality balances visual fidelity and disk footprint for cached thumbnails.
	DefaultJPEGQuality = 88
)

// ThumbnailResult describes the file selected or generated for a resize request.
type ThumbnailResult struct {
	Path        string
	ContentType string
	CacheHit    bool
	IsOriginal  bool
	ETag        string
	ModTime     time.Time
}

// ThumbnailCache generates and disk-caches downscaled thumbnails keyed by
// (sourcePath, mtime, targetWidth). Original source images are never modified.
type ThumbnailCache struct {
	cacheDir      string
	limitBytes    int64
	mu            sync.Mutex
	inflight      map[string]*sync.Mutex
	memCache      map[string]ThumbnailResult
	seenWidths    map[int]struct{}
	scaleSem      chan struct{}
	sharedCleanup func(string) error
}

// NewThumbnailCache initializes a disk-backed thumbnail cache in cacheDir.
func NewThumbnailCache(cacheDir string, limitBytes int64) (*ThumbnailCache, error) {
	if strings.TrimSpace(cacheDir) == "" {
		return nil, domain.NewError(domain.ErrValidation, "缩略图缓存目录不能为空")
	}
	abs, err := filepath.Abs(cacheDir)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "cache-path", "无法解析缓存目录", cacheDir, err)
	}
	if limitBytes < 0 {
		limitBytes = domain.DefaultCacheLimitBytes
	}
	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	return &ThumbnailCache{
		cacheDir:   abs,
		limitBytes: limitBytes,
		inflight:   make(map[string]*sync.Mutex),
		memCache:   make(map[string]ThumbnailResult),
		seenWidths: map[int]struct{}{DefaultThumbWidth: {}, DefaultHeroWidth: {}},
		scaleSem:   make(chan struct{}, workers),
	}, nil
}

// CacheDir returns the resolved disk cache directory.
func (c *ThumbnailCache) CacheDir() string {
	return c.cacheDir
}

// SetLimitBytes updates the cache eviction limit in bytes.
func (c *ThumbnailCache) SetLimitBytes(limitBytes int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if limitBytes >= 0 {
		c.limitBytes = limitBytes
	}
}

// GetOrCreate returns a cached resized image path for (sourcePath, mtime, targetWidth),
// or falls back gracefully to the original file when the image is already small enough
// or in an unsupported/undecodable format.
func (c *ThumbnailCache) GetOrCreate(sourcePath string, targetWidth int) (ThumbnailResult, error) {
	if targetWidth <= 0 {
		targetWidth = DefaultThumbWidth
	}
	c.recordWidth(targetWidth)
	absSrc, err := filepath.Abs(sourcePath)
	if err != nil {
		return ThumbnailResult{}, domain.WrapError(domain.ErrPathInvalid, "path", "无效图片路径", sourcePath, err)
	}
	info, err := os.Stat(absSrc)
	if err != nil {
		return ThumbnailResult{}, domain.WrapError(domain.ErrNotFound, "stat", "找不到图片文件", absSrc, err)
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return ThumbnailResult{}, domain.NewError(domain.ErrPathInvalid, "路径不是常规图片文件")
	}
	if info.Size() == 0 {
		return ThumbnailResult{}, domain.WrapError(domain.ErrValidation, "empty-image", invalidImageMessage, absSrc, nil)
	}

	mtimeNano := info.ModTime().UTC().UnixNano()
	key := cacheKeyFor(absSrc, mtimeNano, targetWidth)
	origCT := contentTypeForExt(filepath.Ext(absSrc))

	// Fast path 1: in-memory decision cache (covers both resized files and small/original images).
	if cached, ok := c.lookupMemCache(key); ok {
		if cached.IsOriginal {
			cached.CacheHit = true
			return cached, nil
		}
		if st, statErr := os.Stat(cached.Path); statErr == nil && st.Mode().IsRegular() && st.Size() > 0 {
			cached.CacheHit = true
			cached.ModTime = st.ModTime()
			return cached, nil
		}
		c.deleteMemCache(key)
	}

	// Fast path 2: check existing cached .jpg or .png on disk before decoding source.
	if hit, ok := c.lookupDiskCache(key); ok {
		c.storeMemCache(key, hit)
		return hit, nil
	}

	lock := c.keyMutex(key)
	lock.Lock()
	defer lock.Unlock()

	// Re-check after acquiring per-key lock.
	if cached, ok := c.lookupMemCache(key); ok {
		if cached.IsOriginal {
			cached.CacheHit = true
			return cached, nil
		}
		if st, statErr := os.Stat(cached.Path); statErr == nil && st.Mode().IsRegular() && st.Size() > 0 {
			cached.CacheHit = true
			cached.ModTime = st.ModTime()
			return cached, nil
		}
		c.deleteMemCache(key)
	}
	if hit, ok := c.lookupDiskCache(key); ok {
		c.storeMemCache(key, hit)
		return hit, nil
	}

	// Header-only dimension check: skip reading/decoding full pixels when the source
	// image is already <= targetWidth (e.g., 1280x720 or 1600x900 hero assets).
	if cfg, cfgErr := readImageConfig(absSrc); cfgErr == nil {
		if cfg.Width <= 0 || cfg.Height <= 0 {
			return ThumbnailResult{}, domain.WrapError(domain.ErrValidation, "invalid-image", invalidImageMessage, absSrc, nil)
		}
		if cfg.Width <= targetWidth {
			orig := ThumbnailResult{
				Path:        absSrc,
				ContentType: origCT,
				IsOriginal:  true,
				ETag:        `"` + key + `-orig"`,
				ModTime:     info.ModTime(),
			}
			c.storeMemCache(key, orig)
			return orig, nil
		}
	} else {
		// Validate magic bytes so valid container formats without Go decoders (.avif/.ico)
		// safely serve the original file, while corrupt/non-image files return ErrValidation.
		detExt, detCT, vErr := ValidateImageFile(absSrc)
		if vErr != nil {
			return ThumbnailResult{}, vErr
		}
		if detExt == ".avif" || detExt == ".ico" {
			orig := ThumbnailResult{
				Path:        absSrc,
				ContentType: detCT,
				IsOriginal:  true,
				ETag:        `"` + key + `-orig"`,
				ModTime:     info.ModTime(),
			}
			c.storeMemCache(key, orig)
			return orig, nil
		}
		return ThumbnailResult{}, domain.WrapError(domain.ErrValidation, "invalid-image", invalidImageMessage, absSrc, cfgErr)
	}

	c.scaleSem <- struct{}{}
	defer func() { <-c.scaleSem }()

	raw, err := os.ReadFile(absSrc)
	if err != nil {
		return ThumbnailResult{}, domain.WrapError(domain.ErrIO, "read-image", "读取图片失败", absSrc, err)
	}

	img, format, decErr := image.Decode(bytes.NewReader(raw))
	if decErr != nil {
		detExt, detCT, vErr := ValidateImageBytes(raw)
		if vErr == nil && (detExt == ".avif" || detExt == ".ico") {
			orig := ThumbnailResult{
				Path:        absSrc,
				ContentType: detCT,
				IsOriginal:  true,
				ETag:        `"` + key + `-orig"`,
				ModTime:     info.ModTime(),
			}
			c.storeMemCache(key, orig)
			return orig, nil
		}
		return ThumbnailResult{}, domain.WrapError(domain.ErrValidation, "decode-image", invalidImageMessage, absSrc, decErr)
	}

	bounds := img.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return ThumbnailResult{}, domain.WrapError(domain.ErrValidation, "invalid-image", invalidImageMessage, absSrc, nil)
	}
	if srcW <= targetWidth {
		// Never upscale small images; serve original directly.
		orig := ThumbnailResult{
			Path:        absSrc,
			ContentType: origCT,
			IsOriginal:  true,
			ETag:        `"` + key + `-orig"`,
			ModTime:     info.ModTime(),
		}
		c.storeMemCache(key, orig)
		return orig, nil
	}

	dstW := targetWidth
	dstH := int(float64(srcH) * (float64(dstW) / float64(srcW)))
	if dstH < 1 {
		dstH = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.BiLinear.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)

	usePNG := (format == "png" || format == "webp" || format == "gif") && hasAlpha(dst)
	var outBuf bytes.Buffer
	outExt := ".jpg"
	outCT := "image/jpeg"
	if usePNG {
		outExt = ".png"
		outCT = "image/png"
		if err := png.Encode(&outBuf, dst); err != nil {
			return ThumbnailResult{
				Path:        absSrc,
				ContentType: origCT,
				IsOriginal:  true,
				ETag:        `"` + key + `-orig"`,
				ModTime:     info.ModTime(),
			}, nil
		}
	} else {
		if err := jpeg.Encode(&outBuf, dst, &jpeg.Options{Quality: DefaultJPEGQuality}); err != nil {
			return ThumbnailResult{
				Path:        absSrc,
				ContentType: origCT,
				IsOriginal:  true,
				ETag:        `"` + key + `-orig"`,
				ModTime:     info.ModTime(),
			}, nil
		}
	}

	if err := os.MkdirAll(c.cacheDir, 0o755); err != nil {
		return ThumbnailResult{}, domain.WrapError(domain.ErrIO, "mkdir-cache", "创建缩略图缓存目录失败", c.cacheDir, err)
	}
	dest := filepath.Join(c.cacheDir, key+outExt)
	tmpFile, err := os.CreateTemp(c.cacheDir, key+".*.tmp")
	if err != nil {
		return ThumbnailResult{}, domain.WrapError(domain.ErrIO, "write-cache", "创建缩略图临时文件失败", dest, err)
	}
	tmp := tmpFile.Name()
	_, writeErr := tmpFile.Write(outBuf.Bytes())
	closeErr := tmpFile.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		cause := writeErr
		if cause == nil {
			cause = closeErr
		}
		return ThumbnailResult{}, domain.WrapError(domain.ErrIO, "write-cache", "写入缩略图缓存失败", dest, cause)
	}
	_ = os.Chmod(tmp, 0o644)
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		if st, stErr := os.Stat(dest); stErr == nil && st.Mode().IsRegular() {
			return ThumbnailResult{
				Path:        dest,
				ContentType: outCT,
				CacheHit:    true,
				ETag:        `"` + key + `"`,
				ModTime:     st.ModTime(),
			}, nil
		}
		return ThumbnailResult{}, domain.WrapError(domain.ErrIO, "rename-cache", "保存缩略图缓存失败", dest, err)
	}

	c.enforceLimitIfNeeded(dest)

	fresh := ThumbnailResult{
		Path:        dest,
		ContentType: outCT,
		CacheHit:    false,
		ETag:        `"` + key + `"`,
		ModTime:     time.Now(),
	}
	c.storeMemCache(key, fresh)
	return fresh, nil
}

// Stats returns file count and total bytes currently stored in the thumbnail cache.
func (c *ThumbnailCache) Stats() (domain.CacheDirectoryStats, error) {
	stats := domain.CacheDirectoryStats{
		Name: "thumbnails",
		Path: c.cacheDir,
	}
	entries, err := os.ReadDir(c.cacheDir)
	if err != nil {
		if os.IsNotExist(err) {
			return stats, nil
		}
		return stats, domain.WrapError(domain.ErrIO, "stats", "读取缩略图缓存统计失败", c.cacheDir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		stats.FileCount++
		stats.Bytes += info.Size()
	}
	return stats, nil
}

// CleanToLimit evicts oldest cached thumbnail files until total size <= limitBytes,
// skipping any paths present in inUsePaths.
func (c *ThumbnailCache) CleanToLimit(limitBytes int64, inUsePaths map[string]bool) (domain.CacheCleanupResult, error) {
	if limitBytes < 0 {
		limitBytes = 0
	}
	res := domain.CacheCleanupResult{
		LimitBytes: limitBytes,
		Deleted:    make([]string, 0),
		Skipped:    make([]string, 0),
	}

	entries, err := os.ReadDir(c.cacheDir)
	if err != nil {
		if os.IsNotExist(err) {
			return res, nil
		}
		return res, domain.WrapError(domain.ErrIO, "clean-read", "读取缩略图缓存失败", c.cacheDir, err)
	}

	type cachedFile struct {
		path    string
		size    int64
		modTime time.Time
	}
	var files []cachedFile
	var total int64
	for _, e := range entries {
		full := filepath.Join(c.cacheDir, e.Name())
		info, err := os.Lstat(full)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			res.Skipped = append(res.Skipped, full)
			res.SkipReasons = append(res.SkipReasons, domain.CacheSkipReason{
				Path:   full,
				Reason: "not-regular-file",
			})
			continue
		}
		total += info.Size()
		files = append(files, cachedFile{path: full, size: info.Size(), modTime: info.ModTime()})
	}

	res.BeforeBytes = total
	res.AfterBytes = total
	if total <= limitBytes {
		return res, nil
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})

	for _, f := range files {
		if res.AfterBytes <= limitBytes {
			break
		}
		if inUsePaths[f.path] {
			res.Skipped = append(res.Skipped, f.path)
			res.SkipReasons = append(res.SkipReasons, domain.CacheSkipReason{
				Path:   f.path,
				Reason: "in-use",
			})
			continue
		}
		if err := os.Remove(f.path); err != nil {
			res.Skipped = append(res.Skipped, f.path)
			res.SkipReasons = append(res.SkipReasons, domain.CacheSkipReason{
				Path:    f.path,
				Reason:  "delete-failed",
				Details: err.Error(),
			})
			continue
		}
		res.Deleted = append(res.Deleted, f.path)
		res.AfterBytes -= f.size
	}
	if len(res.Deleted) > 0 {
		c.evictMemPaths(res.Deleted)
	}
	return res, nil
}

func (c *ThumbnailCache) lookupMemCache(key string) (ThumbnailResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	res, ok := c.memCache[key]
	return res, ok
}

func (c *ThumbnailCache) storeMemCache(key string, res ThumbnailResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.memCache[key] = res
}

func (c *ThumbnailCache) recordWidth(w int) {
	if w <= 0 {
		return
	}
	c.mu.Lock()
	if c.seenWidths == nil {
		c.seenWidths = make(map[int]struct{})
	}
	c.seenWidths[w] = struct{}{}
	c.mu.Unlock()
}

// CachedPathsForSource resolves the disk thumbnail cache paths (.jpg / .png) corresponding
// to sourcePath across standard and previously requested target widths.
func (c *ThumbnailCache) CachedPathsForSource(sourcePath string, extraWidths ...int) []string {
	trimmed := strings.TrimSpace(sourcePath)
	if trimmed == "" {
		return nil
	}
	absSrc, err := filepath.Abs(trimmed)
	if err != nil {
		return nil
	}
	info, err := os.Stat(absSrc)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return nil
	}
	mtimeNano := info.ModTime().UTC().UnixNano()

	widthSet := map[int]struct{}{
		DefaultThumbWidth: {},
		DefaultHeroWidth:  {},
	}
	for _, w := range extraWidths {
		if w > 0 {
			widthSet[w] = struct{}{}
		}
	}
	c.mu.Lock()
	for w := range c.seenWidths {
		if w > 0 {
			widthSet[w] = struct{}{}
		}
	}
	c.mu.Unlock()

	out := make([]string, 0, len(widthSet)*2)
	for w := range widthSet {
		key := cacheKeyFor(absSrc, mtimeNano, w)
		out = append(out,
			filepath.Join(c.cacheDir, key+".jpg"),
			filepath.Join(c.cacheDir, key+".png"),
		)
	}
	return out
}

func (c *ThumbnailCache) deleteMemCache(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.memCache, key)
}

func (c *ThumbnailCache) evictMemPaths(paths []string) {
	removed := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		removed[p] = struct{}{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, v := range c.memCache {
		if _, hit := removed[v.Path]; hit {
			delete(c.memCache, k)
		}
	}
}

func (c *ThumbnailCache) lookupDiskCache(key string) (ThumbnailResult, bool) {
	for _, candidate := range []struct {
		ext string
		ct  string
	}{
		{".jpg", "image/jpeg"},
		{".png", "image/png"},
	} {
		p := filepath.Join(c.cacheDir, key+candidate.ext)
		if st, statErr := os.Stat(p); statErr == nil && st.Mode().IsRegular() && st.Size() > 0 {
			return ThumbnailResult{
				Path:        p,
				ContentType: candidate.ct,
				CacheHit:    true,
				ETag:        `"` + key + `"`,
				ModTime:     st.ModTime(),
			}, true
		}
	}
	return ThumbnailResult{}, false
}

func readImageConfig(absPath string) (image.Config, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return image.Config{}, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	return cfg, err
}

func (c *ThumbnailCache) SetSharedCleanup(fn func(string) error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sharedCleanup = fn
}

func (c *ThumbnailCache) enforceLimitIfNeeded(justWritten string) {
	c.mu.Lock()
	limit, shared := c.limitBytes, c.sharedCleanup
	c.mu.Unlock()
	if shared != nil {
		if limit > 0 {
			_ = shared(justWritten)
		}
		return
	}
	if limit <= 0 {
		return
	}
	stats, err := c.Stats()
	if err != nil || stats.Bytes <= limit {
		return
	}
	_, _ = c.CleanToLimit(limit, map[string]bool{justWritten: true})
}

func (c *ThumbnailCache) keyMutex(key string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m, ok := c.inflight[key]; ok {
		return m
	}
	m := &sync.Mutex{}
	c.inflight[key] = m
	return m
}

func cacheKeyFor(absPath string, mtimeNano int64, width int) string {
	input := fmt.Sprintf("%s|%d|%d", filepath.Clean(absPath), mtimeNano, width)
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])
}

func hasAlpha(img *image.RGBA) bool {
	pix := img.Pix
	for i := 3; i < len(pix); i += 4 {
		if pix[i] != 0xFF {
			return true
		}
	}
	return false
}

func contentTypeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	case ".gif":
		return "image/gif"
	case ".avif":
		return "image/avif"
	case ".ico":
		return "image/x-icon"
	default:
		return "application/octet-stream"
	}
}
