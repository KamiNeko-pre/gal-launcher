package session

import (
	"context"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
)

// SessionStore abstracts atomic library persistence for active and completed sessions.
type SessionStore interface {
	ListGames(ctx context.Context) ([]domain.Game, error)
	StartSession(ctx context.Context, gameID, sessionID, startedAt string) error
	UpdateSessionObservation(ctx context.Context, gameID, sessionID string, observedSeconds int64, observedAt string, state domain.MonitoringState) error
	CompleteSession(ctx context.Context, gameID string, session domain.PlaySession) (domain.Game, error)
	ClearActiveSession(ctx context.Context, gameID string) error
	ClearActiveSessionForID(ctx context.Context, gameID, sessionID string) error
}

// ManagerConfig configures clocks, persistence, and callbacks for Manager.
type ManagerConfig struct {
	Store               SessionStore
	Journal             JournalStore
	Snapshot            SnapshotProvider
	Clock               Clock
	InitialPollDelay    time.Duration
	PollInterval        time.Duration
	ExitRecheckInterval time.Duration
	OnObserved          func(domain.SessionObservation)
	OnEnded             func(domain.PlaySessionEndedEvent)
	OnSaveFailed        func(gameID, sessionID string, durationSeconds int64, err error)
	OnSnapshotWarning   func(sessionID, stage string, err error)
	OnISORelease        func(leaseID string)
	ISOLeaseProof       func(leaseID string) (string, string)
	RestoreISOLease     func(leaseID, imagePath, token string)
	// OnISOLeaseRetained fires instead of OnISORelease when a session ends without proof that
	// its processes exited (force-ending a frozen session); wire it to iso.RetainUncertain.
	OnISOLeaseRetained func(leaseID string)
}

// ActiveSession holds live runtime state for one monitored game session.
type ActiveSession struct {
	GameID            string
	SessionID         string
	StartedAt         string
	MonitorRoot       string
	TrackedIdentities []domain.ProcessIdentity
	TrackPlayTime     bool
	ISOLeaseID        string
	Timer             *TimerState
	EmptyChecks       int
	FreezeReason      string
	cancel            context.CancelFunc
	finishing         bool
	retainISOLease    bool
}

// StartParams configures starting or resuming a monitored play session.
type StartParams struct {
	GameID                string
	SessionID             string
	StartedAt             string
	MonitorRoot           string
	TrackedIdentities     []domain.ProcessIdentity
	AccruedSecondsAtStart int64
	TrackPlayTime         bool
	ISOLeaseID            string
	HadJournal            bool
	InitialDelay          time.Duration
	// StartFrozenReason resumes the session in MonitoringFrozen (billing stopped at the
	// recovered total) when process liveness could not be determined during recovery.
	StartFrozenReason string
}

func (m *Manager) withLeaseProof(snap SessionSnapshot) SessionSnapshot {
	if snap.ISOLeaseID != "" && m.cfg.ISOLeaseProof != nil {
		snap.ISOImagePath, snap.ISOAttachmentToken = m.cfg.ISOLeaseProof(snap.ISOLeaseID)
	}
	return snap
}

// Manager tracks active play sessions using monotonic time and continuous process-tree attribution.
type Manager struct {
	registration sync.Mutex // serialize persisted registration, startup recovery and shutdown
	closed       bool
	cfg          ManagerConfig
	mu           sync.Mutex
	active       map[string]*ActiveSession
	reserved     map[string]struct{}
	wg           sync.WaitGroup
}

// NewManager constructs a session Manager with safe defaults.
func NewManager(cfg ManagerConfig) *Manager {
	if cfg.Clock == nil {
		cfg.Clock = NewRealClock()
	}
	if cfg.Snapshot == nil {
		cfg.Snapshot = Win32SnapshotProvider
	}
	if cfg.InitialPollDelay <= 0 {
		cfg.InitialPollDelay = 4 * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 4 * time.Second
	}
	if cfg.ExitRecheckInterval <= 0 {
		cfg.ExitRecheckInterval = 2 * time.Second
	}
	return &Manager{
		cfg:      cfg,
		active:   make(map[string]*ActiveSession),
		reserved: make(map[string]struct{}),
	}
}

// ReserveLaunch prevents concurrent duplicate launches for gameID.
func (m *Manager) ReserveLaunch(gameID string) bool {
	if strings.TrimSpace(gameID) == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, pending := m.reserved[gameID]; pending {
		return false
	}
	for _, s := range m.active {
		if s.GameID == gameID {
			return false
		}
	}
	m.reserved[gameID] = struct{}{}
	return true
}

// ReleaseReservation releases a pre-launch reservation for gameID.
func (m *Manager) ReleaseReservation(gameID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.reserved, gameID)
}

