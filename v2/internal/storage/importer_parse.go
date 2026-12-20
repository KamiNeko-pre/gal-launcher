package storage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

func readFileStrict(path string, errCode domain.ErrorCode) ([]byte, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, domain.WrapError(errCode, "unreadable", "无法读取文件", path, err)
	}
	// Strip UTF-8 BOM if present so Windows-authored JSON files parse cleanly.
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	return raw, true, nil
}

func readLegacyGamesDocument(path string) (domain.LibraryDocument, bool, error) {
	raw, present, err := readFileStrict(path, domain.ErrLibraryUnreadable)
	if err != nil || !present {
		return domain.LibraryDocument{}, present, err
	}
	doc, err := parseAndValidateLibraryJSON(raw, path)
	return doc, true, err
}

func newPreservedError(code domain.ErrorCode, kind, message, path string, raw []byte, cause error) *domain.DomainError {
	de := domain.WrapError(code, kind, message, path, cause)
	de.PreservedBytes = append([]byte(nil), raw...)
	return de
}

// parseAndValidateLibraryJSON strictly validates v1/v2/v3 games.json payloads
// and preserves the original bytes inside any returned *domain.DomainError.
func parseAndValidateLibraryJSON(raw []byte, filePath string) (domain.LibraryDocument, error) {
	var anyVal any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&anyVal); err != nil {
		return domain.LibraryDocument{}, newPreservedError(
			domain.ErrLibraryCorrupt, "corrupt", "游戏库文件已损坏，无法解析。请恢复备份后再继续。", filePath, raw, err,
		)
	}

	var rawGames []json.RawMessage
	var rawShelves []json.RawMessage
	var rawPrefs map[string]domain.CollectionPreference
	revision := 0

	switch anyVal.(type) {
	case []any:
		if err := json.Unmarshal(raw, &rawGames); err != nil {
			return domain.LibraryDocument{}, newPreservedError(
				domain.ErrLibraryInvalidShape, "invalid-shape", "games 必须是数组", filePath, raw, err,
			)
		}
	case map[string]any:
		type envelope struct {
			Version               json.RawMessage `json:"version"`
			Revision              int             `json:"revision"`
			Games                 json.RawMessage `json:"games"`
			Bookshelves           json.RawMessage `json:"bookshelves"`
			CollectionPreferences json.RawMessage `json:"collectionPreferences"`
		}
		var env envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			return domain.LibraryDocument{}, newPreservedError(
				domain.ErrLibraryCorrupt, "corrupt", "游戏库结构解析失败", filePath, raw, err,
			)
		}
		if len(env.Version) > 0 && string(env.Version) != "null" {
			var ver int
			if err := json.Unmarshal(env.Version, &ver); err != nil || ver < 1 {
				return domain.LibraryDocument{}, newPreservedError(
					domain.ErrLibraryInvalidShape, "invalid-shape", "游戏库结构已损坏：version 必须是正整数", filePath, raw, err,
				)
			}
			if ver > domain.CurrentLibraryVersion {
				de := newPreservedError(
					domain.ErrFutureVersion,
					"future-version",
					fmt.Sprintf("游戏库版本 %d 高于当前支持的 %d，已停止导入。", ver, domain.CurrentLibraryVersion),
					filePath,
					raw,
					nil,
				)
				de.Version = ver
				return domain.LibraryDocument{}, de
			}
		}
		if len(env.Games) == 0 || json.Unmarshal(env.Games, &rawGames) != nil || rawGames == nil {
			return domain.LibraryDocument{}, newPreservedError(
				domain.ErrLibraryInvalidShape, "invalid-shape", "游戏库结构已损坏：games 必须是数组", filePath, raw, nil,
			)
		}
		if len(env.Bookshelves) > 0 && string(env.Bookshelves) != "null" {
			if json.Unmarshal(env.Bookshelves, &rawShelves) != nil || rawShelves == nil {
				return domain.LibraryDocument{}, newPreservedError(
					domain.ErrLibraryInvalidShape, "invalid-shape", "游戏库结构已损坏：bookshelves 必须是数组", filePath, raw, nil,
				)
			}
		}
		if len(env.CollectionPreferences) > 0 && string(env.CollectionPreferences) != "null" {
			if json.Unmarshal(env.CollectionPreferences, &rawPrefs) != nil || rawPrefs == nil {
				return domain.LibraryDocument{}, newPreservedError(
					domain.ErrLibraryInvalidShape, "invalid-shape", "游戏库结构已损坏：collectionPreferences 必须是对象", filePath, raw, nil,
				)
			}
		}
		if env.Revision > 0 {
			revision = env.Revision
		}
	default:
		return domain.LibraryDocument{}, newPreservedError(
			domain.ErrLibraryInvalidShape, "invalid-shape", "游戏库结构已损坏：顶层必须是对象或数组", filePath, raw, nil,
		)
	}

	shelves := make([]domain.Bookshelf, 0, len(rawShelves))
	usedNames := make(map[string]struct{})
	validShelfIDs := make(map[string]struct{})
	for i, rs := range rawShelves {
		var s domain.Bookshelf
		if err := json.Unmarshal(rs, &s); err != nil || strings.TrimSpace(s.Name) == "" {
			return domain.LibraryDocument{}, newPreservedError(
				domain.ErrLibraryInvalidShape, "invalid-shape", "游戏库结构已损坏：书架条目缺少名称", filePath, raw, err,
			)
		}
		s.Name = strings.TrimSpace(s.Name)
		s.ID = strings.TrimSpace(s.ID)
		if s.ID == "" {
			s.ID = fmt.Sprintf("shelf-%d", i)
		}
		if s.CreatedAt == "" {
			s.CreatedAt = time.Unix(0, 0).UTC().Format(time.RFC3339)
		}
		lower := strings.ToLower(s.Name)
		if _, dup := usedNames[lower]; dup {
			continue
		}
		usedNames[lower] = struct{}{}
		validShelfIDs[s.ID] = struct{}{}
		shelves = append(shelves, s)
	}

	games := make([]domain.Game, 0, len(rawGames))
	seenGameIDs := make(map[string]struct{}, len(rawGames))
	allIDs := make(map[string]struct{}, len(rawGames))
	unfiledIDs := make(map[string]struct{}, len(rawGames))
	wishlistIDs := make(map[string]struct{})
	byShelf := make(map[string]map[string]struct{})

	for _, rg := range rawGames {
		var g domain.Game
		if err := json.Unmarshal(rg, &g); err != nil || strings.TrimSpace(g.ID) == "" {
			return domain.LibraryDocument{}, newPreservedError(
				domain.ErrLibraryInvalidShape, "invalid-shape", "游戏库结构已损坏：游戏条目缺少有效 ID", filePath, raw, err,
			)
		}
		if _, dup := seenGameIDs[g.ID]; dup {
			return domain.LibraryDocument{}, newPreservedError(
				domain.ErrLibraryInvalidShape, "invalid-shape", "游戏库结构已损坏：游戏 ID 重复: "+g.ID, filePath, raw, nil,
			)
		}
		seenGameIDs[g.ID] = struct{}{}

		filteredShelves := make([]string, 0, len(g.BookshelfIDs))
		seenShelf := make(map[string]struct{})
		for _, sid := range g.BookshelfIDs {
			if _, ok := validShelfIDs[sid]; !ok {
				continue
			}
			if _, dup := seenShelf[sid]; dup {
				continue
			}
			seenShelf[sid] = struct{}{}
			filteredShelves = append(filteredShelves, sid)
			if byShelf[sid] == nil {
				byShelf[sid] = make(map[string]struct{})
			}
			byShelf[sid][g.ID] = struct{}{}
		}
		g.BookshelfIDs = filteredShelves
		allIDs[g.ID] = struct{}{}
		if g.Status == domain.StatusWantToPlay && strings.TrimSpace(g.ExecutablePath) == "" && strings.TrimSpace(g.ISOPath) == "" {
			wishlistIDs[g.ID] = struct{}{}
		}
		if len(filteredShelves) == 0 {
			unfiledIDs[g.ID] = struct{}{}
		}
		if g.Tags == nil {
			g.Tags = []string{}
		}
		games = append(games, g)
	}

	normPrefs := make(map[string]domain.CollectionPreference, 3+len(shelves))
	normPrefs["wishlist"] = domain.NormalizeCollectionPreference(rawPrefs["wishlist"], wishlistIDs)
	normPrefs["all"] = domain.NormalizeCollectionPreference(rawPrefs["all"], allIDs)
	normPrefs["unfiled"] = domain.NormalizeCollectionPreference(rawPrefs["unfiled"], unfiledIDs)
	for _, s := range shelves {
		k := domain.CollectionKey("shelf", s.ID)
		known := byShelf[s.ID]
		if known == nil {
			known = map[string]struct{}{}
		}
		normPrefs[k] = domain.NormalizeCollectionPreference(rawPrefs[k], known)
	}

	return domain.LibraryDocument{
		Version:               domain.CurrentLibraryVersion,
		Revision:              revision,
		Games:                 games,
		Bookshelves:           shelves,
		CollectionPreferences: normPrefs,
	}, nil
}

