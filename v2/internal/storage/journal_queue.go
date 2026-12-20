package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"gal-launcher-v2/internal/domain"
)

// ListPlaySessionJournal returns persisted in-flight session journal snapshots.
func (r *Repository) ListPlaySessionJournal(ctx context.Context) (map[string]LegacyJournalEntry, error) {
	out := make(map[string]LegacyJournalEntry)
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT session_id, game_id, started_at, started_ms, snapshot_seconds FROM play_session_journal`)
		if err != nil {
			return domain.WrapError(domain.ErrIO, "list-journal", "读取游玩日志快照失败", "", err)
		}
		defer rows.Close()
		for rows.Next() {
			var e LegacyJournalEntry
			if err := rows.Scan(&e.SessionID, &e.GameID, &e.StartedAt, &e.StartedMs, &e.SnapshotSeconds); err != nil {
				return domain.WrapError(domain.ErrIO, "scan-journal", "解析游玩日志快照失败", "", err)
			}
			out[e.SessionID] = e
		}
		return rows.Err()
	})
	return out, err
}

// SaveJournalPayload stores a raw JSON session snapshot in play_session_journal.
func (r *Repository) SaveJournalPayload(ctx context.Context, sessionID, gameID, startedAt string, startedMs, snapshotSeconds int64, rawJSON string) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO play_session_journal (session_id, game_id, started_at, started_ms, snapshot_seconds)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(session_id) DO UPDATE SET
				game_id = excluded.game_id,
				started_at = excluded.started_at,
				started_ms = excluded.started_ms,
				snapshot_seconds = excluded.snapshot_seconds
		`, sessionID, gameID, startedAt, startedMs, snapshotSeconds)
		if err != nil {
			return domain.WrapError(domain.ErrIO, "save-journal", "保存游玩日志快照失败", "", err)
		}
		if rawJSON != "" {
			if err := setSettingTx(tx, "journal_snap_"+sessionID, rawJSON); err != nil {
				return err
			}
		}
		return nil
	})
}

// LoadJournalPayloads loads stored raw JSON snapshots keyed by sessionID.
func (r *Repository) LoadJournalPayloads(ctx context.Context) (map[string]string, []LegacyJournalEntry, error) {
	payloads := make(map[string]string)
	var entries []LegacyJournalEntry
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT session_id, game_id, started_at, started_ms, snapshot_seconds FROM play_session_journal`)
		if err != nil {
			return domain.WrapError(domain.ErrIO, "list-journal", "读取游玩日志快照失败", "", err)
		}
		for rows.Next() {
			var e LegacyJournalEntry
			if err := rows.Scan(&e.SessionID, &e.GameID, &e.StartedAt, &e.StartedMs, &e.SnapshotSeconds); err != nil {
				_ = rows.Close()
				return domain.WrapError(domain.ErrIO, "scan-journal", "解析游玩日志快照失败", "", err)
			}
			entries = append(entries, e)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		for _, e := range entries {
			raw, ok, err := getSettingTx(tx, "journal_snap_"+e.SessionID)
			if err != nil {
				return err
			}
			if ok {
				var decoded string
				if uErr := json.Unmarshal([]byte(raw), &decoded); uErr != nil || strings.TrimSpace(decoded) == "" {
					// Keep the key: invalid metadata must not become a legacy timing-only entry.
					payloads[e.SessionID] = ""
					continue
				}
				payloads[e.SessionID] = decoded
			}
		}
		return nil
	})
	return payloads, entries, err
}

// DeletePlaySessionJournal removes a completed session from play_session_journal.
func (r *Repository) DeletePlaySessionJournal(ctx context.Context, sessionID string) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM play_session_journal WHERE session_id = ?`, sessionID); err != nil {
			return domain.WrapError(domain.ErrIO, "delete-journal", "清理游玩日志快照失败", "", err)
		}
		if _, err := tx.Exec(`DELETE FROM app_settings WHERE key = ?`, "journal_snap_"+sessionID); err != nil {
			return domain.WrapError(domain.ErrIO, "delete-journal-snap", "清理游玩日志载荷失败", "", err)
		}
		return nil
	})
}

// PrunePlaySessionJournal deletes journal entries not present in keepSessionIDs.
func (r *Repository) PrunePlaySessionJournal(ctx context.Context, keepSessionIDs map[string]struct{}) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT session_id FROM play_session_journal`)
		if err != nil {
			return err
		}
		var toDelete []string
		for rows.Next() {
			var sid string
			if err := rows.Scan(&sid); err != nil {
				_ = rows.Close()
				return err
			}
			if _, keep := keepSessionIDs[sid]; !keep {
				toDelete = append(toDelete, sid)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()
		for _, sid := range toDelete {
			if _, err := tx.Exec(`DELETE FROM play_session_journal WHERE session_id = ?`, sid); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM app_settings WHERE key = ?`, "journal_snap_"+sid); err != nil {
				return err
			}
		}
		return nil
	})
}

// SaveMetadataTask inserts or updates a metadata queue task directly (for QueueStore).
func (r *Repository) SaveMetadataTask(ctx context.Context, task domain.MetadataQueueTask) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		var order int
		err := tx.QueryRow(`SELECT sort_order FROM metadata_queue_tasks WHERE id = ?`, task.ID).Scan(&order)
		if err == sql.ErrNoRows {
			if err := tx.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) + 1 FROM metadata_queue_tasks`).Scan(&order); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		return upsertMetadataTaskTx(tx, task, order)
	})
}

// GetMetadataQueueCancelled reads persisted cancellation state for the metadata queue.
func (r *Repository) GetMetadataQueueCancelled(ctx context.Context) (bool, error) {
	var cancelled bool
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		raw, ok, err := getSettingTx(tx, settingKeyQueueCancelled)
		if err != nil || !ok {
			return err
		}
		return json.Unmarshal([]byte(raw), &cancelled)
	})
	return cancelled, err
}

// SetMetadataQueueCancelled persists cancellation state for the metadata queue.
func (r *Repository) SetMetadataQueueCancelled(ctx context.Context, cancelled bool) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		return setSettingTx(tx, settingKeyQueueCancelled, cancelled)
	})
}
