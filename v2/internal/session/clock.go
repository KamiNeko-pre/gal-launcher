package session

import (
	"math"
	"time"

	"gal-launcher-v2/internal/domain"
)

// Clock provides both UTC wall timestamps (for display/audit metadata) and monotonic
// elapsed readings (for duration billing immune to NTP jumps or sleep skew).
type Clock interface {
	NowWall() time.Time
	NowMono() time.Duration
}

// RealClock implements Clock using Go's runtime monotonic clock anchored at creation.
type RealClock struct {
	origin time.Time
}

// NewRealClock constructs a RealClock anchored to the monotonic clock at construction time.
func NewRealClock() *RealClock {
	return &RealClock{origin: time.Now()}
}

func (c *RealClock) NowWall() time.Time {
	return time.Now().UTC()
}

func (c *RealClock) NowMono() time.Duration {
	if c == nil || c.origin.IsZero() {
		return 0
	}
	// time.Since reads the monotonic clock component of c.origin.
	return time.Since(c.origin)
}

// Completion captures the immutable billed end state of a play session.
type Completion struct {
	EndedAt            string `json:"endedAt"`
	EndedWall          time.Time
	DurationSeconds    int64 `json:"durationSeconds"`
	MonitorInterrupted bool  `json:"monitorInterrupted"`
}

// TimerState holds monotonic-clock billing state for a single active or frozen session.
type TimerState struct {
	StartedWall           time.Time
	StartedMono           time.Duration
	AccruedSecondsAtStart int64

	State                 domain.MonitoringState
	LastObservedWall      time.Time
	LastObservedMono      time.Duration
	LastObservedSeconds   int64
	HasLastObserved       bool

	FrozenWall            time.Time
	FrozenMono            time.Duration
	HasFrozen             bool
	UnknownStreak         int
	UnobservedSeconds     int64
	LastUnknownGapSeconds int64

	ExitCandidateWall     time.Time
	ExitCandidateMono     time.Duration
	HasExitCandidate      bool

	Completion            *Completion
}

// NewTimerState initializes monotonic session timing anchored at startedMono.
func NewTimerState(startedWall time.Time, startedMono time.Duration, accruedSecondsAtStart int64) *TimerState {
	if accruedSecondsAtStart < 0 {
		accruedSecondsAtStart = 0
	}
	return &TimerState{
		StartedWall:           startedWall.UTC(),
		StartedMono:           startedMono,
		AccruedSecondsAtStart: accruedSecondsAtStart,
		State:                 domain.MonitoringRunning,
		LastObservedWall:      startedWall.UTC(),
		LastObservedMono:      startedMono,
		LastObservedSeconds:   accruedSecondsAtStart,
		HasLastObserved:       true,
	}
}

// ElapsedRoundedSeconds returns non-negative whole seconds between startMono and endMono.
func ElapsedRoundedSeconds(startMono, endMono time.Duration) int64 {
	diff := endMono - startMono
	if diff <= 0 {
		return 0
	}
	return int64(math.Round(diff.Seconds()))
}

// ApplyUnknownFreeze freezes billing at the provided boundary (usually the last positive
// observation) and keeps that boundary fixed across repeated unknown checks.
func (t *TimerState) ApplyUnknownFreeze(boundaryWall time.Time, boundaryMono time.Duration) domain.MonitoringState {
	t.UnknownStreak++
	if t.State == domain.MonitoringFrozen {
		return t.State
	}
	t.State = domain.MonitoringFrozen
	t.FrozenWall = boundaryWall.UTC()
	t.FrozenMono = boundaryMono
	t.HasFrozen = true
	return t.State
}

// ResumeFromFreeze resumes billing once process evidence returns, subtracting the entire
// blind gap from future completion math so unobserved time is never billed.
func (t *TimerState) ResumeFromFreeze(nowWall time.Time, nowMono time.Duration) domain.MonitoringState {
	if t.State != domain.MonitoringFrozen {
		if t.State == "" {
			t.State = domain.MonitoringRunning
		}
		return t.State
	}
	var gap int64
	if t.HasFrozen {
		gap = ElapsedRoundedSeconds(t.FrozenMono, nowMono)
	}
	t.UnobservedSeconds += gap
	t.LastUnknownGapSeconds = gap
	t.State = domain.MonitoringRunning
	t.UnknownStreak = 0
	t.HasFrozen = false
	t.FrozenWall = time.Time{}
	t.FrozenMono = 0
	return t.State
}

// RecordObservation updates the latest positive observation timestamps and returns billed seconds.
func (t *TimerState) RecordObservation(nowWall time.Time, nowMono time.Duration) int64 {
	t.HasExitCandidate = false
	t.ExitCandidateWall = time.Time{}
	t.ExitCandidateMono = 0
	t.ResumeFromFreeze(nowWall, nowMono)
	secs := t.MeasureSeconds(nowMono)
	t.LastObservedWall = nowWall.UTC()
	t.LastObservedMono = nowMono
	t.LastObservedSeconds = secs
	t.HasLastObserved = true
	return secs
}

// MeasureSeconds computes currently evidenced monotonic seconds without finalizing Completion.
func (t *TimerState) MeasureSeconds(nowMono time.Duration) int64 {
	endMono := nowMono
	if t.State == domain.MonitoringFrozen && t.HasFrozen {
		endMono = t.FrozenMono
	}
	raw := ElapsedRoundedSeconds(t.StartedMono, endMono)
	billed := raw - t.UnobservedSeconds
	if billed < 0 {
		billed = 0
	}
	return billed + t.AccruedSecondsAtStart
}

// FreezeCompletion finalizes and freezes the session completion idempotently across retries.
func (t *TimerState) FreezeCompletion(nowWall time.Time, nowMono time.Duration) Completion {
	if t.Completion != nil {
		return *t.Completion
	}
	endWall := nowWall.UTC()
	endMono := nowMono
	if t.State == domain.MonitoringFrozen && t.HasFrozen {
		endWall = t.FrozenWall
		endMono = t.FrozenMono
	}
	raw := ElapsedRoundedSeconds(t.StartedMono, endMono)
	billed := raw - t.UnobservedSeconds
	if billed < 0 {
		billed = 0
	}
	duration := billed + t.AccruedSecondsAtStart
	c := Completion{
		EndedAt:            endWall.Format(time.RFC3339Nano),
		EndedWall:          endWall,
		DurationSeconds:    duration,
		MonitorInterrupted: t.State == domain.MonitoringFrozen || t.UnobservedSeconds > 0,
	}
	t.Completion = &c
	return c
}
