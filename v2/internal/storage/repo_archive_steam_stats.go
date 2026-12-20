package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

const settingKeyCloudSync = "cloud_sync_settings"

// StoredCloudSyncSettings persists cloud sync configuration with DPAPI-encrypted password.
type StoredCloudSyncSettings struct {
	Enabled               bool   `json:"enabled"`
	Provider              string `json:"provider"`
	LocalFolderPath       string `json:"localFolderPath,omitempty"`
	WebDAVURL             string `json:"webdavUrl,omitempty"`
	WebDAVUsername        string `json:"webdavUsername,omitempty"`
	EncryptedPasswordB64  string `json:"encryptedPasswordB64,omitempty"`
	AutoBackupOnExit      bool   `json:"autoBackupOnExit"`
	MaxBackupsPerGame     int    `json:"maxBackupsPerGame"`
	AutoSyncAfterBackup   bool   `json:"autoSyncAfterBackup,omitempty"`
	UpdatedAt             string `json:"updatedAt,omitempty"`
}

// GetStoredCloudSyncSettings loads persisted cloud sync settings from app_settings.
func (r *Repository) GetStoredCloudSyncSettings(ctx context.Context) (StoredCloudSyncSettings, error) {
	out := StoredCloudSyncSettings{
		MaxBackupsPerGame: 10,
	}
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		raw, ok, err := getSettingTx(tx, settingKeyCloudSync)
		if err != nil || !ok {
			return err
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return domain.WrapError(domain.ErrPrefsUnreadable, "unmarshal-cloud-sync", "云同步设置损坏", "", err)
		}
		if out.MaxBackupsPerGame <= 0 {
			out.MaxBackupsPerGame = 10
		}
		return nil
	})
	return out, err
}

// SaveStoredCloudSyncSettings persists cloud sync settings atomically.
func (r *Repository) SaveStoredCloudSyncSettings(ctx context.Context, cfg StoredCloudSyncSettings) error {
	if cfg.MaxBackupsPerGame <= 0 {
		cfg.MaxBackupsPerGame = 10
	}
	if strings.TrimSpace(cfg.UpdatedAt) == "" {
		cfg.UpdatedAt = nowISO(time.Now())
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		return setSettingTx(tx, settingKeyCloudSync, cfg)
	})
}

// ListAllTrashGames returns all tombstone entries in recently_removed (including not-yet-purged entries)
// so asset garbage collection never deletes artwork still referenced by trash snapshots.
func (r *Repository) ListAllTrashGames(ctx context.Context) ([]domain.RecentlyRemovedEntry, error) {
	var entries []domain.RecentlyRemovedEntry
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		entries, err = loadTrashEntriesTx(tx)
		return err
	})
	return entries, err
}

// AddManualPlaySession inserts a manual play session and atomically updates TotalPlaySeconds,
// PlayCount, LastPlayedAt (when newer), and Sessions for gameID.
func (r *Repository) AddManualPlaySession(ctx context.Context, gameID string, sess domain.PlaySession) (domain.Game, error) {
	if strings.TrimSpace(gameID) == "" {
		return domain.Game{}, domain.NewError(domain.ErrValidation, "游戏 ID 不能为空")
	}
	if sess.DurationSeconds <= 0 {
		return domain.Game{}, domain.NewError(domain.ErrValidation, "补录时长必须大于 0")
	}
	if strings.TrimSpace(sess.SessionID) == "" {
		sess.SessionID = "manual-" + newUUID()
	}

	var updated domain.Game
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		g, err := loadGameTx(tx, gameID)
		if err != nil {
			return err
		}
		g.PlayCount++
		g.TotalPlaySeconds += sess.DurationSeconds
		g.UpdatedAt = nowISO(time.Now())

		endedAt := sess.EndedAt
		if g.LastPlayedAt == nil || strings.TrimSpace(*g.LastPlayedAt) == "" {
			g.LastPlayedAt = &endedAt
		} else {
			prevT, prevOK := parseTime(*g.LastPlayedAt)
			newT, newOK := parseTime(endedAt)
			if !prevOK || (newOK && newT.After(prevT)) {
				g.LastPlayedAt = &endedAt
			}
		}

		g.Sessions = append(g.Sessions, sess)
		if err := upsertGameTx(tx, g); err != nil {
			return err
		}
		reloaded, err := loadGameTx(tx, gameID)
		if err != nil {
			return err
		}
		updated = reloaded
		return nil
	})
	return updated, err
}

// SyncSteamColumns updates the indexed steam columns on games table to match payload_json.
func (r *Repository) SyncSteamColumns(ctx context.Context, gameID string, appID int, steamPlaySeconds int64, syncedAt string, archived bool) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		archInt := 0
		if archived {
			archInt = 1
		}
		_, err := tx.Exec(`
			UPDATE games
			SET steam_app_id = ?, steam_play_seconds = ?, steam_synced_at = ?, archived = ?
			WHERE id = ?
		`, appID, steamPlaySeconds, syncedAt, archInt, gameID)
		if err != nil {
			return domain.WrapError(domain.ErrIO, "sync-steam-cols", "更新 Steam 索引字段失败", "", err)
		}
		return nil
	})
}
