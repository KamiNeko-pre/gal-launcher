package domain

import (
	"fmt"
	"strings"
)

const (
	// CurrentLibraryVersion matches legacy v3 schema version.
	CurrentLibraryVersion = 3
	// DefaultTrashRetentionDays matches legacy 30-day soft-delete retention.
	DefaultTrashRetentionDays = 30
	// DefaultCacheLimitBytes defaults to 1 GiB (matches legacy main.cjs).
	DefaultCacheLimitBytes int64 = 1024 * 1024 * 1024
)

// Bookshelf represents a user-defined collection shelf.
type Bookshelf struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
}

// CollectionSort enumerates supported sort orders for a collection view.
type CollectionSort string

const (
	SortManual      CollectionSort = "manual"
	SortLastPlayed  CollectionSort = "lastPlayed"
	SortTitle       CollectionSort = "title"
	SortAdded       CollectionSort = "added"
	SortPlayTime    CollectionSort = "playTime"
	SortReleaseDate CollectionSort = "releaseDate"
	SortRating      CollectionSort = "rating"
)

// ValidCollectionSort reports whether s is a supported sort mode.
func ValidCollectionSort(s CollectionSort) bool {
	switch s {
	case SortManual, SortLastPlayed, SortTitle, SortAdded, SortPlayTime, SortReleaseDate, SortRating:
		return true
	default:
		return false
	}
}

// SortDirection specifies ascending or descending order.
type SortDirection string

const (
	SortAsc  SortDirection = "asc"
	SortDesc SortDirection = "desc"
)

// CollectionPreference stores per-scope sort, direction, and manual ordering.
type CollectionPreference struct {
	Sort         CollectionSort `json:"sort"`
	Direction    SortDirection  `json:"direction"`
	GameOrderIDs []string       `json:"gameOrderIds"`
}

// CollectionKey returns the canonical key ("all", "unfiled", "wishlist", or "shelf:<id>").
func CollectionKey(scope, bookshelfID string) string {
	switch scope {
	case "shelf":
		return "shelf:" + strings.TrimSpace(bookshelfID)
	case "unfiled":
		return "unfiled"
	case "wishlist":
		return "wishlist"
	default:
		return "all"
	}
}

