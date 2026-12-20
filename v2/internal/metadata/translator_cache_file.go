package metadata

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
)

const defaultMaxTranslationCacheEntries = 2000

type persistedTranslationEntry struct {
	Key             string                   `json:"key"`
	SourceHash      string                   `json:"sourceHash"`
	ProviderVersion string                   `json:"providerVersion"`
	TranslatedText  string                   `json:"translatedText"`
	Status          domain.TranslationStatus `json:"status"`
	UpdatedAt       string                   `json:"updatedAt"`
	LastAccessUnix  int64                    `json:"lastAccessUnix"`
}

type persistedTranslationFile struct {
	Version int                         `json:"version"`
	Entries []persistedTranslationEntry `json:"entries"`
}

// FileTranslationCache implements TranslationCache with atomic JSON persistence
// at <userDataDir>/translation-cache.json and bounded entry eviction.
type FileTranslationCache struct {
	mu         sync.RWMutex
	filePath   string
	maxEntries int
	entries    map[string]persistedTranslationEntry
	now        func() time.Time
}

// NewFileTranslationCache loads or initializes a persistent translation cache at filePath.
func NewFileTranslationCache(filePath string, maxEntries int) *FileTranslationCache {
	if maxEntries <= 0 {
		maxEntries = defaultMaxTranslationCacheEntries
	}
	c := &FileTranslationCache{
		filePath:   strings.TrimSpace(filePath),
		maxEntries: maxEntries,
		entries:    make(map[string]persistedTranslationEntry),
		now:        time.Now,
	}
	c.loadFromDisk()
	return c
}

// Path returns the backing JSON file path.
func (c *FileTranslationCache) Path() string {
	if c == nil {
		return ""
	}
	return c.filePath
}

func (c *FileTranslationCache) loadFromDisk() {
	if c.filePath == "" {
		return
	}
	raw, err := os.ReadFile(c.filePath)
	if err != nil {
		return
	}
	var doc persistedTranslationFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return
	}
	for _, e := range doc.Entries {
		if strings.TrimSpace(e.SourceHash) == "" || strings.TrimSpace(e.TranslatedText) == "" {
			continue
		}
		k := cacheKey(e.SourceHash, e.ProviderVersion)
		e.Key = k
		c.entries[k] = e
	}
}

// Get retrieves a cached translation entry by (sourceHash, providerVersion).
func (c *FileTranslationCache) Get(_ context.Context, sourceHash, providerVersion string) (TranslationCacheEntry, bool, error) {
	if c == nil {
		return TranslationCacheEntry{}, false, nil
	}
	c.mu.RLock()
	e, ok := c.entries[cacheKey(sourceHash, providerVersion)]
	c.mu.RUnlock()
	if !ok {
		return TranslationCacheEntry{}, false, nil
	}
	return TranslationCacheEntry{
		SourceHash:      e.SourceHash,
		ProviderVersion: e.ProviderVersion,
		TranslatedText:  e.TranslatedText,
		Status:          e.Status,
		UpdatedAt:       e.UpdatedAt,
	}, true, nil
}

// Put stores a translation entry, enforces maxEntries, and atomically persists to disk.
func (c *FileTranslationCache) Put(_ context.Context, entry TranslationCacheEntry) error {
	if c == nil {
		return nil
	}
	if strings.TrimSpace(entry.SourceHash) == "" || strings.TrimSpace(entry.TranslatedText) == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	k := cacheKey(entry.SourceHash, entry.ProviderVersion)
	c.entries[k] = persistedTranslationEntry{
		Key:             k,
		SourceHash:      entry.SourceHash,
		ProviderVersion: entry.ProviderVersion,
		TranslatedText:  entry.TranslatedText,
		Status:          entry.Status,
		UpdatedAt:       entry.UpdatedAt,
		LastAccessUnix:  c.now().UTC().UnixNano(),
	}

	if len(c.entries) > c.maxEntries {
		c.evictLocked()
	}
	return c.saveLocked()
}

func (c *FileTranslationCache) evictLocked() {
	list := make([]persistedTranslationEntry, 0, len(c.entries))
	for _, e := range c.entries {
		list = append(list, e)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].LastAccessUnix != list[j].LastAccessUnix {
			return list[i].LastAccessUnix > list[j].LastAccessUnix
		}
		return list[i].UpdatedAt > list[j].UpdatedAt
	})
	if len(list) > c.maxEntries {
		list = list[:c.maxEntries]
	}
	trimmed := make(map[string]persistedTranslationEntry, len(list))
	for _, e := range list {
		trimmed[e.Key] = e
	}
	c.entries = trimmed
}

func (c *FileTranslationCache) saveLocked() error {
	if c.filePath == "" {
		return nil
	}
	dir := filepath.Dir(c.filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	list := make([]persistedTranslationEntry, 0, len(c.entries))
	for _, e := range c.entries {
		list = append(list, e)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Key < list[j].Key
	})
	doc := persistedTranslationFile{
		Version: 1,
		Entries: list,
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "translation-cache-*.tmp")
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
	if err := os.Rename(tmpName, c.filePath); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// DynamicTranslationCache wraps a swappable TranslationCache behind an RWMutex
// for race-free runtime switching without mutating Translator.Cache.
type DynamicTranslationCache struct {
	mu      sync.RWMutex
	current TranslationCache
}

// NewDynamicTranslationCache constructs a DynamicTranslationCache initialized to initial.
func NewDynamicTranslationCache(initial TranslationCache) *DynamicTranslationCache {
	return &DynamicTranslationCache{current: initial}
}

// Set atomically swaps the active TranslationCache.
func (d *DynamicTranslationCache) Set(next TranslationCache) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.current = next
	d.mu.Unlock()
}

// Current returns the currently active TranslationCache.
func (d *DynamicTranslationCache) Current() TranslationCache {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	c := d.current
	d.mu.RUnlock()
	return c
}

func (d *DynamicTranslationCache) Get(ctx context.Context, sourceHash, providerVersion string) (TranslationCacheEntry, bool, error) {
	if c := d.Current(); c != nil {
		return c.Get(ctx, sourceHash, providerVersion)
	}
	return TranslationCacheEntry{}, false, nil
}

func (d *DynamicTranslationCache) Put(ctx context.Context, entry TranslationCacheEntry) error {
	if c := d.Current(); c != nil {
		return c.Put(ctx, entry)
	}
	return nil
}
