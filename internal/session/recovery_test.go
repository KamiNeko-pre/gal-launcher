package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

type memSessionStore struct {
	mu          sync.Mutex
	games       map[string]domain.Game
	completeErr error
	startErr    error
}

func newMemSessionStore(games []domain.Game) *memSessionStore {
	m := &memSessionStore{games: make(map[string]domain.Game, len(games))}
	for _, g := range games {
		m.games[g.ID] = g
	}
	return m
}

func (m *memSessionStore) ListGames(context.Context) ([]domain.Game, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Game, 0, len(m.games))
	for _, g := range m.games {
		out = append(out, g)
	}
	return out, nil
}

func (m *memSessionStore) StartSession(_ context.Context, gameID, sessionID, startedAt string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.startErr != nil {
		return m.startErr
	}
	g := m.games[gameID]
	if g.CurrentSessionID != nil && *g.CurrentSessionID != "" && *g.CurrentSessionID != sessionID {
		return domain.NewError(domain.ErrConflict, "当前游戏已有活动会话")
	}
	g.CurrentSessionID = &sessionID
	g.CurrentSessionStartedAt = &startedAt
	m.games[gameID] = g
	return nil
}

func (m *memSessionStore) UpdateSessionObservation(_ context.Context, gameID, sessionID string, observedSeconds int64, observedAt string, state domain.MonitoringState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.games[gameID]
	g.CurrentSessionObservedSecs = &observedSeconds
	g.CurrentSessionObservedAt = &observedAt
	g.CurrentSessionMonitoring = &state
	m.games[gameID] = g
	return nil
}

func (m *memSessionStore) CompleteSession(_ context.Context, gameID string, session domain.PlaySession) (domain.Game, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.completeErr != nil {
		return domain.Game{}, m.completeErr
	}
	g := m.games[gameID]
	if g.CurrentSessionID != nil && *g.CurrentSessionID != "" && *g.CurrentSessionID != session.SessionID {
		return domain.Game{}, domain.NewError(domain.ErrConflict, "会话 ID 不匹配")
	}
	g.PlayCount++
	g.TotalPlaySeconds += session.DurationSeconds
	ended := session.EndedAt
	g.LastPlayedAt = &ended
	g.CurrentSessionID = nil
	g.CurrentSessionStartedAt = nil
	g.CurrentSessionObservedSecs = nil
	g.CurrentSessionObservedAt = nil
	g.CurrentSessionMonitoring = nil
	g.Sessions = append(g.Sessions, session)
	m.games[gameID] = g
	return g, nil
}

func (m *memSessionStore) ClearActiveSession(_ context.Context, gameID string) error {
	return m.ClearActiveSessionForID(context.Background(), gameID, "")
}

func (m *memSessionStore) ClearActiveSessionForID(_ context.Context, gameID, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.games[gameID]
	if sessionID != "" && g.CurrentSessionID != nil && *g.CurrentSessionID != "" && *g.CurrentSessionID != sessionID {
		return domain.NewError(domain.ErrConflict, "会话 ID 不匹配")
	}
	g.CurrentSessionID = nil
	g.CurrentSessionStartedAt = nil
	g.CurrentSessionObservedSecs = nil
	g.CurrentSessionObservedAt = nil
	g.CurrentSessionMonitoring = nil
	m.games[gameID] = g
	return nil
}

