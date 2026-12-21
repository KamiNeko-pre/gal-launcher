package session

import (
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

const (
	// MaxAdjustmentSeconds matches legacy play-time-adjustment.cjs (100 years).
	MaxAdjustmentSeconds int64 = 100 * 365 * 24 * 3600
)

// PlayTimeAdjustmentOutcome represents the pure calculation result of applying or clearing
// a manual play-time adjustment while leaving automatic totals and session history intact.
type PlayTimeAdjustmentOutcome struct {
	OK                bool        `json:"ok"`
	Reason            string      `json:"reason,omitempty"`
	Message           string      `json:"message,omitempty"`
	Game              domain.Game `json:"game,omitempty"`
	AdjustmentSeconds int64       `json:"adjustmentSeconds"`
	Cleared           bool        `json:"cleared"`
}

// DisplaySeconds computes the user-visible total play seconds:
// max(0, automaticTotal + adjustment + liveObservedSeconds).
func DisplaySeconds(game domain.Game, liveObservedSeconds int64) int64 {
	auto := game.TotalPlaySeconds
	if auto < 0 {
		auto = 0
	}
	var adj int64
	if game.PlayTimeAdjustmentSeconds != nil {
		adj = *game.PlayTimeAdjustmentSeconds
	}
	if liveObservedSeconds < 0 {
		liveObservedSeconds = 0
	}
	total := auto + adj + liveObservedSeconds
	if total < 0 {
		return 0
	}
	return total
}

// ComputePlayTimeAdjustment updates PlayTimeAdjustmentSeconds relative to TotalPlaySeconds
// without modifying TotalPlaySeconds, PlayCount, LastPlayedAt, or Sessions.
// Clearing restores PlayTimeAdjustmentSeconds to 0 so the exact automatic total reappears.
func ComputePlayTimeAdjustment(game domain.Game, targetSeconds int64, clear bool, now time.Time) PlayTimeAdjustmentOutcome {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if game.CurrentSessionStartedAt != nil && strings.TrimSpace(*game.CurrentSessionStartedAt) != "" {
		return PlayTimeAdjustmentOutcome{
			OK:      false,
			Reason:  "running",
			Message: "游戏正在运行中，无法修改游玩时长",
		}
	}

	nowStr := now.UTC().Format(time.RFC3339Nano)
	next := game
	if clear {
		zero := int64(0)
		next.PlayTimeAdjustmentSeconds = &zero
		next.PlayTimeAdjustmentUpdatedAt = &nowStr
		return PlayTimeAdjustmentOutcome{
			OK:                true,
			Game:              next,
			AdjustmentSeconds: 0,
			Cleared:           true,
		}
	}

	if targetSeconds < 0 {
		return PlayTimeAdjustmentOutcome{
			OK:      false,
			Reason:  "invalid-target",
			Message: "目标游玩时长必须是非负整数",
		}
	}
	if targetSeconds > MaxAdjustmentSeconds {
		return PlayTimeAdjustmentOutcome{
			OK:      false,
			Reason:  "out-of-range",
			Message: "目标游玩时长超出允许范围",
		}
	}

	auto := game.TotalPlaySeconds
	if auto < 0 {
		auto = 0
	}
	adjustment := targetSeconds - auto
	if adjustment > MaxAdjustmentSeconds || adjustment < -MaxAdjustmentSeconds {
		return PlayTimeAdjustmentOutcome{
			OK:      false,
			Reason:  "out-of-range",
			Message: "时长修正偏移超出允许范围",
		}
	}

	next.PlayTimeAdjustmentSeconds = &adjustment
	next.PlayTimeAdjustmentUpdatedAt = &nowStr
	return PlayTimeAdjustmentOutcome{
		OK:                true,
		Game:              next,
		AdjustmentSeconds: adjustment,
		Cleared:           false,
	}
}
