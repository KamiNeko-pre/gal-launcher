package session

import (
	"context"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

// RecoveryReport summarizes crash-recovered and resumed sessions on startup.
type RecoveryReport struct {
	RecoveredSessions []domain.RecoveredSession `json:"recoveredSessions,omitempty"`
	ResumedGameIDs    []string                  `json:"resumedGameIds,omitempty"`
	JournalDamaged    bool                      `json:"journalDamaged,omitempty"`
	JournalError      string                    `json:"journalError,omitempty"`
}

// RecoverSessions inspects persisted active session markers and monotonic journal snapshots.
// It resumes still-running games via (PID, CreationTime) without adding wall-clock gap time,
// and recovers terminated games strictly using the last confirmed monotonic snapshot (never
// backfilling unmeasured wall-clock gaps).
func (m *Manager) RecoverSessions(ctx context.Context, runMonitorLoops bool) (RecoveryReport, error) {
	m.registration.Lock()
	defer m.registration.Unlock()
	if m.closed || m.cfg.Store == nil {
		return RecoveryReport{}, nil
	}
	games, err := m.cfg.Store.ListGames(ctx)
	if err != nil {
		return RecoveryReport{}, err
	}

	var report RecoveryReport
	journal := map[string]SessionSnapshot{}
	if m.cfg.Journal != nil {
		loaded, jErr := m.cfg.Journal.ReadAll()
		if jErr != nil {
			// Keep running recovery safely without overwriting or backfilling from wall clock.
			report.JournalDamaged = true
			report.JournalError = jErr.Error()
		}
		if loaded != nil {
			journal = loaded
		}
	}

	// Rebuild all active leases before releasing any completed one: two games may share an ISO.
	if !report.JournalDamaged && m.cfg.RestoreISOLease != nil {
		for _, g := range games {
			if g.CurrentSessionID == nil {
				continue
			}
			e, ok := journal[*g.CurrentSessionID]
			if ok && e.GameID == g.ID && e.ISOLeaseID != "" && e.ISOAttachmentToken != "" {
				m.cfg.RestoreISOLease(e.ISOLeaseID, e.ISOImagePath, e.ISOAttachmentToken)
			}
		}
	}
	var table []domain.ProcessIdentity
	var tableErr error
	tableFetched := false
	getTable := func() ([]domain.ProcessIdentity, error) {
		if !tableFetched {
			table, tableErr = m.cfg.Snapshot()
			tableFetched = true
		}
		return table, tableErr
	}

	activeKeep := make(map[string]struct{})
	for _, g := range games {
		if g.CurrentSessionStartedAt == nil || strings.TrimSpace(*g.CurrentSessionStartedAt) == "" {
			continue
		}
		startedAt := strings.TrimSpace(*g.CurrentSessionStartedAt)
		if _, parseErr := time.Parse(time.RFC3339Nano, startedAt); parseErr != nil {
			if _, parseRFC := time.Parse(time.RFC3339, startedAt); parseRFC != nil {
				if clearErr := m.cfg.Store.ClearActiveSession(ctx, g.ID); clearErr != nil {
					return report, clearErr
				}
				continue
			}
		}

		sid := ""
		if g.CurrentSessionID != nil {
			sid = strings.TrimSpace(*g.CurrentSessionID)
		}
		if sid == "" {
			if clearErr := m.cfg.Store.ClearActiveSession(ctx, g.ID); clearErr != nil {
				return report, clearErr
			}
			report.RecoveredSessions = append(report.RecoveredSessions, domain.RecoveredSession{
				GameID:          g.ID,
				Title:           g.Title,
				DurationSeconds: 0,
			})
			continue
		}

		m.mu.Lock()
		existing := m.active[sid]
		m.mu.Unlock()
		if existing != nil {
			activeKeep[sid] = struct{}{}
			continue
		}
		entry, hasJournal := journal[sid]
		if !hasJournal && report.JournalDamaged {
			// Missing from a partial result is not evidence of an absent session.
			continue
		}
		if !hasJournal && g.CurrentSessionObservedSecs != nil && *g.CurrentSessionObservedSecs > 0 {
			entry = SessionSnapshot{GameID: g.ID, SessionID: sid, StartedAt: startedAt, SnapshotClock: SnapshotClockVersion, SnapshotSeconds: *g.CurrentSessionObservedSecs, TrackPlayTime: true, legacyEvidenceOnly: true}
			hasJournal = true
		}
		if !hasJournal {
			// No monotonic snapshot: a launch timestamp proves launch occurred, never that
			// the game ran across an offline gap. Preserve existing totals untouched.
			if clearErr := m.cfg.Store.ClearActiveSessionForID(ctx, g.ID, sid); clearErr != nil {
				return report, clearErr
			}
			report.RecoveredSessions = append(report.RecoveredSessions, domain.RecoveredSession{
				GameID:          g.ID,
				Title:           g.Title,
				DurationSeconds: 0,
			})
			continue
		}

		confirmedSeconds := int64(0)
		if entry.SnapshotClock == SnapshotClockVersion && entry.SnapshotSeconds > 0 {
			confirmedSeconds = entry.SnapshotSeconds
		}

		if g.CurrentSessionObservedSecs != nil && entry.TrackPlayTime && *g.CurrentSessionObservedSecs > confirmedSeconds {
			confirmedSeconds = *g.CurrentSessionObservedSecs
		}
		sel := ProcessSelection{State: ObservationKnown}
		if !entry.legacyEvidenceOnly {
			snapTable, snapErr := getTable()
			sel = SelectSessionProcesses(entry.TrackedIdentities, snapTable, snapErr)
		}
		track := entry.TrackPlayTime || entry.SnapshotClock == ""
		liveKnown := sel.State == ObservationKnown && len(sel.LivePIDs) > 0
		if liveKnown || sel.State == ObservationUnknown {
			params := StartParams{
				GameID:                g.ID,
				SessionID:             sid,
				StartedAt:             startedAt,
				MonitorRoot:           entry.MonitorRoot,
				TrackedIdentities:     sel.Identities,
				AccruedSecondsAtStart: confirmedSeconds,
				TrackPlayTime:         track,
				ISOLeaseID:            entry.ISOLeaseID,
				HadJournal:            true,
				InitialDelay:          m.cfg.PollInterval,
			}
			if !liveKnown {
				// Liveness is unknown (snapshot failed / identity unreadable): never end a possibly
				// running game or drop its ISO lease. Resume frozen at the confirmed total.
				params.TrackedIdentities = entry.TrackedIdentities
				params.StartFrozenReason = sel.Reason
			}
			if _, startErr := m.startSession(ctx, params, runMonitorLoops); startErr != nil {
				return report, startErr
			}
			activeKeep[sid] = struct{}{}
			report.ResumedGameIDs = append(report.ResumedGameIDs, g.ID)
			continue
		}

		endedAt := strings.TrimSpace(entry.SnapshotAt)
		if endedAt == "" {
			endedAt = startedAt
		}
		recoveredSeconds := confirmedSeconds
		if track {
			if _, err := m.cfg.Store.CompleteSession(ctx, g.ID, domain.PlaySession{
				SessionID:       sid,
				StartedAt:       startedAt,
				EndedAt:         endedAt,
				DurationSeconds: confirmedSeconds,
			}); err != nil {
				return report, err
			}
		} else {
			// Untracked sessions never record history or increment PlayCount.
			recoveredSeconds = 0
			if err := m.cfg.Store.ClearActiveSessionForID(ctx, g.ID, sid); err != nil {
				return report, err
			}
		}
		if !report.JournalDamaged && entry.ISOLeaseID != "" && entry.ISOAttachmentToken != "" && m.cfg.OnISORelease != nil {
			m.cfg.OnISORelease(entry.ISOLeaseID)
		}
		if m.cfg.Journal != nil && !report.JournalDamaged {
			if remErr := m.cfg.Journal.Remove(sid); remErr != nil && m.cfg.OnSnapshotWarning != nil {
				m.cfg.OnSnapshotWarning(sid, "recovery-journal-remove", remErr)
			}
		}
		report.RecoveredSessions = append(report.RecoveredSessions, domain.RecoveredSession{
			GameID:          g.ID,
			Title:           g.Title,
			DurationSeconds: recoveredSeconds,
		})
	}

	if m.cfg.Journal != nil && !report.JournalDamaged {
		if pruneErr := m.cfg.Journal.PruneExcept(activeKeep); pruneErr != nil && m.cfg.OnSnapshotWarning != nil {
			m.cfg.OnSnapshotWarning("", "recovery-journal-prune", pruneErr)
		}
	}
	return report, nil
}