func readLegacyTrash(path string) ([]domain.RecentlyRemovedEntry, bool, error) {
	raw, present, err := readFileStrict(path, domain.ErrTrashUnreadable)
	if err != nil || !present {
		return nil, present, err
	}
	var env struct {
		Version *int                          `json:"version"`
		Entries []domain.RecentlyRemovedEntry `json:"entries"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || env.Entries == nil {
		return nil, true, newPreservedError(
			domain.ErrTrashUnreadable, "trash-corrupt", "最近移除记录损坏或无法解析，已保留原文件", path, raw, err,
		)
	}
	if env.Version != nil && *env.Version != 1 {
		return nil, true, newPreservedError(
			domain.ErrTrashUnreadable, "trash-version", "最近移除记录版本不受支持", path, raw, nil,
		)
	}
	byID := make(map[string]domain.RecentlyRemovedEntry, len(env.Entries))
	for _, entry := range env.Entries {
		if strings.TrimSpace(entry.Game.ID) == "" {
			return nil, true, newPreservedError(
				domain.ErrTrashUnreadable, "trash-invalid", "最近移除记录含有无效条目", path, raw, nil,
			)
		}
		removedTime, ok := parseTime(entry.RemovedAt)
		if !ok {
			return nil, true, newPreservedError(
				domain.ErrTrashUnreadable, "trash-invalid", "最近移除记录含有无效删除时间", path, raw, nil,
			)
		}
		if entry.ID == "" {
			entry.ID = entry.Game.ID
		}
		entry.RemovedAt = removedTime.UTC().Format(time.RFC3339Nano)
		if strings.TrimSpace(entry.ExpiresAt) == "" {
			entry.ExpiresAt = removedTime.Add(time.Duration(domain.DefaultTrashRetentionDays) * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
		} else {
			expTime, expOK := parseTime(entry.ExpiresAt)
			if !expOK || expTime.Before(removedTime) {
				return nil, true, newPreservedError(
					domain.ErrTrashUnreadable, "trash-invalid", "最近移除记录含有无效过期时间", path, raw, nil,
				)
			}
			entry.ExpiresAt = expTime.UTC().Format(time.RFC3339Nano)
		}
		if prev, exists := byID[entry.ID]; exists {
			prevTime, _ := parseTime(prev.RemovedAt)
			if removedTime.Before(prevTime) {
				continue
			}
		}
		byID[entry.ID] = entry
	}
	deduped := make([]domain.RecentlyRemovedEntry, 0, len(byID))
	for _, entry := range byID {
		deduped = append(deduped, entry)
	}
	return deduped, true, nil
}

func readLegacyJournal(path string) (map[string]LegacyJournalEntry, bool, error) {
	raw, present, err := readFileStrict(path, domain.ErrJournalUnreadable)
	if err != nil || !present {
		return nil, present, err
	}
	var anyVal any
	if err := json.Unmarshal(raw, &anyVal); err != nil {
		return nil, true, newPreservedError(
			domain.ErrJournalUnreadable, "journal-corrupt", "游玩日志无法解析，已保留原文件", path, raw, err,
		)
	}
	if _, ok := anyVal.(map[string]any); !ok {
		return nil, true, newPreservedError(
			domain.ErrJournalUnreadable, "journal-invalid", "游玩日志结构无效：必须是对象", path, raw, nil,
		)
	}
	var out map[string]LegacyJournalEntry
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, true, newPreservedError(
			domain.ErrJournalUnreadable, "journal-corrupt", "游玩日志条目解析失败", path, raw, err,
		)
	}
	return out, true, nil
}

func readLegacyMachinePrefs(path string) (domain.MachinePreferences, bool, error) {
	raw, present, err := readFileStrict(path, domain.ErrPrefsUnreadable)
	if err != nil || !present {
		return domain.MachinePreferences{}, present, err
	}
	var anyVal any
	if err := json.Unmarshal(raw, &anyVal); err != nil {
		return domain.MachinePreferences{}, true, newPreservedError(
			domain.ErrPrefsUnreadable, "prefs-corrupt", "启动器偏好文件已损坏", path, raw, err,
		)
	}
	if _, ok := anyVal.(map[string]any); !ok {
		return domain.MachinePreferences{}, true, newPreservedError(
			domain.ErrPrefsUnreadable, "prefs-invalid", "启动器偏好文件格式无效", path, raw, nil,
		)
	}
	var prefs domain.MachinePreferences
	if err := json.Unmarshal(raw, &prefs); err != nil {
		return domain.MachinePreferences{}, true, newPreservedError(
			domain.ErrPrefsUnreadable, "prefs-corrupt", "启动器偏好解析失败", path, raw, err,
		)
	}
	// Support legacy launcher-preferences.json field aliases ("activeTheme", "integration").
	var legacyAlias struct {
		ActiveTheme string                      `json:"activeTheme"`
		Integration *domain.IntegrationSettings `json:"integration"`
	}
	if err := json.Unmarshal(raw, &legacyAlias); err == nil {
		if prefs.ThemeID == "" && legacyAlias.ActiveTheme != "" {
			prefs.ThemeID = legacyAlias.ActiveTheme
		}
		if legacyAlias.Integration != nil && prefs.Integration == (domain.IntegrationSettings{}) {
			prefs.Integration = *legacyAlias.Integration
		}
	}
	prefs.MetadataProviders = domain.NormalizeProviderSettings(prefs.MetadataProviders)
	return prefs, true, nil
}

func readLegacyStorageSettings(path string) (domain.StorageSettings, bool, error) {
	raw, present, err := readFileStrict(path, domain.ErrPrefsUnreadable)
	if err != nil || !present {
		return domain.StorageSettings{}, present, err
	}
	var anyVal any
	if err := json.Unmarshal(raw, &anyVal); err != nil {
		return domain.StorageSettings{}, true, newPreservedError(
			domain.ErrPrefsUnreadable, "storage-corrupt", "存储设置文件已损坏", path, raw, err,
		)
	}
	if _, ok := anyVal.(map[string]any); !ok {
		return domain.StorageSettings{}, true, newPreservedError(
			domain.ErrPrefsUnreadable, "storage-invalid", "存储设置文件格式无效", path, raw, nil,
		)
	}
	settings := domain.StorageSettings{CacheLimitBytes: domain.DefaultCacheLimitBytes}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return domain.StorageSettings{}, true, newPreservedError(
			domain.ErrPrefsUnreadable, "storage-corrupt", "存储设置解析失败", path, raw, err,
		)
	}
	return settings, true, nil
}