// NormalizeCollectionPreference applies defaults and deduplicates GameOrderIDs.
func NormalizeCollectionPreference(pref CollectionPreference, knownIDs map[string]struct{}) CollectionPreference {
	sortMode := pref.Sort
	if !ValidCollectionSort(sortMode) {
		sortMode = SortLastPlayed
	}
	dir := pref.Direction
	if dir != SortAsc && dir != SortDesc {
		if sortMode == SortTitle {
			dir = SortAsc
		} else {
			dir = SortDesc
		}
	}
	seen := make(map[string]struct{}, len(pref.GameOrderIDs))
	order := make([]string, 0, len(pref.GameOrderIDs))
	for _, id := range pref.GameOrderIDs {
		if id == "" {
			continue
		}
		if knownIDs != nil {
			if _, ok := knownIDs[id]; !ok {
				continue
			}
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		order = append(order, id)
	}
	return CollectionPreference{
		Sort:         sortMode,
		Direction:    dir,
		GameOrderIDs: order,
	}
}

// RecentlyRemovedEntry represents a soft-deleted game tombstone.
type RecentlyRemovedEntry struct {
	ID        string `json:"id"`
	Game      Game   `json:"game"`
	RemovedAt string `json:"removedAt"`
	ExpiresAt string `json:"expiresAt"`
	Position  *int   `json:"position,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// RecoveredSession represents a session reconstructed from crash recovery.
type RecoveredSession struct {
	GameID          string `json:"gameId"`
	Title           string `json:"title,omitempty"`
	DurationSeconds int64  `json:"durationSeconds"`
}

// LibraryDocument models the full portable/v3 JSON library envelope.
type LibraryDocument struct {
	App                            string                          `json:"app,omitempty"`
	Version                        int                             `json:"version"`
	Revision                       int                             `json:"revision,omitempty"`
	ExportedAt                     string                          `json:"exportedAt,omitempty"`
	NeedsLegacyPreferenceMigration bool                            `json:"needsLegacyPreferenceMigration,omitempty"`
	Games                          []Game                          `json:"games"`
	Bookshelves                    []Bookshelf                     `json:"bookshelves"`
	RecentlyRemoved                []RecentlyRemovedEntry          `json:"recentlyRemoved,omitempty"`
	CollectionPreferences          map[string]CollectionPreference `json:"collectionPreferences,omitempty"`
	RecoveredSessions              []RecoveredSession              `json:"recoveredSessions,omitempty"`
}

// PrivacySettings configures R18/NSFW visual protection and safe-mode filtering.
type PrivacySettings struct {
	NsfwMode    string `json:"nsfwMode,omitempty"` // "off" | "blur-r18" | "blur-all" | "hide-r18"
	HoverReveal bool   `json:"hoverReveal"`
}

// NormalizePrivacySettings clamps privacy settings to valid protocol values.
func NormalizePrivacySettings(in PrivacySettings) PrivacySettings {
	switch strings.TrimSpace(in.NsfwMode) {
	case "blur-r18", "blur-all", "hide-r18":
		in.NsfwMode = strings.TrimSpace(in.NsfwMode)
	default:
		in.NsfwMode = "off"
	}
	return in
}

// UpdateSettings controls in-app update checking and optional custom GitHub mirror prefix.
type UpdateSettings struct {
	AutoCheck        *bool  `json:"autoCheck,omitempty"`        // nil defaults to true
	IgnoredVersion   string `json:"ignoredVersion,omitempty"`   // version/tag skipped by user
	CustomMirrorBase string `json:"customMirrorBase,omitempty"` // optional custom proxy prefix
}

// AutoCheckEnabled reports whether startup silent update checking is enabled (defaults to true).
func (u UpdateSettings) AutoCheckEnabled() bool {
	if u.AutoCheck == nil {
		return true
	}
	return *u.AutoCheck
}

// NormalizeUpdateSettings trims whitespace on string fields while preserving AutoCheck tri-state.
func NormalizeUpdateSettings(in UpdateSettings) UpdateSettings {
	in.IgnoredVersion = strings.TrimSpace(in.IgnoredVersion)
	in.CustomMirrorBase = strings.TrimSpace(in.CustomMirrorBase)
	return in
}

// MachinePreferences holds machine-local preferences (never exported in portable backups).
type MachinePreferences struct {
	ThemeID               string              `json:"themeId,omitempty"`
	DisplayLanguage       string              `json:"displayLanguage,omitempty"` // chinese | original | english
	StartFullscreen       bool                `json:"startFullscreen"`
	CollectionScope       string              `json:"collectionScope,omitempty"`       // all | unfiled | wishlist | shelf
	CollectionBookshelfID string              `json:"collectionBookshelfId,omitempty"`
	Privacy               PrivacySettings     `json:"privacy,omitempty"`
	MetadataProviders     ProviderSettings    `json:"metadataProviders"`
	Integration           IntegrationSettings `json:"integrationSettings,omitempty"`
	Update                UpdateSettings      `json:"update,omitempty"`
}

// SavePathCandidate describes a discovered Galgame save location with engine/confidence metadata.
type SavePathCandidate struct {
	Path             string `json:"path"`
	PortablePath     string `json:"portablePath,omitempty"`
	Reason           string `json:"reason"`
	Engine           string `json:"engine,omitempty"`
	FileCount        int    `json:"fileCount"`
	LatestModifiedAt string `json:"latestModifiedAt,omitempty"`
	Confidence       string `json:"confidence"` // "high" | "medium" | "low"
}

// StorageSettings holds cache root and eviction limit preferences.
type StorageSettings struct {
	CacheRoot       string `json:"cacheRoot,omitempty"`
	CacheLimitBytes int64  `json:"cacheLimitBytes"`
}

// SaveBackupSource records one backed-up save source path and its snapshot name.
type SaveBackupSource struct {
	Path         string `json:"path"`
	PortablePath string `json:"portablePath,omitempty"`
	Snapshot     string `json:"snapshot"`
	IsFile       bool   `json:"isFile,omitempty"`
}

// SaveBackup describes a save-data backup snapshot for a game.
type SaveBackup struct {
	ID        string             `json:"id"`
	CreatedAt string             `json:"createdAt"`
	Reason    string             `json:"reason"` // manual | before-restore | auto-exit | archive | cloud-pull
	Pinned    bool               `json:"pinned,omitempty"`
	Note      string             `json:"note,omitempty"`
	Sources   []SaveBackupSource `json:"sources"`
	Directory string             `json:"directory"`
}

// ValidateBookshelfName checks non-empty bookshelf names.
func ValidateBookshelfName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", NewError(ErrValidation, "书架名称不能为空")
	}
	if len(trimmed) > 128 {
		return "", fmt.Errorf("%w: 书架名称过长", NewError(ErrValidation, "书架名称过长"))
	}
	return trimmed, nil
}
