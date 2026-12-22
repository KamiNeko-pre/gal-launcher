package session

import (
	"context"
	"time"

	"gal-launcher-v2/internal/domain"
)

// PollSessionOnce performs one deterministic process-tree poll and updates monotonic state.
func (m *Manager) PollSessionOnce(ctx context.Context, sessionID string) (string, error) {
	m.mu.Lock()
	sess, ok := m.active[sessionID]
	if !ok {
		m.mu.Unlock()
		return "missing", nil
	}
	identities := append([]domain.ProcessIdentity(nil), sess.TrackedIdentities...)
	alreadyCompleted := sess.Timer.Completion != nil
	m.mu.Unlock()

	if alreadyCompleted {
		return m.pollFinish(ctx, sessionID)
	}

	table, snapErr := m.cfg.Snapshot()
	sel := SelectSessionProcesses(identities, table, snapErr)
	nowWall := m.cfg.Clock.NowWall()
	nowMono := m.cfg.Clock.NowMono()

	if sel.State == ObservationUnknown {
		return m.handleUnknownObservation(ctx, sessionID, nowMono, sel.Reason)
	}

	if len(sel.LivePIDs) > 0 {
		return m.handleLiveObservation(ctx, sessionID, sel.Identities, nowWall, nowMono)
	}

	m.mu.Lock()
	sess, ok = m.active[sessionID]
	if !ok {
		m.mu.Unlock()
		return "missing", nil
	}
	sess.EmptyChecks++
	if !sess.Timer.HasExitCandidate {
		sess.Timer.ExitCandidateWall = nowWall
		sess.Timer.ExitCandidateMono = nowMono
		sess.Timer.HasExitCandidate = true
	}
	readyToFinish := sess.EmptyChecks >= 2
	m.mu.Unlock()

	if readyToFinish {
		return m.pollFinish(ctx, sessionID)
	}
	return "exit_candidate", nil
}

// pollFinish maps finishSession results to monitor-loop outcomes. "finishing" means another
// caller (e.g. ForceEndSession) owns the in-flight save; the loop keeps polling so it can retry
// if that save fails, and stops once the session disappears.
func (m *Manager) pollFinish(ctx context.Context, sessionID string) (string, error) {
	started, err := m.finishSession(ctx, sessionID)
	if err != nil {
		return "save_failed", err
	}
	if !started {
		return "finishing", nil
	}
	return "finished", nil
}

func (m *Manager) handleUnknownObservation(ctx context.Context, sessionID string, nowMono time.Duration, reason string) (string, error) {
	m.mu.Lock()
	sess, ok := m.active[sessionID]
	if !ok {
		m.mu.Unlock()
		return "missing", nil
	}
	wasFrozen := sess.Timer.State == domain.MonitoringFrozen
	bWall := sess.Timer.LastObservedWall
	bMono := sess.Timer.LastObservedMono
	if !sess.Timer.HasLastObserved {
		bWall = sess.Timer.StartedWall
		bMono = sess.Timer.StartedMono
	}
	sess.Timer.ApplyUnknownFreeze(bWall, bMono)
	sess.FreezeReason = reason
	frozenSecs := sess.Timer.MeasureSeconds(nowMono)
	gameID := sess.GameID
	track := sess.TrackPlayTime
	m.mu.Unlock()

	obs := buildObservation(gameID, sessionID, track, domain.MonitoringFrozen, frozenSecs, bWall, reason)
	if !wasFrozen && m.cfg.OnObserved != nil {
		m.cfg.OnObserved(obs)
	}
	if m.cfg.Store != nil {
		if err := m.cfg.Store.UpdateSessionObservation(ctx, gameID, sessionID, obs.Seconds, obs.ObservedAt, obs.State); err != nil && m.cfg.OnSnapshotWarning != nil {
			m.cfg.OnSnapshotWarning(sessionID, "store-observation-frozen", err)
		}
	}
	return "frozen", nil
}

