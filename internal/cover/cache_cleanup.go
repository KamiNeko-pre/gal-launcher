package cover

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"gal-launcher-v2/internal/domain"
)

type cachedFileEntry struct {
	path    string
	size    int64
	modTime time.Time
}

func listRegularCacheFiles(root string) ([]domain.CacheDirectoryStats, []cachedFileEntry, error) {
	dirNames := []string{cacheDirIndex, cacheDirCandidates}
	dirStats := make([]domain.CacheDirectoryStats, 0, len(dirNames))
	var allFiles []cachedFileEntry

	for _, name := range dirNames {
		dirPath := filepath.Join(root, name)
		stat := domain.CacheDirectoryStats{Name: name, Path: dirPath}
		info, err := os.Lstat(dirPath)
		if errors.Is(err, os.ErrNotExist) {
			dirStats = append(dirStats, stat)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			dirStats = append(dirStats, stat)
			continue
		}
		err = filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			linfo, err := os.Lstat(p)
			if err != nil {
				return err
			}
			if linfo.Mode()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if linfo.Mode().IsRegular() {
				stat.FileCount++
				stat.Bytes += linfo.Size()
				allFiles = append(allFiles, cachedFileEntry{
					path:    p,
					size:    linfo.Size(),
					modTime: linfo.ModTime(),
				})
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		dirStats = append(dirStats, stat)
	}
	return dirStats, allFiles, nil
}

// Stats returns file count and byte usage across cover cache directories.
func (s *CacheStore) Stats() (domain.CacheStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statsLocked()
}

func (s *CacheStore) statsLocked() (domain.CacheStats, error) {
	dirs, _, err := listRegularCacheFiles(s.Root)
	if err != nil {
		return domain.CacheStats{}, err
	}
	stats := domain.CacheStats{
		Root:        s.Root,
		Directories: dirs,
		LimitBytes:  s.LimitBytes,
	}
	for _, d := range dirs {
		stats.TotalFiles += d.FileCount
		stats.TotalBytes += d.Bytes
	}
	return stats, nil
}

func (s *CacheStore) SetLimitBytes(limit int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.LimitBytes = limit
}

// CleanToLimit evicts oldest cached files until total cache bytes <= limitBytes,
// skipping symlinks and any path reported in use by IsInUse.
func (s *CacheStore) CleanToLimit(limitBytes int64) (domain.CacheCleanupResult, error) {
	return s.CleanToLimitKeeping(limitBytes, "")
}

func (s *CacheStore) CleanToLimitKeeping(limitBytes int64, keep string) (domain.CacheCleanupResult, error) {
	if limitBytes < 0 {
		return domain.CacheCleanupResult{}, domain.NewError(domain.ErrValidation, "cache limit must be non-negative")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cleanLocked(limitBytes, keep)
}

func (s *CacheStore) cleanLocked(limitBytes int64, keep string) (domain.CacheCleanupResult, error) {
	dirs, files, err := listRegularCacheFiles(s.Root)
	if err != nil {
		return domain.CacheCleanupResult{}, err
	}
	var beforeBytes int64
	for _, d := range dirs {
		beforeBytes += d.Bytes
	}

	sort.Slice(files, func(i, j int) bool {
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.Before(files[j].modTime)
		}
		return files[i].path < files[j].path
	})

	remaining := beforeBytes
	result := domain.CacheCleanupResult{
		LimitBytes:  limitBytes,
		BeforeBytes: beforeBytes,
		Deleted:     []string{},
		Skipped:     []string{},
	}

	for _, f := range files {
		if remaining <= limitBytes {
			break
		}
		if f.path == keep || s.IsInUse != nil && s.IsInUse(f.path) {
			result.Skipped = append(result.Skipped, f.path)
			result.SkipReasons = append(result.SkipReasons, domain.CacheSkipReason{
				Path:   f.path,
				Reason: "in-use",
			})
			continue
		}
		linfo, err := os.Lstat(f.path)
		if err != nil || linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
			result.Skipped = append(result.Skipped, f.path)
			result.SkipReasons = append(result.SkipReasons, domain.CacheSkipReason{
				Path:   f.path,
				Reason: "not-regular-file",
			})
			continue
		}
		if err := os.Remove(f.path); err != nil {
			result.Skipped = append(result.Skipped, f.path)
			result.SkipReasons = append(result.SkipReasons, domain.CacheSkipReason{
				Path:    f.path,
				Reason:  "delete-failed",
				Details: err.Error(),
			})
			continue
		}
		remaining -= linfo.Size()
		result.Deleted = append(result.Deleted, f.path)
	}

	afterStats, err := s.statsLocked()
	if err != nil {
		return result, err
	}
	result.AfterBytes = afterStats.TotalBytes
	return result, nil
}
