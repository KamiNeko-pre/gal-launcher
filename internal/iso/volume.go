package iso

import (
	"os"
	"path/filepath"
	"strings"

	"gal-launcher-v2/internal/domain"
)

// VolumeQuery specifies matching criteria for selecting a volume from a mounted ISO.
type VolumeQuery struct {
	Volumes        []domain.ISOVolume
	RelativePath   string
	VolumeIndex    *int
	VolumeLabel    string
	VolumeFS       string
	Entries        []domain.ISOEntry
	FileExistsFunc func(path string) bool
}

func volumeMatchKey(value string) string {
	s := strings.ReplaceAll(strings.TrimSpace(value), "/", `\`)
	for strings.Contains(s, `\\`) {
		s = strings.ReplaceAll(s, `\\`, `\`)
	}
	s = strings.Trim(s, `\`)
	return strings.ToLower(s)
}

// ResolveISOVolume selects the exact mounted ISO volume containing the saved relativePath.
// It refuses to guess across ambiguous anonymous volumes and refuses to launch when the
// expected relative path is missing from the matched volume.
func ResolveISOVolume(q VolumeQuery) *domain.ISOVolume {
	candidates := make([]domain.ISOVolume, 0, len(q.Volumes))
	for _, v := range q.Volumes {
		if v.RootPath != nil && strings.TrimSpace(*v.RootPath) != "" {
			candidates = append(candidates, v)
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	relKey := volumeMatchKey(q.RelativePath)
	labelKey := volumeMatchKey(q.VolumeLabel)
	fsKey := volumeMatchKey(q.VolumeFS)
	existsFn := q.FileExistsFunc
	if existsFn == nil {
		existsFn = func(p string) bool {
			_, err := os.Stat(p)
			return err == nil
		}
	}

	narrowed := candidates
	if labelKey != "" {
		var byLabel []domain.ISOVolume
		for _, v := range narrowed {
			if volumeMatchKey(v.Label) == labelKey {
				byLabel = append(byLabel, v)
			}
		}
		if len(byLabel) > 0 {
			narrowed = byLabel
		}
	}
	if fsKey != "" {
		var byFS []domain.ISOVolume
		for _, v := range narrowed {
			if volumeMatchKey(v.FileSystem) == fsKey {
				byFS = append(byFS, v)
			}
		}
		if len(byFS) > 0 {
			narrowed = byFS
		}
	}

	hasEntry := func(v domain.ISOVolume) bool {
		if relKey == "" {
			return false
		}
		for _, e := range q.Entries {
			if !e.IsDirectory && e.VolumeIndex == v.Index && volumeMatchKey(e.RelativePath) == relKey {
				return true
			}
		}
		full := filepath.Join(*v.RootPath, strings.ReplaceAll(strings.TrimLeft(q.RelativePath, `/\`), "/", `\`))
		return existsFn(full)
	}

	var matching []domain.ISOVolume
	for _, v := range narrowed {
		if hasEntry(v) {
			matching = append(matching, v)
		}
	}
	if len(matching) == 1 {
		cp := matching[0]
		return &cp
	}
	if len(narrowed) == 1 && hasEntry(narrowed[0]) {
		cp := narrowed[0]
		return &cp
	}

	if q.VolumeIndex != nil && len(matching) == 0 {
		var indexed []domain.ISOVolume
		for _, v := range narrowed {
			if v.Index == *q.VolumeIndex {
				indexed = append(indexed, v)
			}
		}
		if len(indexed) == 1 && hasEntry(indexed[0]) {
			cp := indexed[0]
			return &cp
		}
	}
	return nil
}
