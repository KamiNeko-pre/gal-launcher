package cover

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
)

const (
	// CoverCacheVersion invalidates incompatible serialized cover candidate caches.
	CoverCacheVersion = 9
	// CoverCacheTTL bounds how long cached remote cover candidates are reused.
	CoverCacheTTL = 30 * time.Minute

	maxCachedCoverCandidates = 24
	coverCodeVersion         = "v2-1"

	cacheDirIndex      = "cover-candidate-cache"
	cacheDirCandidates = "cover-candidates"
)

// CachedPayload stores versioned, timestamped cover candidates for one game.
type CachedPayload struct {
	Version    int                     `json:"version"`
	UpdatedAt  string                  `json:"updatedAt"`
	Candidates []domain.CoverCandidate `json:"candidates"`
}

// FilterCachedCandidates validates version, TTL, and underlying file existence.
func FilterCachedCandidates(
	payload *CachedPayload,
	now time.Time,
	fileExists func(string) bool,
) []domain.CoverCandidate {
	if payload == nil || payload.Version != CoverCacheVersion || len(payload.Candidates) == 0 {
		return nil
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, payload.UpdatedAt)
	if err != nil {
		return nil
	}
	age := now.Sub(updatedAt)
	if age < 0 || age > CoverCacheTTL {
		return nil
	}
	if fileExists == nil {
		fileExists = defaultFileExists
	}

	var out []domain.CoverCandidate
	for _, c := range payload.Candidates {
		if c.Path == "" || !fileExists(c.Path) {
			continue
		}
		out = append(out, c)
		if len(out) >= maxCachedCoverCandidates {
			break
		}
	}
	return out
}

func defaultFileExists(p string) bool {
	info, err := os.Stat(p)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return false
	}
	w, h, err := FileImageDimensions(p)
	return err == nil && w > 0 && h > 0
}

// CacheStore manages versioned cover candidate JSON metadata, downloaded
// candidate images, and bounded LRU/atime cache cleanup under CacheRoot.
type CacheStore struct {
	Root          string
	LimitBytes    int64
	Now           func() time.Time
	IsInUse       func(path string) bool
	SharedCleanup func(string) error
	mu            sync.Mutex
}

func (s *CacheStore) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *CacheStore) cacheKey(game domain.Game) string {
	parts := []string{
		game.ID,
		game.Title,
		game.OriginalTitle,
		game.Developer,
		game.InstallPath,
		game.ExecutablePath,
		coverCodeVersion,
	}
	var nonEmpty []string
	for _, p := range parts {
		if p != "" {
			nonEmpty = append(nonEmpty, p)
		}
	}
	joined := strings.Join(nonEmpty, "|")
	if joined == "" {
		joined = "unknown"
	}
	sum := sha1.Sum([]byte(joined))
	return hex.EncodeToString(sum[:])
}

func (s *CacheStore) indexPath(game domain.Game) string {
	return filepath.Join(s.Root, cacheDirIndex, s.cacheKey(game)+".json")
}

// CandidateImagePath returns the deterministic, traversal-safe local path for a downloaded URL.
func (s *CacheStore) CandidateImagePath(game domain.Game, rawURL, sourcePrefix string) string {
	ext := ".jpg"
	if u, err := url.Parse(rawURL); err == nil {
		e := strings.ToLower(filepath.Ext(u.Path))
		switch e {
		case ".jpg", ".jpeg", ".png", ".webp":
			ext = e
		}
	}
	sum := sha1.Sum([]byte(rawURL))
	hash := hex.EncodeToString(sum[:])[:14]
	gameID := sanitizePathToken(game.ID, "candidate")
	cleanPrefix := sanitizePathToken(sourcePrefix, "src")
	return filepath.Join(s.Root, cacheDirCandidates, gameID+"-"+cleanPrefix+"-"+hash+ext)
}

func sanitizePathToken(raw, fallback string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		default:
			return -1
		}
	}, raw)
	if cleaned == "" {
		cleaned = fallback
	}
	if len(cleaned) > 32 {
		cleaned = cleaned[:32]
	}
	if raw != "" && cleaned != strings.ToLower(raw) {
		sum := sha1.Sum([]byte(raw))
		return cleaned + "-" + hex.EncodeToString(sum[:])[:8]
	}
	return cleaned
}

// ReadCandidates reads and validates cached cover candidates for game.
func (s *CacheStore) ReadCandidates(game domain.Game) []domain.CoverCandidate {
	if s == nil || s.Root == "" {
		return nil
	}
	data, err := os.ReadFile(s.indexPath(game))
	if err != nil {
		return nil
	}
	var payload CachedPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil
	}
	return FilterCachedCandidates(&payload, s.now(), nil)
}

// WriteCandidates persists cover candidates atomically and enforces LimitBytes if > 0.
func (s *CacheStore) WriteCandidates(game domain.Game, candidates []domain.CoverCandidate) (err error) {
	if s == nil || s.Root == "" {
		return nil
	}
	s.mu.Lock()
	defer func() {
		s.mu.Unlock()
		if err == nil && s.SharedCleanup != nil {
			err = s.SharedCleanup("")
		}
	}()

	dir := filepath.Join(s.Root, cacheDirIndex)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	payload := CachedPayload{
		Version:    CoverCacheVersion,
		UpdatedAt:  s.now().UTC().Format(time.RFC3339Nano),
		Candidates: candidates,
	}
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	target := s.indexPath(game)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if s.SharedCleanup == nil && s.LimitBytes > 0 {
		_, err = s.cleanLocked(s.LimitBytes, "")
		return err
	}
	return nil
}

// SaveImageFile writes downloaded image bytes atomically under cover-candidates.
func (s *CacheStore) SaveImageFile(destPath string, data []byte) (err error) {
	if s == nil || s.Root == "" {
		return errors.New("cache root is required")
	}
	s.mu.Lock()
	defer func() {
		s.mu.Unlock()
		if err == nil && s.SharedCleanup != nil {
			err = s.SharedCleanup(destPath)
		}
	}()

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	tmp := destPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, destPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