func TestCrashRecoveryMonotonicSnapshotsAndCorruptJournal(t *testing.T) {
	// 1. Corrupt journal must NEVER be overwritten or treated as empty, and must NEVER backfill wall-clock time.
	corruptPath := filepath.Join(t.TempDir(), "play-session-journal.json")
	corruptBytes := []byte("{truncated-json-do-not-overwrite")
	if err := os.WriteFile(corruptPath, corruptBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	jCorrupt := NewFileJournalStore(corruptPath)
	_, jErr := jCorrupt.ReadAll()
	var de *domain.DomainError
	if !errors.As(jErr, &de) || de.Code != domain.ErrJournalUnreadable || string(de.PreservedBytes) != string(corruptBytes) {
		t.Fatalf("expected ErrJournalUnreadable preserving bytes, got err=%v", jErr)
	}

	sid := "s-crash"
	started := "2026-10-01T00:00:00Z"
	store := newMemSessionStore([]domain.Game{{
		ID:                      "g1",
		Title:                   "Game 1",
		TotalPlaySeconds:        100,
		CurrentSessionID:        &sid,
		CurrentSessionStartedAt: &started,
	}})
	mgrCorrupt := NewManager(ManagerConfig{Store: store, Journal: jCorrupt})
	rep, err := mgrCorrupt.RecoverSessions(t.Context(), false)
	if err != nil || !rep.JournalDamaged || len(rep.RecoveredSessions) != 0 || store.games["g1"].CurrentSessionID == nil {
		t.Fatalf("unexpected corrupt journal recovery report: rep=%+v err=%v", rep, err)
	}
	rawAfter, _ := os.ReadFile(corruptPath)
	if string(rawAfter) != string(corruptBytes) {
		t.Fatalf("corrupt journal bytes were altered: %q", string(rawAfter))
	}

	// 2. Monotonic snapshot recovery: game crashed 10h ago with 53s monotonic snapshot -> bills ONLY 53s, never 10h!
	jValid := NewFileJournalStore(filepath.Join(t.TempDir(), "play-session-journal.json"))
	if err := jValid.Upsert(SessionSnapshot{
		GameID:            "g-ended",
		SessionID:         "s-ended",
		StartedAt:         "2026-10-01T00:00:00Z",
		TrackedIdentities: []domain.ProcessIdentity{{PID: 42, CreationTime: 100}},
		SnapshotSeconds:   53,
		SnapshotClock:     SnapshotClockVersion,
		SnapshotAt:        "2026-10-01T00:00:53Z",
		TrackPlayTime:     true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := jValid.Upsert(SessionSnapshot{
		GameID:            "g-still-alive",
		SessionID:         "s-still-alive",
		StartedAt:         "2026-10-01T00:00:00Z",
		TrackedIdentities: []domain.ProcessIdentity{{PID: 77, CreationTime: 200}},
		SnapshotSeconds:   120,
		SnapshotClock:     SnapshotClockVersion,
		SnapshotAt:        "2026-10-01T00:02:00Z",
		ISOLeaseID:        "lease-77",
		TrackPlayTime:     true,
	}); err != nil {
		t.Fatal(err)
	}

	sEnded, sAlive := "s-ended", "s-still-alive"
	tEnded, tAlive := "2026-10-01T00:00:00Z", "2026-10-01T00:00:00Z"
	store2 := newMemSessionStore([]domain.Game{
		{ID: "g-ended", Title: "Ended", TotalPlaySeconds: 100, CurrentSessionID: &sEnded, CurrentSessionStartedAt: &tEnded},
		{ID: "g-still-alive", Title: "Alive", TotalPlaySeconds: 200, CurrentSessionID: &sAlive, CurrentSessionStartedAt: &tAlive},
	})

	clk := &fakeClock{wall: time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)}
	var releasedLease string
	mgr := NewManager(ManagerConfig{
		Store:        store2,
		Journal:      jValid,
		Clock:        clk,
		Snapshot:     func() ([]domain.ProcessIdentity, error) { return []domain.ProcessIdentity{{PID: 77, CreationTime: 200}}, nil },
		OnISORelease: func(id string) { releasedLease = id },
	})
	rep2, err := mgr.RecoverSessions(t.Context(), false)
	if err != nil {
		t.Fatalf("RecoverSessions failed: %v", err)
	}
	if len(rep2.RecoveredSessions) != 1 || rep2.RecoveredSessions[0].DurationSeconds != 53 {
		t.Fatalf("expected 53s recovered without wall-clock backfill, got %+v", rep2.RecoveredSessions)
	}
	if store2.games["g-ended"].TotalPlaySeconds != 153 {
		t.Fatalf("expected totalPlaySeconds=153, got %d", store2.games["g-ended"].TotalPlaySeconds)
	}
	if len(rep2.ResumedGameIDs) != 1 || rep2.ResumedGameIDs[0] != "g-still-alive" {
		t.Fatalf("expected g-still-alive resumed, got %+v", rep2.ResumedGameIDs)
	}
	if !mgr.HasActiveSessionForLease("lease-77") {
		t.Fatal("expected resumed session to retain ISO lease ownership")
	}

	// Resumed game plays 30 more monotonic seconds and then exits.
	clk.Advance(30 * time.Second)
	_, _ = mgr.PollSessionOnce(t.Context(), "s-still-alive")
	if err := mgr.ForceEndSession(t.Context(), "s-still-alive"); err != nil {
		t.Fatalf("ForceEndSession failed: %v", err)
	}
	if store2.games["g-still-alive"].TotalPlaySeconds != 200+120+30 {
		t.Fatalf("expected 350s total (200 prior + 120 recovered + 30 new), got %d", store2.games["g-still-alive"].TotalPlaySeconds)
	}
	if releasedLease != "lease-77" {
		t.Fatalf("expected ISO lease released on completion, got %q", releasedLease)
	}
}

func TestSessionSaveFailurePreservesJournalAndCompletion(t *testing.T) {
	clk := &fakeClock{wall: time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)}
	j := NewFileJournalStore(filepath.Join(t.TempDir(), "play-session-journal.json"))
	store := newMemSessionStore([]domain.Game{{ID: "g1", Title: "G1"}})
	alive := true

	mgr := NewManager(ManagerConfig{
		Store:   store,
		Journal: j,
		Clock:   clk,
		Snapshot: func() ([]domain.ProcessIdentity, error) {
			if alive {
				return []domain.ProcessIdentity{{PID: 10, CreationTime: 100}}, nil
			}
			return []domain.ProcessIdentity{}, nil
		},
	})
	if _, err := mgr.StartSession(t.Context(), StartParams{
		GameID:            "g1",
		SessionID:         "s1",
		TrackedIdentities: []domain.ProcessIdentity{{PID: 10, CreationTime: 100}},
		TrackPlayTime:     true,
	}, false); err != nil {
		t.Fatal(err)
	}

	clk.Advance(45 * time.Second)
	_, _ = mgr.PollSessionOnce(t.Context(), "s1")

	// Inject store write failure on completion.
	store.completeErr = errors.New("disk full")
	alive = false
	_, _ = mgr.PollSessionOnce(t.Context(), "s1") // exit_candidate at 45s
	clk.Advance(60 * time.Second)
	res, err := mgr.PollSessionOnce(t.Context(), "s1") // tries finish, fails save
	if res != "save_failed" || err == nil {
		t.Fatalf("expected save_failed, got res=%s err=%v", res, err)
	}
	// Journal must still be intact!
	if entries, rErr := j.ReadAll(); rErr != nil || len(entries) != 1 {
		t.Fatalf("expected journal kept intact after store failure, got %+v err=%v", entries, rErr)
	}

	// Clear store failure and retry later: completion must stay frozen at 45s!
	store.completeErr = nil
	clk.Advance(500 * time.Second)
	res2, err2 := mgr.PollSessionOnce(t.Context(), "s1")
	if res2 != "finished" || err2 != nil {
		t.Fatalf("expected finished on retry, got res=%s err=%v", res2, err2)
	}
	if store.games["g1"].TotalPlaySeconds != 45 {
		t.Fatalf("expected frozen completion duration 45s, got %d", store.games["g1"].TotalPlaySeconds)
	}
}

func TestFreezeForceEndShutdownSnapshotAndStartRollback(t *testing.T) {
	clk := &fakeClock{wall: time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)}
	j := NewFileJournalStore(filepath.Join(t.TempDir(), "play-session-journal.json"))
	store := newMemSessionStore([]domain.Game{{ID: "g1", Title: "G1"}})
	snapErr := error(nil)
	var observed []domain.SessionObservation

	mgr := NewManager(ManagerConfig{
		Store:      store,
		Journal:    j,
		Clock:      clk,
		OnObserved: func(o domain.SessionObservation) { observed = append(observed, o) },
		Snapshot: func() ([]domain.ProcessIdentity, error) {
			if snapErr != nil {
				return nil, snapErr
			}
			return []domain.ProcessIdentity{{PID: 10, CreationTime: 100}}, nil
		},
	})
	if _, err := mgr.StartSession(t.Context(), StartParams{
		GameID:            "g1",
		SessionID:         "s1",
		TrackedIdentities: []domain.ProcessIdentity{{PID: 10, CreationTime: 100}},
		TrackPlayTime:     true,
	}, false); err != nil {
		t.Fatal(err)
	}

	clk.Advance(30 * time.Second)
	st, _ := mgr.PollSessionOnce(t.Context(), "s1")
	if st != "running" {
		t.Fatalf("expected running, got %s", st)
	}

	// Process table becomes unreadable 120s later; freeze MUST stay anchored at 30s!
	clk.Advance(120 * time.Second)
	snapErr = errors.New("cim error")
	st, _ = mgr.PollSessionOnce(t.Context(), "s1")
	if st != "frozen" {
		t.Fatalf("expected frozen, got %s", st)
	}
	if err := mgr.ShutdownSnapshot(); err != nil {
		t.Fatalf("ShutdownSnapshot failed: %v", err)
	}
	snaps, _ := j.ReadAll()
	if snaps["s1"].SnapshotSeconds != 30 {
		t.Fatalf("expected ShutdownSnapshot to record frozen 30s, got %d", snaps["s1"].SnapshotSeconds)
	}
	if err := mgr.ForceEndSession(t.Context(), "s1"); err != nil {
		t.Fatalf("ForceEndSession failed: %v", err)
	}
	if store.games["g1"].TotalPlaySeconds != 30 {
		t.Fatalf("expected ForceEndSession on frozen session to bill 30s, got %d", store.games["g1"].TotalPlaySeconds)
	}

	// StartSession rollback when store fails.
	store.startErr = errors.New("db locked")
	if _, err := mgr.StartSession(t.Context(), StartParams{GameID: "g1", SessionID: "s-fail-new"}, false); err == nil {
		t.Fatal("expected StartSession error")
	}
	if entries, _ := j.ReadAll(); len(entries) != 0 {
		t.Fatalf("expected newly created journal removed on start failure, got %+v", entries)
	}
	_ = j.Upsert(SessionSnapshot{GameID: "g1", SessionID: "s-keep", SnapshotSeconds: 88, SnapshotClock: SnapshotClockVersion})
	if _, err := mgr.StartSession(t.Context(), StartParams{GameID: "g1", SessionID: "s-keep", HadJournal: true}, false); err == nil {
		t.Fatal("expected StartSession error")
	}
	if entries, _ := j.ReadAll(); len(entries) != 1 || entries["s-keep"].SnapshotSeconds != 88 {
		t.Fatalf("expected existing journal preserved when HadJournal=true, got %+v", entries)
	}
	_ = observed
}

