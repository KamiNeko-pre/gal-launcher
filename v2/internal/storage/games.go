package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

const (
	// MaxAdjustmentSeconds matches legacy play-time-adjustment.cjs (100 years).
	MaxAdjustmentSeconds int64 = 100 * 365 * 24 * 3600
)

// PlayTimeAdjustmentResult reports the outcome of a manual play-time correction.
type PlayTimeAdjustmentResult struct {
	OK                bool        `json:"ok"`
	Reason            string      `json:"reason,omitempty"`
	Message           string      `json:"message,omitempty"`
	Game              domain.Game `json:"game,omitempty"`
	AdjustmentSeconds int64       `json:"adjustmentSeconds"`
	Cleared           bool        `json:"cleared"`
}

func loadGameTx(tx *sql.Tx, id string) (domain.Game, error) {
	var payload string
	var totalPlay int64
	var playCount int
	var adjPtr sql.NullInt64
	var adjUpdated sql.NullString
	var lastPlayed sql.NullString

	err := tx.QueryRow(`
		SELECT payload_json, play_count, total_play_seconds, play_time_adjustment_seconds,
		       play_time_adjustment_updated_at, last_played_at
		FROM games WHERE id = ?
	`, id).Scan(&payload, &playCount, &totalPlay, &adjPtr, &adjUpdated, &lastPlayed)
	if err == sql.ErrNoRows {
		return domain.Game{}, domain.NewError(domain.ErrNotFound, "找不到游戏: "+id)
	}
	if err != nil {
		return domain.Game{}, domain.WrapError(domain.ErrIO, "read-game", "读取游戏记录失败", "", err)
	}

	var g domain.Game
	if err := json.Unmarshal([]byte(payload), &g); err != nil {
		return domain.Game{}, domain.WrapError(domain.ErrLibraryCorrupt, "unmarshal-game", "解析游戏记录失败", "", err)
	}
	g.PlayCount = playCount
	g.TotalPlaySeconds = totalPlay
	if adjPtr.Valid {
		v := adjPtr.Int64
		g.PlayTimeAdjustmentSeconds = &v
	} else {
		g.PlayTimeAdjustmentSeconds = nil
	}
	if adjUpdated.Valid {
		v := adjUpdated.String
		g.PlayTimeAdjustmentUpdatedAt = &v
	} else {
		g.PlayTimeAdjustmentUpdatedAt = nil
	}
	if lastPlayed.Valid {
		v := lastPlayed.String
		g.LastPlayedAt = &v
	} else {
		g.LastPlayedAt = nil
	}
	if g.Tags == nil {
		g.Tags = []string{}
	}

	shelves, err := loadGameBookshelfIDsTx(tx, id)
	if err != nil {
		return domain.Game{}, err
	}
	g.BookshelfIDs = shelves

	sessions, err := loadGameSessionsTx(tx, id)
	if err != nil {
		return domain.Game{}, err
	}
	g.Sessions = sessions
	return g, nil
}

func loadGameBookshelfIDsTx(tx *sql.Tx, gameID string) ([]string, error) {
	rows, err := tx.Query(`SELECT bookshelf_id FROM game_bookshelves WHERE game_id = ? ORDER BY position ASC`, gameID)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "read-game-shelves", "读取游戏书架关联失败", "", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			return nil, domain.WrapError(domain.ErrIO, "scan-game-shelves", "读取游戏书架关联失败", "", err)
		}
		ids = append(ids, sid)
	}
	return ids, rows.Err()
}