// StartSession persists session start, writes the monotonic journal snapshot, and starts monitoring.
func (m *Manager) StartSession(ctx context.Context, params StartParams, runMonitorLoop bool) (*ActiveSession, error) {
	m.registration.Lock()
	defer m.registration.Unlock()
	return m.startSession(ctx, params, runMonitorLoop)
}

func (m *Manager) startSession(ctx context.Context, params StartParams, runMonitorLoop bool) (*ActiveSession, error) {
	if m.closed {
		return nil, domain.NewError(domain.ErrConflict, "Session manager is shutting down")
	}
	m.mu.Lock()
	existing := m.active[params.SessionID]
	m.mu.Unlock()
	if existing != nil {
		if existing.GameID != params.GameID {
			return nil, domain.NewError(domain.ErrConflict, "Session ID already in use")
		}
		return existing, nil
	}
	if strings.TrimSpace(params.GameID) == "" || strings.TrimSpace(params.SessionID) == "" {
		return nil, domain.NewError(domain.ErrValidation, "游戏或会话 ID 不能为空")
	}
	nowWall := m.cfg.Clock.NowWall()
	nowMono := m.cfg.Clock.NowMono()
	startedAt := strings.TrimSpace(params.StartedAt)
	if startedAt == "" {
		startedAt = nowWall.Format(time.RFC3339Nano)
	}
	startedWall, parseErr := time.Parse(time.RFC3339Nano, startedAt)
	if parseErr != nil {
		startedWall = nowWall
	}

	var prevSnap *SessionSnapshot
	if m.cfg.Journal != nil {
		if params.HadJournal {
			if existing, rErr := m.cfg.Journal.ReadAll(); rErr == nil {
				if s, ok := existing[params.SessionID]; ok {
					cp := s
					prevSnap = &cp
				}
			}
		}
		snap := SessionSnapshot{
			GameID:            params.GameID,
			SessionID:         params.SessionID,
			StartedAt:         startedAt,
			MonitorRoot:       params.MonitorRoot,
			TrackedIdentities: append([]domain.ProcessIdentity(nil), params.TrackedIdentities...),
			SnapshotSeconds:   max64(0, params.AccruedSecondsAtStart),
			SnapshotClock:     SnapshotClockVersion,
			SnapshotAt:        nowWall.Format(time.RFC3339Nano),
			ISOLeaseID:        params.ISOLeaseID,
			TrackPlayTime:     params.TrackPlayTime,
		}
		if err := m.cfg.Journal.Upsert(m.withLeaseProof(snap)); err != nil {
			return nil, err
		}
	}

	if m.cfg.Store != nil {
		if err := m.cfg.Store.StartSession(ctx, params.GameID, params.SessionID, startedAt); err != nil {
			if m.cfg.Journal != nil {
				if !params.HadJournal {
					_ = m.cfg.Journal.Remove(params.SessionID)
				} else if prevSnap != nil {
					_ = m.cfg.Journal.Upsert(*prevSnap)
				}
			}
			return nil, err
		}
	}

	timer := NewTimerState(startedWall, nowMono, params.AccruedSecondsAtStart)
	if !params.TrackPlayTime {
		timer.State = domain.MonitoringUntracked
	}
	if params.StartFrozenReason != "" {
		timer.ApplyUnknownFreeze(nowWall, nowMono)
	}
	sessCtx, cancel := context.WithCancel(context.Background())
	sess := &ActiveSession{
		GameID:            params.GameID,
		SessionID:         params.SessionID,
		StartedAt:         startedAt,
		MonitorRoot:       params.MonitorRoot,
		TrackedIdentities: append([]domain.ProcessIdentity(nil), params.TrackedIdentities...),
		TrackPlayTime:     params.TrackPlayTime,
		ISOLeaseID:        params.ISOLeaseID,
		Timer:             timer,
		FreezeReason:      params.StartFrozenReason,
		cancel:            cancel,
	}

	m.mu.Lock()
	m.active[params.SessionID] = sess
	m.mu.Unlock()

	if runMonitorLoop {
		delay := params.InitialDelay
		if delay <= 0 {
			delay = m.cfg.InitialPollDelay
		}
		m.wg.Add(1)
		go m.monitorLoop(sessCtx, params.SessionID, delay)
	}
	return sess, nil
}

func (m *Manager) monitorLoop(ctx context.Context, sessionID string, initialDelay time.Duration) {
	defer m.wg.Done()
	delay := initialDelay
	for {
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		outcome, _ := m.PollSessionOnce(ctx, sessionID)
		switch outcome {
		case "finished", "missing":
			return
		case "exit_candidate":
			delay = m.cfg.ExitRecheckInterval
		default:
			delay = m.cfg.PollInterval
		}
	}
}