func (m *Manager) handleLiveObservation(
	ctx context.Context,
	sessionID string,
	identities []domain.ProcessIdentity,
	nowWall time.Time,
	nowMono time.Duration,
) (string, error) {
	m.mu.Lock()
	sess, ok := m.active[sessionID]
	if !ok {
		m.mu.Unlock()
		return "missing", nil
	}
	sess.TrackedIdentities = identities
	sess.EmptyChecks = 0
	sess.FreezeReason = ""
	secs := sess.Timer.RecordObservation(nowWall, nowMono)
	if !sess.TrackPlayTime {
		secs = 0
	}
	snap := SessionSnapshot{
		GameID:            sess.GameID,
		SessionID:         sess.SessionID,
		StartedAt:         sess.StartedAt,
		MonitorRoot:       sess.MonitorRoot,
		TrackedIdentities: append([]domain.ProcessIdentity(nil), sess.TrackedIdentities...),
		SnapshotSeconds:   secs,
		SnapshotClock:     SnapshotClockVersion,
		SnapshotAt:        nowWall.Format(time.RFC3339Nano),
		ISOLeaseID:        sess.ISOLeaseID,
		TrackPlayTime:     sess.TrackPlayTime,
	}
	gameID := sess.GameID
	track := sess.TrackPlayTime
	m.mu.Unlock()

	obs := buildObservation(gameID, sessionID, track, domain.MonitoringRunning, secs, nowWall, "")
	if m.cfg.OnObserved != nil {
		m.cfg.OnObserved(obs)
	}
	if m.cfg.Store != nil {
		if err := m.cfg.Store.UpdateSessionObservation(ctx, gameID, sessionID, obs.Seconds, obs.ObservedAt, obs.State); err != nil && m.cfg.OnSnapshotWarning != nil {
			m.cfg.OnSnapshotWarning(sessionID, "store-observation-running", err)
		}
	}
	if m.cfg.Journal != nil {
		if err := m.cfg.Journal.Upsert(m.withLeaseProof(snap)); err != nil && m.cfg.OnSnapshotWarning != nil {
			m.cfg.OnSnapshotWarning(sessionID, "journal-upsert", err)
		}
	}
	return "running", nil
}

// FinishSession finalizes the session idempotently, persists to Store BEFORE deleting the journal,
// and triggers ISO lease release after completion. A call that overlaps an in-flight finish of
// the same session is a no-op, so completion and OnEnded happen exactly once.
func (m *Manager) FinishSession(ctx context.Context, sessionID string) error {
	_, err := m.finishSession(ctx, sessionID)
	return err
}

// FinishSessionWithStatus finalizes sessionID and reports whether this call actually ran
// persistence for an active session (false if the session was missing or already finishing).
func (m *Manager) FinishSessionWithStatus(ctx context.Context, sessionID string) (bool, error) {
	return m.finishSession(ctx, sessionID)
}

// finishSession reports started=false when the session is missing or another finish is in flight.
func (m *Manager) finishSession(ctx context.Context, sessionID string) (bool, error) {
	m.mu.Lock()
	sess, ok := m.active[sessionID]
	if !ok || sess.finishing {
		m.mu.Unlock()
		return false, nil
	}
	sess.finishing = true
	endWall := m.cfg.Clock.NowWall()
	endMono := m.cfg.Clock.NowMono()
	if sess.Timer.HasExitCandidate {
		endWall = sess.Timer.ExitCandidateWall
		endMono = sess.Timer.ExitCandidateMono
	}
	completion := sess.Timer.FreezeCompletion(endWall, endMono)
	gameID := sess.GameID
	startedAt := sess.StartedAt
	track := sess.TrackPlayTime
	leaseID := sess.ISOLeaseID
	retainISO := sess.retainISOLease
	m.mu.Unlock()

	var updated domain.Game
	var err error
	if m.cfg.Store != nil {
		if track {
			updated, err = m.cfg.Store.CompleteSession(ctx, gameID, domain.PlaySession{
				SessionID:       sessionID,
				StartedAt:       startedAt,
				EndedAt:         completion.EndedAt,
				DurationSeconds: completion.DurationSeconds,
			})
		} else {
			err = m.cfg.Store.ClearActiveSessionForID(ctx, gameID, sessionID)
		}
		if err != nil {
			m.mu.Lock()
			sess.finishing = false // allow the monitor loop or the user to retry the save
			m.mu.Unlock()
			if m.cfg.OnSaveFailed != nil {
				m.cfg.OnSaveFailed(gameID, sessionID, completion.DurationSeconds, err)
			}
			return true, err
		}
	}

	m.mu.Lock()
	if cur, exists := m.active[sessionID]; exists {
		if cur.cancel != nil {
			cur.cancel()
		}
		delete(m.active, sessionID)
	}
	m.mu.Unlock()

	if m.cfg.Journal != nil {
		// Library persistence already succeeded; a stale journal prune error must not duplicate completion.
		if err := m.cfg.Journal.Remove(sessionID); err != nil && m.cfg.OnSnapshotWarning != nil {
			m.cfg.OnSnapshotWarning(sessionID, "journal-remove", err)
		}
	}
	if leaseID != "" {
		if retainISO {
			// Liveness was unknown when the session ended: keep the ISO mounted and let the
			// ISO lifecycle hold it as uncertain instead of dismounting under a running game.
			if m.cfg.OnISOLeaseRetained != nil {
				m.cfg.OnISOLeaseRetained(leaseID)
			}
		} else if m.cfg.OnISORelease != nil {
			m.cfg.OnISORelease(leaseID)
		}
	}
	if m.cfg.OnEnded != nil {
		m.cfg.OnEnded(domain.PlaySessionEndedEvent{
			GameID:           gameID,
			SessionID:        sessionID,
			StartedAt:        startedAt,
			EndedAt:          completion.EndedAt,
			DurationSeconds:  completion.DurationSeconds,
			TotalPlaySeconds: updated.TotalPlaySeconds,
			Sessions:         updated.Sessions,
		})
	}
	return true, nil
}
