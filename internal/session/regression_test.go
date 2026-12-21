package session

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func newRegressionClock() *fakeClock {
	return &fakeClock{wall: time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)}
}

func writeJournalEntry(t *testing.T, snap SessionSnapshot) *FileJournalStore {
	t.Helper()
	j := NewFileJournalStore(filepath.Join(t.TempDir(), "play-session-journal.json"))
	if err := j.Upsert(snap); err != nil {
		t.Fatal(err)
	}
	return j
}

// Trap #3: an unreadable process table during recovery must never end the session or drop its ISO lease.
func TestRecoveryUnknownSnapshotResumesFrozen(t *testing.T) {
	sid, started := "s-unknown", "2026-10-01T00:00:00Z"
	j := writeJournalEntry(t, SessionSnapshot{
		GameID: "g1", SessionID: sid, StartedAt: started,
		TrackedIdentities: []domain.ProcessIdentity{{PID: 77, CreationTime: 200}},
		SnapshotSeconds:   120, SnapshotClock: SnapshotClockVersion, SnapshotAt: "2026-10-01T00:02:00Z",
		ISOLeaseID: "lease-77", TrackPlayTime: true,
	})
	store := newMemSessionStore([]domain.Game{{ID: "g1", TotalPlaySeconds: 10, CurrentSessionID: &sid, CurrentSessionStartedAt: &started}})
	clk := newRegressionClock()
	snapErr := errors.New("toolhelp snapshot failed")
	var released []string
	mgr := NewManager(ManagerConfig{
		Store: store, Journal: j, Clock: clk,
		Snapshot:     func() ([]domain.ProcessIdentity, error) { return nil, snapErr },
		OnISORelease: func(id string) { released = append(released, id) },
	})
	rep, err := mgr.RecoverSessions(t.Context(), false)
	if err != nil {
		t.Fatalf("RecoverSessions failed: %v", err)
	}
	if len(rep.ResumedGameIDs) != 1 || len(rep.RecoveredSessions) != 0 {
		t.Fatalf("unknown liveness must resume (not end) the session, got %+v", rep)
	}
	if g := store.games["g1"]; g.PlayCount != 0 || len(g.Sessions) != 0 || g.TotalPlaySeconds != 10 {
		t.Fatalf("session must not be completed while liveness is unknown: %+v", g)
	}
	if !mgr.HasActiveSessionForLease("lease-77") || len(released) != 0 {
		t.Fatalf("ISO lease must stay owned by the frozen session (released=%v)", released)
	}
	entries, err := j.ReadAll()
	if err != nil || entries[sid].SnapshotSeconds != 120 {
		t.Fatalf("journal must keep the confirmed 120s snapshot, got %+v err=%v", entries[sid], err)
	}
	clk.Advance(10 * time.Minute)
	obs, ok := mgr.Observation("g1")
	if !ok || obs.State != domain.MonitoringFrozen || obs.Seconds != 120 || obs.Reason != "process-table-unavailable" {
		t.Fatalf("expected frozen observation at 120s with reason, got %+v", obs)
	}

	// Evidence returns: the game is still alive, billing resumes without charging the blind gap.
	mgr.cfg.Snapshot = func() ([]domain.ProcessIdentity, error) {
		return []domain.ProcessIdentity{{PID: 77, CreationTime: 200}}, nil
	}
	if outcome, err := mgr.PollSessionOnce(t.Context(), sid); err != nil || outcome != "running" {
		t.Fatalf("expected running after evidence returned, got %q err=%v", outcome, err)
	}
	clk.Advance(30 * time.Second)
	if err := mgr.ForceEndSession(t.Context(), sid); err != nil {
		t.Fatal(err)
	}
	if g := store.games["g1"]; g.TotalPlaySeconds != 10+120+30 || g.PlayCount != 1 {
		t.Fatalf("expected 160s total and one completed session, got %+v", g)
	}
	if len(released) != 1 || released[0] != "lease-77" {
		t.Fatalf("ending a running session must release its ISO lease, got %v", released)
	}
}

