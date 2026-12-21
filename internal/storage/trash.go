package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

// TrashItemOutcome records why an ID was skipped, missing, conflicted, or expired.
type TrashItemOutcome struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// SoftDeleteOptions configures soft-deletion into the 30-day tombstone table.
type SoftDeleteOptions struct {
	RunningGameIDs map[string]bool
	Reason         string
	Now            time.Time
	RetentionDays  int
}

// SoftDeleteResult reports active games moved to trash and any skipped/missing IDs.
type SoftDeleteResult struct {
	Removed []domain.RecentlyRemovedEntry `json:"removed"`
	Skipped []TrashItemOutcome            `json:"skipped"`
	Missing []TrashItemOutcome            `json:"missing"`
}

// RestoreGamesResult reports restored games and expired/conflicted/unavailable IDs.
type RestoreGamesResult struct {
	Restored        []domain.Game                 `json:"restored"`
	Expired         []TrashItemOutcome            `json:"expired"`
	Conflicts       []TrashItemOutcome            `json:"conflicts"`
	Unavailable     []TrashItemOutcome            `json:"unavailable"`
	RecentlyRemoved []domain.RecentlyRemovedEntry `json:"recentlyRemoved"`
}

// SoftDeleteGames moves the specified games into the recently_removed tombstone
// table inside a single transaction, refusing to delete currently running games.
func (r *Repository) SoftDeleteGames(ctx context.Context, ids []string, opts SoftDeleteOptions) (SoftDeleteResult, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	retentionDays := opts.RetentionDays
	if retentionDays <= 0 {
		retentionDays = domain.DefaultTrashRetentionDays
	}
	removedAt := nowISO(now)
	expiresAt := nowISO(now.Add(time.Duration(retentionDays) * 24 * time.Hour))

	uniqueIDs := dedupNonEmpty(ids)
	res := SoftDeleteResult{
		Removed: make([]domain.RecentlyRemovedEntry, 0),
		Skipped: make([]TrashItemOutcome, 0),
		Missing: make([]TrashItemOutcome, 0),
	}
	if len(uniqueIDs) == 0 {
		return res, nil
	}

	err := r.withTx(ctx, func(tx *sql.Tx) error {
		// Capture original row positions before deletion so restore/audit preserves order.
		posByID := make(map[string]int)
		rows, err := tx.Query(`SELECT id FROM games ORDER BY rowid ASC`)
		if err != nil {
			return domain.WrapError(domain.ErrIO, "trash-scan", "读取游戏列表失败", "", err)
		}
		idx := 0
		for rows.Next() {
			var gid string
			if err := rows.Scan(&gid); err != nil {
				_ = rows.Close()
				return err
			}
			posByID[gid] = idx
			idx++
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return domain.WrapError(domain.ErrIO, "trash-scan-iter", "读取游戏列表失败", "", err)
		}
		_ = rows.Close()

		for _, id := range uniqueIDs {
			pos, exists := posByID[id]
			if !exists {
				res.Missing = append(res.Missing, TrashItemOutcome{ID: id, Reason: "not-found"})
				continue
			}
			g, err := loadGameTx(tx, id)
			if err != nil {
				return err
			}
			isRunning := opts.RunningGameIDs[id] || (g.CurrentSessionStartedAt != nil && strings.TrimSpace(*g.CurrentSessionStartedAt) != "")
			if isRunning {
				res.Skipped = append(res.Skipped, TrashItemOutcome{ID: id, Reason: "running"})
				continue
			}

			gameJSON, err := json.Marshal(g)
			if err != nil {
				return domain.WrapError(domain.ErrValidation, "marshal-trash", "序列化回收站快照失败", "", err)
			}
			var posPtr *int
			p := pos
			posPtr = &p
			entry := domain.RecentlyRemovedEntry{
				ID:        id,
				Game:      g,
				RemovedAt: removedAt,
				ExpiresAt: expiresAt,
				Position:  posPtr,
				Reason:    strings.TrimSpace(opts.Reason),
			}

			if _, err := tx.Exec(`
				INSERT INTO recently_removed (id, removed_at, expires_at, position, reason, game_json)
				VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT(id) DO UPDATE SET
					removed_at = excluded.removed_at,
					expires_at = excluded.expires_at,
					position = excluded.position,
					reason = excluded.reason,
					game_json = excluded.game_json
			`, entry.ID, entry.RemovedAt, entry.ExpiresAt, p, entry.Reason, string(gameJSON)); err != nil {
				return domain.WrapError(domain.ErrIO, "insert-trash", "写入回收站失败", "", err)
			}

			if _, err := tx.Exec(`DELETE FROM games WHERE id = ?`, id); err != nil {
				return domain.WrapError(domain.ErrIO, "delete-game", "从书库移除游戏失败", "", err)
			}
			res.Removed = append(res.Removed, entry)
		}
		return nil
	})
	return res, err
}

