package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"gal-launcher-v2/internal/domain"
)

// LegacyJournalEntry represents an in-flight session stored in legacy play-session-journal.json.
type LegacyJournalEntry struct {
	GameID          string `json:"gameId"`
	SessionID       string `json:"sessionId"`
	StartedAt       string `json:"startedAt"`
	StartedMs       int64  `json:"startedMs"`
	SnapshotSeconds int64  `json:"snapshotSeconds,omitempty"`
}

// LegacyImportReport summarizes imported records and parity verification results.
type LegacyImportReport struct {
	GamesImported      int                           `json:"gamesImported"`
	BookshelvesCount   int                           `json:"bookshelvesCount"`
	TotalPlaySeconds   int64                         `json:"totalPlaySeconds"`
	PreferenceKeys     int                           `json:"preferenceKeys"`
	TrashImported      int                           `json:"trashImported"`
	ActiveJournalCount int                           `json:"activeJournalCount"`
	ActiveJournal      map[string]LegacyJournalEntry `json:"activeJournal,omitempty"`
	ParityVerified     bool                          `json:"parityVerified"`
	FilesRead          []string                      `json:"filesRead"`
}

// ImportLegacyUserData performs a read-only, strictly validated lossless import from
// a legacy v3 Electron userData directory into the SQLite repository.
// Legacy files are NEVER modified, and any corrupt/unreadable JSON blocks import
// with a structured *domain.DomainError preserving the original bytes.
func (r *Repository) ImportLegacyUserData(ctx context.Context, legacyUserDataDir string) (LegacyImportReport, error) {
	var report LegacyImportReport
	if strings.TrimSpace(legacyUserDataDir) == "" {
		return report, domain.NewError(domain.ErrValidation, "旧版数据目录路径不能为空")
	}

	gamesPath := filepath.Join(legacyUserDataDir, "library", "games.json")
	trashPath := filepath.Join(legacyUserDataDir, "library", "recently-removed.json")
	journalPath := filepath.Join(legacyUserDataDir, "library", "play-session-journal.json")
	prefsPath := filepath.Join(legacyUserDataDir, "launcher-preferences.json")
	storagePath := filepath.Join(legacyUserDataDir, "library", "storage-settings.json")

	doc, gamesPresent, err := readLegacyGamesDocument(gamesPath)
	if err != nil {
		return report, err
	}
	if gamesPresent {
		report.FilesRead = append(report.FilesRead, gamesPath)
	}

	trashEntries, trashPresent, err := readLegacyTrash(trashPath)
	if err != nil {
		return report, err
	}
	if trashPresent {
		report.FilesRead = append(report.FilesRead, trashPath)
	}

	journal, journalPresent, err := readLegacyJournal(journalPath)
	if err != nil {
		return report, err
	}
	if journalPresent {
		report.FilesRead = append(report.FilesRead, journalPath)
		report.ActiveJournal = journal
		report.ActiveJournalCount = len(journal)
	}

	machinePrefs, prefsPresent, err := readLegacyMachinePrefs(prefsPath)
	if err != nil {
		return report, err
	}
	if prefsPresent {
		report.FilesRead = append(report.FilesRead, prefsPath)
	}

	storageSettings, storagePresent, err := readLegacyStorageSettings(storagePath)
	if err != nil {
		return report, err
	}
	if storagePresent {
		report.FilesRead = append(report.FilesRead, storagePath)
	}
	if len(report.FilesRead) == 0 {
		return report, domain.NewError(domain.ErrValidation, "所选目录或文件不包含有效的旧版书库结构（未找到 library/games.json 等旧版数据文件）")
	}

	expectedTotalPlay := int64(0)
	expectedShelvesByGame := make(map[string][]string, len(doc.Games))
	for _, g := range doc.Games {
		expectedTotalPlay += g.TotalPlaySeconds
		expectedShelvesByGame[g.ID] = append([]string(nil), g.BookshelfIDs...)
	}

	err = r.withTx(ctx, func(tx *sql.Tx) error {
		if gamesPresent {
			if journalPresent {
				applyJournalToGames(doc.Games, journal)
			}
			if err := applyDocumentTx(tx, doc); err != nil {
				return err
			}
		}
		if journalPresent {
			if _, err := tx.Exec(`DELETE FROM play_session_journal`); err != nil {
				return domain.WrapError(domain.ErrIO, "clear-journal", "重置游玩日志表失败", "", err)
			}
			for _, je := range journal {
				if je.SessionID == "" {
					continue
				}
				if _, err := tx.Exec(`
					INSERT INTO play_session_journal (session_id, game_id, started_at, started_ms, snapshot_seconds)
					VALUES (?, ?, ?, ?, ?)
				`, je.SessionID, je.GameID, je.StartedAt, je.StartedMs, je.SnapshotSeconds); err != nil {
					return domain.WrapError(domain.ErrIO, "import-journal", "导入游玩日志快照失败", "", err)
				}
				if !gamesPresent && je.GameID != "" {
					if g, loadErr := loadGameTx(tx, je.GameID); loadErr == nil {
						applyJournalEntryToGame(&g, je)
						if err := upsertGameTx(tx, g); err != nil {
							return err
						}
					}
				}
			}
		}
		if trashPresent {
			if _, err := tx.Exec(`DELETE FROM recently_removed`); err != nil {
				return domain.WrapError(domain.ErrIO, "clear-trash", "重置回收站失败", "", err)
			}
			for _, e := range trashEntries {
				gameJSON, err := json.Marshal(e.Game)
				if err != nil {
					return domain.WrapError(domain.ErrValidation, "marshal-trash", "序列化回收站快照失败", "", err)
				}
				var posVal any
				if e.Position != nil {
					posVal = *e.Position
				}
				if _, err := tx.Exec(`
					INSERT INTO recently_removed (id, removed_at, expires_at, position, reason, game_json)
					VALUES (?, ?, ?, ?, ?, ?)
				`, e.ID, e.RemovedAt, e.ExpiresAt, posVal, e.Reason, string(gameJSON)); err != nil {
					return domain.WrapError(domain.ErrIO, "import-trash", "导入回收站记录失败", "", err)
				}
			}
		}
		if prefsPresent {
			if err := writeMachinePreferencesTx(tx, machinePrefs); err != nil {
				return err
			}
		}
		if storagePresent {
			if err := setSettingTx(tx, settingKeyStorageSettings, storageSettings); err != nil {
				return err
			}
		}

		if gamesPresent {
			if err := verifyImportParityTx(tx, doc, expectedTotalPlay, expectedShelvesByGame); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return report, err
	}

	report.GamesImported = len(doc.Games)
	report.BookshelvesCount = len(doc.Bookshelves)
	report.TotalPlaySeconds = expectedTotalPlay
	report.PreferenceKeys = len(doc.CollectionPreferences)
	report.TrashImported = len(trashEntries)
	report.ParityVerified = true
	return report, nil
}

func applyDocumentTx(tx *sql.Tx, doc domain.LibraryDocument) error {
	for _, stmt := range []string{
		`DELETE FROM game_bookshelves`,
		`DELETE FROM play_sessions`,
		`DELETE FROM games`,
		`DELETE FROM bookshelves`,
		`DELETE FROM collection_preferences`,
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return domain.WrapError(domain.ErrIO, "clear-library", "重置书库表失败", "", err)
		}
	}

	for _, s := range doc.Bookshelves {
		if _, err := tx.Exec(
			`INSERT INTO bookshelves (id, name, created_at) VALUES (?, ?, ?)`,
			s.ID, s.Name, s.CreatedAt,
		); err != nil {
			return domain.WrapError(domain.ErrIO, "import-shelf", "导入书架失败", "", err)
		}
	}

	for _, g := range doc.Games {
		if err := upsertGameTx(tx, g); err != nil {
			return err
		}
	}

	for key, pref := range doc.CollectionPreferences {
		if err := saveCollectionPreferenceTx(tx, key, pref); err != nil {
			return err
		}
	}
	return setSettingTx(tx, settingKeyLibraryRevision, doc.Revision)
}

func verifyImportParityTx(
	tx *sql.Tx,
	expected domain.LibraryDocument,
	expectedTotalPlay int64,
	expectedShelvesByGame map[string][]string,
) error {
	var actualCount int
	var actualTotalPlay int64
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(SUM(total_play_seconds), 0) FROM games`).
		Scan(&actualCount, &actualTotalPlay); err != nil {
		return domain.WrapError(domain.ErrIO, "parity-games", "校验导入游戏数量失败", "", err)
	}
	if actualCount != len(expected.Games) {
		return domain.NewError(domain.ErrValidation, fmt.Sprintf("导入校验失败: 游戏数量不匹配 (期望 %d, 实际 %d)", len(expected.Games), actualCount))
	}
	if actualTotalPlay != expectedTotalPlay {
		return domain.NewError(domain.ErrValidation, fmt.Sprintf("导入校验失败: 总游玩时长不匹配 (期望 %d, 实际 %d)", expectedTotalPlay, actualTotalPlay))
	}

	for gid, expectedShelves := range expectedShelvesByGame {
		actualShelves, err := loadGameBookshelfIDsTx(tx, gid)
		if err != nil {
			return err
		}
		if !stringSlicesEqual(actualShelves, expectedShelves) {
			return domain.NewError(domain.ErrValidation, fmt.Sprintf("导入校验失败: 游戏 %s 书架归属不匹配", gid))
		}
	}

	actualPrefs, err := loadCollectionPreferencesTx(tx)
	if err != nil {
		return err
	}
	for key, expPref := range expected.CollectionPreferences {
		actPref, ok := actualPrefs[key]
		if !ok {
			return domain.NewError(domain.ErrValidation, "导入校验失败: 缺少集合偏好 "+key)
		}
		if actPref.Sort != expPref.Sort || actPref.Direction != expPref.Direction || !stringSlicesEqual(actPref.GameOrderIDs, expPref.GameOrderIDs) {
			return domain.NewError(domain.ErrValidation, "导入校验失败: 集合偏好不一致 "+key)
		}
	}
	return nil
}

func applyJournalToGames(games []domain.Game, journal map[string]LegacyJournalEntry) {
	byGame := make(map[string]LegacyJournalEntry, len(journal))
	for _, entry := range journal {
		if entry.GameID == "" || entry.SessionID == "" {
			continue
		}
		prev, ok := byGame[entry.GameID]
		if !ok || entry.StartedMs >= prev.StartedMs {
			byGame[entry.GameID] = entry
		}
	}
	for i := range games {
		if entry, ok := byGame[games[i].ID]; ok {
			applyJournalEntryToGame(&games[i], entry)
		}
	}
}

func applyJournalEntryToGame(g *domain.Game, entry LegacyJournalEntry) {
	if g.CurrentSessionID != nil && *g.CurrentSessionID != "" {
		return
	}
	sid := entry.SessionID
	started := entry.StartedAt
	secs := entry.SnapshotSeconds
	if secs < 0 {
		secs = 0
	}
	state := domain.MonitoringFrozen
	g.CurrentSessionID = &sid
	g.CurrentSessionStartedAt = &started
	g.CurrentSessionObservedSecs = &secs
	g.CurrentSessionMonitoring = &state
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