func loadGameSessionsTx(tx *sql.Tx, gameID string) ([]domain.PlaySession, error) {
	rows, err := tx.Query(`
		SELECT session_id, started_at, ended_at, duration_seconds, note
		FROM play_sessions WHERE game_id = ? ORDER BY started_at ASC
	`, gameID)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "read-sessions", "读取游玩会话失败", "", err)
	}
	defer rows.Close()
	var out []domain.PlaySession
	for rows.Next() {
		var s domain.PlaySession
		if err := rows.Scan(&s.SessionID, &s.StartedAt, &s.EndedAt, &s.DurationSeconds, &s.Note); err != nil {
			return nil, domain.WrapError(domain.ErrIO, "scan-sessions", "读取游玩会话失败", "", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// GetGame loads a single game by ID including its bookshelf IDs and sessions.
func (r *Repository) GetGame(ctx context.Context, id string) (domain.Game, error) {
	var out domain.Game
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		g, err := loadGameTx(tx, id)
		if err != nil {
			return err
		}
		out = g
		return nil
	})
	return out, err
}

// ListGames returns all active games in the repository.
func (r *Repository) ListGames(ctx context.Context) ([]domain.Game, error) {
	var out []domain.Game
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT id FROM games ORDER BY rowid ASC`)
		if err != nil {
			return domain.WrapError(domain.ErrIO, "list-games", "查询游戏列表失败", "", err)
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return domain.WrapError(domain.ErrIO, "scan-games", "读取游戏 ID 失败", "", err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		out = make([]domain.Game, 0, len(ids))
		for _, id := range ids {
			g, err := loadGameTx(tx, id)
			if err != nil {
				return err
			}
			out = append(out, g)
		}
		return nil
	})
	return out, err
}

// UpsertGame inserts or replaces a single game atomically.
func (r *Repository) UpsertGame(ctx context.Context, g domain.Game) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		return upsertGameTx(tx, g)
	})
}

// PatchGame atomically patches a single game inside a SQLite transaction,
// respecting manualFields and never wiping bgmScore on translation-only patches.
func (r *Repository) PatchGame(ctx context.Context, id string, patch domain.GamePatch) (domain.Game, error) {
	return r.PatchGameGuarded(ctx, id, patch, nil)
}

// PatchGameGuarded evaluates a read-only precondition in the same transaction as the update.
func (r *Repository) PatchGameGuarded(ctx context.Context, id string, patch domain.GamePatch, guard func(domain.Game) error) (domain.Game, error) {
	var updated domain.Game
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		current, err := loadGameTx(tx, id)
		if err != nil {
			return err
		}
		if guard != nil {
			if err := guard(current); err != nil {
				return err
			}
		}
		if patch.UpdatedAt == nil {
			now := nowISO(time.Now())
			patch.UpdatedAt = &now
		}
		next, err := domain.ApplyPatch(current, patch)
		if err != nil {
			return err
		}
		if err := upsertGameTx(tx, next); err != nil {
			return err
		}
		// Reload so bookshelfIds only keep valid shelves present in SQLite.
		reloaded, err := loadGameTx(tx, id)
		if err != nil {
			return err
		}
		updated = reloaded
		return nil
	})
	return updated, err
}

// StartSession records the active running session metadata on a game atomically.
func (r *Repository) StartSession(ctx context.Context, gameID, sessionID, startedAt string) error {
	if strings.TrimSpace(sessionID) == "" {
		return domain.NewError(domain.ErrValidation, "会话 ID 不能为空")
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		g, err := loadGameTx(tx, gameID)
		if err != nil {
			return err
		}
		if g.CurrentSessionID != nil && strings.TrimSpace(*g.CurrentSessionID) != "" && *g.CurrentSessionID != sessionID {
			return domain.NewError(domain.ErrConflict, "当前游戏已有正在进行的计时会话 ("+*g.CurrentSessionID+")，拒绝覆盖")
		}
		if g.CurrentSessionID != nil && *g.CurrentSessionID == sessionID {
			return nil
		} // Keep already confirmed observations on resume.
		state := domain.MonitoringRunning
		zero := int64(0)
		g.CurrentSessionID = &sessionID
		g.CurrentSessionStartedAt = &startedAt
		g.CurrentSessionObservedSecs = &zero
		g.CurrentSessionObservedAt = &startedAt
		g.CurrentSessionMonitoring = &state
		return upsertGameTx(tx, g)
	})
}

// UpdateSessionObservation updates monotonic observed seconds and monitoring state.
func (r *Repository) UpdateSessionObservation(
	ctx context.Context,
	gameID, sessionID string,
	observedSeconds int64,
	observedAt string,
	state domain.MonitoringState,
) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		g, err := loadGameTx(tx, gameID)
		if err != nil {
			return err
		}
		if g.CurrentSessionID == nil || *g.CurrentSessionID != sessionID {
			return domain.NewError(domain.ErrConflict, "当前会话 ID 不匹配")
		}
		g.CurrentSessionObservedSecs = &observedSeconds
		g.CurrentSessionObservedAt = &observedAt
		g.CurrentSessionMonitoring = &state
		return upsertGameTx(tx, g)
	})
}

// CompleteSession atomically commits a completed play session, increments playCount
// and totalPlaySeconds, updates lastPlayedAt, and clears active session state
// without disturbing playTimeAdjustmentSeconds.
func (r *Repository) CompleteSession(ctx context.Context, gameID string, session domain.PlaySession) (domain.Game, error) {
	var updated domain.Game
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		g, err := loadGameTx(tx, gameID)
		if err != nil {
			return err
		}
		if g.CurrentSessionID != nil && strings.TrimSpace(*g.CurrentSessionID) != "" {
			if strings.TrimSpace(session.SessionID) == "" || *g.CurrentSessionID != session.SessionID {
				return domain.NewError(domain.ErrConflict, "结束计时失败：当前活动会话 ID 不匹配")
			}
		}
		if strings.TrimSpace(session.SessionID) == "" {
			session.SessionID = newUUID()
		}
		for _, existing := range g.Sessions {
			if existing.SessionID == session.SessionID {
				return domain.NewError(domain.ErrConflict, "该计时会话已结算，禁止重复写入")
			}
		}
		if session.DurationSeconds < 0 {
			session.DurationSeconds = 0
		}
		g.PlayCount++
		g.TotalPlaySeconds += session.DurationSeconds
		endedAt := session.EndedAt
		g.LastPlayedAt = &endedAt
		g.UpdatedAt = nowISO(time.Now())
		g.CurrentSessionID = nil
		g.CurrentSessionStartedAt = nil
		g.CurrentSessionObservedSecs = nil
		g.CurrentSessionObservedAt = nil
		g.CurrentSessionMonitoring = nil
		g.Sessions = append(g.Sessions, session)
		if err := upsertGameTx(tx, g); err != nil {
			return err
		}
		updated = g
		return nil
	})
	return updated, err
}

// ClearActiveSession clears in-flight session tracking fields on a game.
func (r *Repository) ClearActiveSession(ctx context.Context, gameID string) error {
	return r.clearActiveSession(ctx, gameID, "")
}

// ClearActiveSessionForID clears in-flight session tracking fields only when the active session ID matches sessionID.
func (r *Repository) ClearActiveSessionForID(ctx context.Context, gameID, sessionID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return domain.NewError(domain.ErrValidation, "清理会话状态时会话 ID 不能为空")
	}
	return r.clearActiveSession(ctx, gameID, sessionID)
}

func (r *Repository) clearActiveSession(ctx context.Context, gameID, expectedSessionID string) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		g, err := loadGameTx(tx, gameID)
		if err != nil {
			return err
		}
		if expectedSessionID != "" {
			if g.CurrentSessionID == nil || strings.TrimSpace(*g.CurrentSessionID) == "" {
				return nil
			}
			if *g.CurrentSessionID != expectedSessionID {
				return domain.NewError(domain.ErrConflict, "清理会话状态失败：当前活动会话 ID 不匹配")
			}
		}
		g.CurrentSessionID = nil
		g.CurrentSessionStartedAt = nil
		g.CurrentSessionObservedSecs = nil
		g.CurrentSessionObservedAt = nil
		g.CurrentSessionMonitoring = nil
		return upsertGameTx(tx, g)
	})
}

// ApplyPlayTimeAdjustment sets or clears a manual play-time offset without
// altering totalPlaySeconds, playCount, lastPlayedAt, or sessions.
func (r *Repository) ApplyPlayTimeAdjustment(
	ctx context.Context,
	gameID string,
	targetSeconds *int64,
	clear bool,
	now time.Time,
) (PlayTimeAdjustmentResult, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var res PlayTimeAdjustmentResult
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		g, err := loadGameTx(tx, gameID)
		if err != nil {
			if code, ok := domain.ErrorCodeOf(err); ok && code == domain.ErrNotFound {
				res = PlayTimeAdjustmentResult{OK: false, Reason: "not-found", Message: "找不到指定游戏"}
				return nil
			}
			return err
		}
		if g.CurrentSessionStartedAt != nil && strings.TrimSpace(*g.CurrentSessionStartedAt) != "" {
			res = PlayTimeAdjustmentResult{OK: false, Reason: "running", Message: "游戏正在运行中，无法修改游玩时长"}
			return nil
		}

		nowStr := nowISO(now)
		if clear {
			zero := int64(0)
			g.PlayTimeAdjustmentSeconds = &zero
			g.PlayTimeAdjustmentUpdatedAt = &nowStr
			if err := upsertGameTx(tx, g); err != nil {
				return err
			}
			res = PlayTimeAdjustmentResult{
				OK:                true,
				Game:              g,
				AdjustmentSeconds: 0,
				Cleared:           true,
			}
			return nil
		}

		if targetSeconds == nil || *targetSeconds < 0 {
			res = PlayTimeAdjustmentResult{OK: false, Reason: "invalid-target", Message: "目标游玩时长必须是非负整数"}
			return nil
		}
		if *targetSeconds > MaxAdjustmentSeconds {
			res = PlayTimeAdjustmentResult{OK: false, Reason: "out-of-range", Message: "目标游玩时长超出允许范围"}
			return nil
		}

		automatic := g.TotalPlaySeconds
		if automatic < 0 {
			automatic = 0
		}
		adjustment := *targetSeconds - automatic
		if math.Abs(float64(adjustment)) > float64(MaxAdjustmentSeconds) {
			res = PlayTimeAdjustmentResult{OK: false, Reason: "out-of-range", Message: "时长修正偏移超出允许范围"}
			return nil
		}

		g.PlayTimeAdjustmentSeconds = &adjustment
		g.PlayTimeAdjustmentUpdatedAt = &nowStr
		if err := upsertGameTx(tx, g); err != nil {
			return err
		}
		res = PlayTimeAdjustmentResult{
			OK:                true,
			Game:              g,
			AdjustmentSeconds: adjustment,
			Cleared:           false,
		}
		return nil
	})
	return res, err
}