// ForceEndSession ends a frozen or running session explicitly at its last evidenced monotonic reading.
// Ending a frozen session never dismounts its ISO: liveness is unknown, so the lease is retained.
func (m *Manager) ForceEndSession(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	if sess, ok := m.active[sessionID]; ok && sess.Timer.State == domain.MonitoringFrozen {
		sess.retainISOLease = true
	}
	m.mu.Unlock()
	return m.FinishSession(ctx, sessionID)
}

// ShutdownSnapshot saves current monotonic durations for all active sessions prior to app quit
// and stops polling loops cleanly.
func (m *Manager) ShutdownSnapshot() error {
	m.registration.Lock()
	defer m.registration.Unlock()
	m.closed = true
	m.mu.Lock()
	items := make([]*ActiveSession, 0, len(m.active))
	for _, s := range m.active {
		items = append(items, s)
	}
	m.mu.Unlock()

	var firstErr error
	nowWall := m.cfg.Clock.NowWall()
	nowMono := m.cfg.Clock.NowMono()
	for _, s := range items {
		m.mu.Lock()
		secs := s.Timer.MeasureSeconds(nowMono)
		if !s.TrackPlayTime {
			secs = 0
		}
		snap := SessionSnapshot{
			GameID:            s.GameID,
			SessionID:         s.SessionID,
			StartedAt:         s.StartedAt,
			MonitorRoot:       s.MonitorRoot,
			TrackedIdentities: append([]domain.ProcessIdentity(nil), s.TrackedIdentities...),
			SnapshotSeconds:   secs,
			SnapshotClock:     SnapshotClockVersion,
			SnapshotAt:        nowWall.Format(time.RFC3339Nano),
			ISOLeaseID:        s.ISOLeaseID,
			TrackPlayTime:     s.TrackPlayTime,
		}
		if s.cancel != nil {
			s.cancel()
		}
		m.mu.Unlock()

		if m.cfg.Journal != nil {
			if err := m.cfg.Journal.Upsert(m.withLeaseProof(snap)); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	m.wg.Wait()
	return firstErr
}

// HasActiveSessionForLease reports whether any non-completed active session owns isoLeaseID.
func (m *Manager) HasActiveSessionForLease(isoLeaseID string) bool {
	if strings.TrimSpace(isoLeaseID) == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.active {
		if s.ISOLeaseID == isoLeaseID && (s.Timer.Completion == nil || s.retainISOLease) {
			return true
		}
	}
	return false
}

// ActiveISOLeaseIDs returns all ISO lease IDs currently held by active sessions.
func (m *Manager) ActiveISOLeaseIDs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for _, s := range m.active {
		if s.ISOLeaseID != "" && (s.Timer.Completion == nil || s.retainISOLease) {
			ids = append(ids, s.ISOLeaseID)
		}
	}
	return ids
}

// ActiveSessions returns a snapshot of all currently active or finishing session game/session IDs.
func (m *Manager) ActiveSessions() []domain.SessionObservation {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.active) == 0 {
		return nil
	}
	nowWall := m.cfg.Clock.NowWall()
	nowMono := m.cfg.Clock.NowMono()
	out := make([]domain.SessionObservation, 0, len(m.active))
	for _, s := range m.active {
		secs := s.Timer.MeasureSeconds(nowMono)
		state := s.Timer.State
		reason := ""
		if state == domain.MonitoringFrozen {
			reason = s.FreezeReason
			if s.Timer.HasFrozen {
				nowWall = s.Timer.FrozenWall
			}
		}
		out = append(out, buildObservation(s.GameID, s.SessionID, s.TrackPlayTime, state, secs, nowWall, reason))
	}
	return out
}

// Observation returns a live SessionObservation snapshot for gameID if currently active.
func (m *Manager) Observation(gameID string) (domain.SessionObservation, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.active {
		if s.GameID != gameID {
			continue
		}
		nowWall := m.cfg.Clock.NowWall()
		nowMono := m.cfg.Clock.NowMono()
		secs := s.Timer.MeasureSeconds(nowMono)
		state := s.Timer.State
		reason := ""
		if s.Timer.State == domain.MonitoringFrozen {
			reason = s.FreezeReason
			if s.Timer.HasFrozen {
				nowWall = s.Timer.FrozenWall
			}
		}
		return buildObservation(s.GameID, s.SessionID, s.TrackPlayTime, state, secs, nowWall, reason), true
	}
	return domain.SessionObservation{}, false
}

func buildObservation(
	gameID, sessionID string,
	trackPlayTime bool,
	state domain.MonitoringState,
	secs int64,
	observedWall time.Time,
	reason string,
) domain.SessionObservation {
	if !trackPlayTime {
		state = domain.MonitoringUntracked
		secs = 0
	}
	return domain.SessionObservation{
		GameID:     gameID,
		SessionID:  sessionID,
		Seconds:    secs,
		ObservedAt: observedWall.UTC().Format(time.RFC3339Nano),
		State:      state,
		Reason:     reason,
	}
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