func TestRecoveryUntrackedExitedClearsWithoutCompleting(t *testing.T) {
	sid, started := "s-untracked", "2026-10-01T00:00:00Z"
	j := writeJournalEntry(t, SessionSnapshot{
		GameID: "g2", SessionID: sid, StartedAt: started,
		TrackedIdentities: []domain.ProcessIdentity{{PID: 42, CreationTime: 100}},
		SnapshotClock:     SnapshotClockVersion, SnapshotAt: "2026-10-01T00:05:00Z", TrackPlayTime: false,
	})
	store := newMemSessionStore([]domain.Game{{ID: "g2", TotalPlaySeconds: 50, CurrentSessionID: &sid, CurrentSessionStartedAt: &started}})
	mgr := NewManager(ManagerConfig{
		Store: store, Journal: j, Clock: newRegressionClock(),
		Snapshot: func() ([]domain.ProcessIdentity, error) { return []domain.ProcessIdentity{{PID: 4, CreationTime: 1}}, nil },
	})
	rep, err := mgr.RecoverSessions(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	g := store.games["g2"]
	if g.PlayCount != 0 || len(g.Sessions) != 0 || g.TotalPlaySeconds != 50 || g.CurrentSessionID != nil {
		t.Fatalf("untracked exited session must only clear active state, got %+v", g)
	}
	if len(rep.RecoveredSessions) != 1 || rep.RecoveredSessions[0].DurationSeconds != 0 {
		t.Fatalf("unexpected recovery report: %+v", rep)
	}
}

func TestUnreadableChildOfKnownParentFreezes(t *testing.T) {
	known := []domain.ProcessIdentity{{PID: 10, CreationTime: 100}}
	sel := SelectSessionProcesses(known, []domain.ProcessIdentity{{PID: 20, ParentPID: 10, CreationTime: 0}}, nil)
	if sel.State != ObservationUnknown || sel.Reason != "identity-unreadable" {
		t.Fatalf("unreadable child of our launcher must freeze, got %+v", sel)
	}
	// Same unreadable child, but PID 10 was reused by an unrelated process: not ours, no freeze.
	reused := []domain.ProcessIdentity{{PID: 10, CreationTime: 500}, {PID: 20, ParentPID: 10, CreationTime: 0}}
	sel = SelectSessionProcesses(known, reused, nil)
	if sel.State != ObservationKnown || len(sel.LivePIDs) != 0 {
		t.Fatalf("children of a reused parent PID must be ignored, got %+v", sel)
	}
}

func TestForceEndFrozenRetainsISOLeaseAndReportsReason(t *testing.T) {
	clk := newRegressionClock()
	var released, retained []string
	mgr := NewManager(ManagerConfig{
		Store: newMemSessionStore([]domain.Game{{ID: "g3"}}), Clock: clk,
		Snapshot:           func() ([]domain.ProcessIdentity, error) { return nil, errors.New("access denied") },
		OnISORelease:       func(id string) { released = append(released, id) },
		OnISOLeaseRetained: func(id string) { retained = append(retained, id) },
	})
	params := StartParams{
		GameID: "g3", SessionID: "s3", MonitorRoot: `C:\Games\G3`, TrackPlayTime: true, ISOLeaseID: "lease-3",
		TrackedIdentities: []domain.ProcessIdentity{{PID: 5, CreationTime: 50}},
	}
	if _, err := mgr.StartSession(t.Context(), params, false); err != nil {
		t.Fatal(err)
	}
	clk.Advance(20 * time.Second)
	if outcome, _ := mgr.PollSessionOnce(t.Context(), "s3"); outcome != "frozen" {
		t.Fatalf("expected frozen, got %q", outcome)
	}
	if obs, _ := mgr.Observation("g3"); obs.Reason != "process-table-unavailable" {
		t.Fatalf("frozen observation must carry its reason, got %+v", obs)
	}
	if err := mgr.ForceEndSession(t.Context(), "s3"); err != nil {
		t.Fatal(err)
	}
	if len(released) != 0 || len(retained) != 1 || retained[0] != "lease-3" {
		t.Fatalf("force-ending a frozen session must retain the ISO lease (released=%v retained=%v)", released, retained)
	}
}

type blockingStore struct {
	*memSessionStore
	entered chan struct{}
	unblock chan struct{}
	once    sync.Once
}

func (b *blockingStore) CompleteSession(ctx context.Context, gameID string, s domain.PlaySession) (domain.Game, error) {
	b.once.Do(func() {
		close(b.entered)
		<-b.unblock
	})
	return b.memSessionStore.CompleteSession(ctx, gameID, s)
}

func TestConcurrentFinishCompletesOnceAndRetriesAfterSaveError(t *testing.T) {
	store := &blockingStore{
		memSessionStore: newMemSessionStore([]domain.Game{{ID: "g4"}}),
		entered:         make(chan struct{}), unblock: make(chan struct{}),
	}
	var endedMu sync.Mutex
	ended := 0
	mgr := NewManager(ManagerConfig{
		Store: store, Clock: newRegressionClock(),
		OnEnded: func(domain.PlaySessionEndedEvent) { endedMu.Lock(); ended++; endedMu.Unlock() },
	})
	params := StartParams{GameID: "g4", SessionID: "s4", TrackPlayTime: true, TrackedIdentities: []domain.ProcessIdentity{{PID: 6, CreationTime: 60}}}
	if _, err := mgr.StartSession(t.Context(), params, false); err != nil {
		t.Fatal(err)
	}
	firstDone := make(chan error, 1)
	go func() { firstDone <- mgr.FinishSession(context.Background(), "s4") }()
	<-store.entered
	if err := mgr.ForceEndSession(t.Context(), "s4"); err != nil {
		t.Fatalf("overlapping finish must be a no-op, got %v", err)
	}
	close(store.unblock)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	endedMu.Lock()
	gotEnded := ended
	endedMu.Unlock()
	if g := store.games["g4"]; g.PlayCount != 1 || gotEnded != 1 {
		t.Fatalf("expected exactly one completion/OnEnded, got PlayCount=%d ended=%d", g.PlayCount, gotEnded)
	}

	// A failed save clears the in-flight guard so a later retry still completes exactly once.
	retryStore := newMemSessionStore([]domain.Game{{ID: "g5"}})
	retryStore.completeErr = errors.New("database is locked")
	mgr2 := NewManager(ManagerConfig{Store: retryStore, Clock: newRegressionClock()})
	params.GameID, params.SessionID = "g5", "s5"
	if _, err := mgr2.StartSession(t.Context(), params, false); err != nil {
		t.Fatal(err)
	}
	if err := mgr2.FinishSession(t.Context(), "s5"); err == nil {
		t.Fatal("expected save failure")
	}
	retryStore.mu.Lock()
	retryStore.completeErr = nil
	retryStore.mu.Unlock()
	if outcome, err := mgr2.PollSessionOnce(t.Context(), "s5"); err != nil || outcome != "finished" {
		t.Fatalf("retry after save error must finish, got %q err=%v", outcome, err)
	}
	if g := retryStore.games["g5"]; g.PlayCount != 1 {
		t.Fatalf("expected one completion after retry, got %d", g.PlayCount)
	}
}
