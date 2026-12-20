package discover

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultCacheTTL is the 2-hour TTL for discovery feed snapshots.
const (
	DefaultCacheTTL    = 2 * time.Hour
	cacheSchemaVersion = "v2"
)

type cachedFeedEnvelope struct {
	CachedAt string     `json:"cachedAt"`
	Result   FeedResult `json:"result"`
}

// FileCache persists discovery feed responses as JSON files under <cacheRoot>/discover-cache/.
type FileCache struct {
	mu  sync.RWMutex
	dir string
	ttl time.Duration
	now func() time.Time
}

// NewFileCache creates a FileCache rooted at filepath.Join(cacheRoot, "discover-cache").
func NewFileCache(cacheRoot string, ttl time.Duration, nowFn func() time.Time) *FileCache {
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	dir := filepath.Join(strings.TrimSpace(cacheRoot), "discover-cache")
	return &FileCache{
		dir: dir,
		ttl: ttl,
		now: nowFn,
	}
}

// Dir returns the cache directory path.
func (c *FileCache) Dir() string {
	if c == nil {
		return ""
	}
	return c.dir
}

func cacheKeyHash(req FeedRequest) string {
	norm := fmt.Sprintf("%s|%s|%s|%s|%d",
		cacheSchemaVersion,
		strings.ToLower(strings.TrimSpace(req.Source)),
		strings.ToLower(strings.TrimSpace(req.Mode)),
		strings.ToLower(strings.TrimSpace(req.Query)),
		req.Page,
	)
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

func (c *FileCache) entryPath(req FeedRequest) string {
	return filepath.Join(c.dir, cacheKeyHash(req)+".json")
}

// Get returns a non-expired cached FeedResult if available.
func (c *FileCache) Get(req FeedRequest) (FeedResult, bool) {
	if c == nil || c.dir == "" {
		return FeedResult{}, false
	}
	c.mu.RLock()
	path := c.entryPath(req)
	raw, err := os.ReadFile(path)
	c.mu.RUnlock()
	if err != nil {
		return FeedResult{}, false
	}
	var env cachedFeedEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return FeedResult{}, false
	}
	cachedAt, err := time.Parse(time.RFC3339Nano, env.CachedAt)
	if err != nil {
		return FeedResult{}, false
	}
	if c.now().Sub(cachedAt) >= c.ttl {
		return FeedResult{}, false
	}
	res := env.Result
	res.Cached = true
	return res, true
}

// Put atomically writes a FeedResult snapshot into the cache directory.
func (c *FileCache) Put(req FeedRequest, result FeedResult) error {
	if c == nil || c.dir == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return err
	}
	result.Cached = false
	env := cachedFeedEnvelope{
		CachedAt: c.now().UTC().Format(time.RFC3339Nano),
		Result:   result,
	}
	data, err := json.Marshal(env)
	if err != nil {
		return err
	}
	target := c.entryPath(req)
	tmp, err := os.CreateTemp(c.dir, "discover-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, target)
}
