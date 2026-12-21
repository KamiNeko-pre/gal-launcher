package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/cover"
)

var reValidAssetName = regexp.MustCompile(`^[a-f0-9]{64}\.(?:jpg|jpeg|png|webp|gif|bmp)$`)

type cacheEntry struct {
	Key        string                   `json:"key"`
	UpdatedAt  time.Time                `json:"updatedAt"`
	Candidates []cover.GatewayCandidate `json:"candidates"`
}

// assetCacheStore persists cover search JSON indexes and immutable SHA256 image assets on disk.
type assetCacheStore struct {
	mu               sync.RWMutex
	rootDir          string
	indexDir         string
	assetsDir        string
	cacheTTL         time.Duration
	negativeCacheTTL time.Duration
}

func newAssetCacheStore(rootDir string, cacheTTL, negativeTTL time.Duration) (*assetCacheStore, error) {
	indexDir := filepath.Join(rootDir, "index")
	assetsDir := filepath.Join(rootDir, "assets")
	if err := os.MkdirAll(indexDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		return nil, err
	}
	return &assetCacheStore{
		rootDir:          rootDir,
		indexDir:         indexDir,
		assetsDir:        assetsDir,
		cacheTTL:         cacheTTL,
		negativeCacheTTL: negativeTTL,
	}, nil
}

func (s *assetCacheStore) indexPath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(s.indexDir, hex.EncodeToString(sum[:])+".json")
}

func (s *assetCacheStore) Read(key string, now time.Time) (*cacheEntry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	raw, err := os.ReadFile(s.indexPath(key))
	if err != nil {
		return nil, false
	}
	var entry cacheEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, false
	}
	ttl := s.cacheTTL
	if len(entry.Candidates) == 0 {
		ttl = s.negativeCacheTTL
	}
	age := now.Sub(entry.UpdatedAt)
	if age < 0 || age > ttl {
		return nil, false
	}
	return &entry, true
}

func (s *assetCacheStore) Write(entry cacheEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	dest := s.indexPath(entry.Key)
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

// StoreAssetFile copies a validated image file into immutable content-addressed storage
// and returns the public filename (e.g. "<sha256>.jpg").
func (s *assetCacheStore) StoreAssetFile(srcPath string) (string, error) {
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return "", err
	}
	ext := detectImageExt(data, srcPath)
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:]) + ext
	dest := filepath.Join(s.assetsDir, name)

	if info, statErr := os.Stat(dest); statErr == nil && info.Size() > 0 {
		return name, nil
	}
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return name, nil
}

// ResolveAssetPath validates assetName against strict hex+ext allowlist (preventing path traversal)
// and returns its absolute file path if present on disk.
func (s *assetCacheStore) ResolveAssetPath(assetName string) (string, bool) {
	clean := strings.TrimSpace(assetName)
	if !reValidAssetName.MatchString(clean) {
		return "", false
	}
	full := filepath.Join(s.assetsDir, clean)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return "", false
	}
	return full, true
}

func (s *assetCacheStore) Stats() (entries int, assets int) {
	if list, err := os.ReadDir(s.indexDir); err == nil {
		for _, item := range list {
			if !item.IsDir() && strings.HasSuffix(item.Name(), ".json") {
				entries++
			}
		}
	}
	if list, err := os.ReadDir(s.assetsDir); err == nil {
		for _, item := range list {
			if !item.IsDir() && reValidAssetName.MatchString(item.Name()) {
				assets++
			}
		}
	}
	return entries, assets
}

func detectImageExt(data []byte, origPath string) string {
	ct := http.DetectContentType(data)
	switch {
	case strings.Contains(ct, "png"):
		return ".png"
	case strings.Contains(ct, "webp"):
		return ".webp"
	case strings.Contains(ct, "gif"):
		return ".gif"
	case strings.Contains(ct, "bmp"):
		return ".bmp"
	case strings.Contains(ct, "jpeg"):
		return ".jpg"
	}
	ext := strings.ToLower(filepath.Ext(origPath))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp":
		return ext
	default:
		return ".jpg"
	}
}

func contentTypeForAsset(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	default:
		return "image/jpeg"
	}
}