// RestoreGames restores non-expired tombstone entries back into active games,
// rejecting active ID conflicts without overwriting newer active records.
func (r *Repository) RestoreGames(ctx context.Context, ids []string, now time.Time) (RestoreGamesResult, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	res := RestoreGamesResult{
		Restored:        make([]domain.Game, 0),
		Expired:         make([]TrashItemOutcome, 0),
		Conflicts:       make([]TrashItemOutcome, 0),
		Unavailable:     make([]TrashItemOutcome, 0),
		RecentlyRemoved: make([]domain.RecentlyRemovedEntry, 0),
	}

	err := r.withTx(ctx, func(tx *sql.Tx) error {
		entries, err := loadTrashEntriesTx(tx)
		if err != nil {
			return err
		}

		var selected map[string]bool
		var selectedList []string
		if ids != nil {
			selectedList = dedupNonEmpty(ids)
			selected = make(map[string]bool, len(selectedList))
			for _, id := range selectedList {
				selected[id] = true
			}
		}

		handled := make(map[string]bool)
		for _, entry := range entries {
			isSelected := selected == nil || selected[entry.ID]
			if isTrashExpired(entry, now) {
				if isSelected {
					res.Expired = append(res.Expired, TrashItemOutcome{ID: entry.ID, Reason: "expired"})
					handled[entry.ID] = true
				}
				if _, err := tx.Exec(`DELETE FROM recently_removed WHERE id = ?`, entry.ID); err != nil {
					return err
				}
				continue
			}
			if !isSelected {
				continue
			}
			handled[entry.ID] = true

			var activeExists int
			err := tx.QueryRow(`SELECT 1 FROM games WHERE id = ?`, entry.ID).Scan(&activeExists)
			if err == nil {
				res.Conflicts = append(res.Conflicts, TrashItemOutcome{ID: entry.ID, Reason: "already-active"})
				continue
			}
			if err != sql.ErrNoRows {
				return domain.WrapError(domain.ErrIO, "check-restore-conflict", "检查恢复冲突失败", "", err)
			}

			if err := upsertGameTx(tx, entry.Game); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM recently_removed WHERE id = ?`, entry.ID); err != nil {
				return domain.WrapError(domain.ErrIO, "delete-restored-trash", "清理已恢复回收站记录失败", "", err)
			}
			restoredGame, err := loadGameTx(tx, entry.ID)
			if err != nil {
				return err
			}
			res.Restored = append(res.Restored, restoredGame)
		}

		for _, id := range selectedList {
			if !handled[id] {
				res.Unavailable = append(res.Unavailable, TrashItemOutcome{ID: id, Reason: "not-found"})
			}
		}

		remaining, err := loadUnexpiredTrashTx(tx, now)
		if err != nil {
			return err
		}
		res.RecentlyRemoved = remaining
		return nil
	})
	return res, err
}

// ListRecentlyRemoved returns unexpired tombstone entries sorted newest-first.
func (r *Repository) ListRecentlyRemoved(ctx context.Context, now time.Time) ([]domain.RecentlyRemovedEntry, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var out []domain.RecentlyRemovedEntry
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = loadUnexpiredTrashTx(tx, now)
		return err
	})
	return out, err
}

// PurgeExpiredTrash permanently removes expired tombstone entries from SQLite.
func (r *Repository) PurgeExpiredTrash(ctx context.Context, now time.Time) ([]domain.RecentlyRemovedEntry, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var purged []domain.RecentlyRemovedEntry
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		entries, err := loadTrashEntriesTx(tx)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if isTrashExpired(e, now) {
				if _, err := tx.Exec(`DELETE FROM recently_removed WHERE id = ?`, e.ID); err != nil {
					return domain.WrapError(domain.ErrIO, "purge-trash", "清理过期回收站记录失败", "", err)
				}
				purged = append(purged, e)
			}
		}
		return nil
	})
	return purged, err
}

func loadTrashEntriesTx(tx *sql.Tx) ([]domain.RecentlyRemovedEntry, error) {
	rows, err := tx.Query(`SELECT id, removed_at, expires_at, position, reason, game_json FROM recently_removed`)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "list-trash", "读取回收站失败", "", err)
	}
	defer rows.Close()

	var out []domain.RecentlyRemovedEntry
	for rows.Next() {
		var e domain.RecentlyRemovedEntry
		var pos sql.NullInt64
		var gameJSON string
		if err := rows.Scan(&e.ID, &e.RemovedAt, &e.ExpiresAt, &pos, &e.Reason, &gameJSON); err != nil {
			return nil, domain.WrapError(domain.ErrIO, "scan-trash", "读取回收站条目失败", "", err)
		}
		if pos.Valid {
			p := int(pos.Int64)
			e.Position = &p
		}
		if err := json.Unmarshal([]byte(gameJSON), &e.Game); err != nil {
			return nil, domain.WrapError(domain.ErrTrashUnreadable, "unmarshal-trash", "解析回收站游戏快照失败", "", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func loadUnexpiredTrashTx(tx *sql.Tx, now time.Time) ([]domain.RecentlyRemovedEntry, error) {
	entries, err := loadTrashEntriesTx(tx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RecentlyRemovedEntry, 0, len(entries))
	for _, e := range entries {
		if !isTrashExpired(e, now) {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		ti, _ := parseTime(out[i].RemovedAt)
		tj, _ := parseTime(out[j].RemovedAt)
		return ti.After(tj)
	})
	return out, nil
}

func isTrashExpired(e domain.RecentlyRemovedEntry, now time.Time) bool {
	exp, ok := parseTime(e.ExpiresAt)
	if !ok {
		return true
	}
	return !exp.After(now)
}

func parseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func dedupNonEmpty(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
