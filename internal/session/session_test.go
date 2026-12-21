package session

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

type fakeClock struct {
	wall time.Time
	mono time.Duration
}

func (f *fakeClock) NowWall() time.Time   { return f.wall }
func (f *fakeClock) NowMono() time.Duration { return f.mono }
func (f *fakeClock) Advance(d time.Duration) {
	f.wall = f.wall.Add(d)
	f.mono += d
}

func TestMonotonicTimerFreezeResumeAndWallJump(t *testing.T) {
	// Wall clock jumps backwards 1 hour while monotonic advances 60s -> bills 60s, never negative.
	ts := NewTimerState(time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC), 0, 0)
	c := ts.FreezeCompletion(time.Date(2026, 10, 1, 11, 0, 0, 0, time.UTC), 60*time.Second)
	if c.DurationSeconds != 60 || c.MonitorInterrupted {
		t.Fatalf("expected 60s uninterrupted completion, got %+v", c)
	}
	// Retry at later clock remains idempotent.
	retry := ts.FreezeCompletion(time.Date(2026, 10, 1, 15, 0, 0, 0, time.UTC), 900*time.Second)
	if retry.DurationSeconds != 60 || retry.EndedAt != c.EndedAt {
		t.Fatalf("expected idempotent completion, got %+v", retry)
	}

	// Freeze at 60s, wall/mono advance 300s while unreadable, resume at 360s, play to 420s -> 120s billed.
	ts2 := NewTimerState(time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC), 0, 0)
	ts2.ApplyUnknownFreeze(time.Date(2026, 10, 1, 12, 1, 0, 0, time.UTC), 60*time.Second)
	// Repeated freeze must NOT slide frozen boundary forward.
	ts2.ApplyUnknownFreeze(time.Date(2026, 10, 1, 12, 5, 0, 0, time.UTC), 300*time.Second)
	if ts2.UnknownStreak != 2 || ts2.FrozenMono != 60*time.Second {
		t.Fatalf("unexpected freeze state: %+v", ts2)
	}
	ts2.ResumeFromFreeze(time.Date(2026, 10, 1, 12, 6, 0, 0, time.UTC), 360*time.Second)
	if ts2.UnobservedSeconds != 300 || ts2.State != domain.MonitoringRunning {
		t.Fatalf("unexpected resume state: %+v", ts2)
	}
	c2 := ts2.FreezeCompletion(time.Date(2026, 10, 1, 12, 7, 0, 0, time.UTC), 420*time.Second)
	if c2.DurationSeconds != 120 || !c2.MonitorInterrupted {
		t.Fatalf("expected 120s billed across freeze gap, got %+v", c2)
	}
}

func TestSelectSessionProcessesContinuousTreeAndPIDReuse(t *testing.T) {
	root := domain.ProcessIdentity{PID: 10, ParentPID: 1, CreationTime: 1000}
	wrapper := domain.ProcessIdentity{PID: 20, ParentPID: 10, CreationTime: 1100}
	engine := domain.ProcessIdentity{PID: 30, ParentPID: 20, CreationTime: 1200}

	// 1. Discovers wrapper and delayed child engine even after root wrapper exited.
	sel := SelectSessionProcesses([]domain.ProcessIdentity{root}, []domain.ProcessIdentity{
		engine,
		wrapper,
		{PID: 99, ParentPID: 1, CreationTime: 1150, ImagePath: `D:\Games\MyGame\unrelated.exe`}, // unrelated same-dir
		{PID: 40, ParentPID: 10, CreationTime: 900},                                            // older pre-existing
	}, nil)
	if sel.State != ObservationKnown || len(sel.LivePIDs) != 2 {
		t.Fatalf("expected wrapper+engine live without unrelated/older processes, got %+v", sel)
	}

	// 2. Exited wrapper still anchors newly spawned delayed child.
	delayed := domain.ProcessIdentity{PID: 50, ParentPID: 20, CreationTime: 1300}
	sel2 := SelectSessionProcesses(sel.Identities, []domain.ProcessIdentity{delayed}, nil)
	if sel2.State != ObservationKnown || len(sel2.LivePIDs) != 1 || sel2.LivePIDs[0] != 50 {
		t.Fatalf("expected delayed child 50 attributed via exited parent 20, got %+v", sel2)
	}

	// 3. Reused PID 10 with newer CreationTime must NOT keep session alive or attribute its child 200.
	reused := SelectSessionProcesses([]domain.ProcessIdentity{root}, []domain.ProcessIdentity{
		{PID: 10, ParentPID: 1, CreationTime: 5000},
		{PID: 200, ParentPID: 10, CreationTime: 5100},
	}, nil)
	if reused.State != ObservationKnown || len(reused.LivePIDs) != 0 {
		t.Fatalf("expected reused PID and its child excluded, got %+v", reused)
	}

	// 4. Snapshot error or unreadable CreationTime yields ObservationUnknown (never dead).
	if unk := SelectSessionProcesses([]domain.ProcessIdentity{root}, nil, errors.New("denied")); unk.State != ObservationUnknown {
		t.Fatalf("expected ObservationUnknown on snapshot error, got %+v", unk)
	}
	if denied := SelectSessionProcesses([]domain.ProcessIdentity{root}, []domain.ProcessIdentity{{PID: 10, CreationTime: 0}}, nil); denied.State != ObservationUnknown {
		t.Fatalf("expected ObservationUnknown when tracked PID CreationTime unreadable, got %+v", denied)
	}
}

func TestPlayTimeAdjustmentMath(t *testing.T) {
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)
	game := domain.Game{
		ID:               "g1",
		PlayCount:        7,
		TotalPlaySeconds: 7200,
		Sessions:         []domain.PlaySession{{SessionID: "s1", DurationSeconds: 3600}},
	}

	out := ComputePlayTimeAdjustment(game, 5*3600, false, now)
	if !out.OK || out.AdjustmentSeconds != 3*3600 || out.Game.TotalPlaySeconds != 7200 || len(out.Game.Sessions) != 1 {
		t.Fatalf("unexpected adjustment outcome: %+v", out)
	}
	if DisplaySeconds(out.Game, 0) != 5*3600 {
		t.Fatalf("expected display 18000, got %d", DisplaySeconds(out.Game, 0))
	}

	// Additional automatic session adds cleanly on top of adjustment.
	afterPlay := out.Game
	afterPlay.TotalPlaySeconds += 3600
	if DisplaySeconds(afterPlay, 0) != 6*3600 {
		t.Fatalf("expected 6h after 1h real play, got %d", DisplaySeconds(afterPlay, 0))
	}

	// Clearing restores exact automatic total.
	cleared := ComputePlayTimeAdjustment(afterPlay, 0, true, now)
	if !cleared.OK || !cleared.Cleared || DisplaySeconds(cleared.Game, 0) != 3*3600 {
		t.Fatalf("expected clearing to restore 3h automatic total, got %+v", cleared)
	}

	// Reject running session and negative/out-of-range targets.
	running := game
	started := now.Format(time.RFC3339)
	running.CurrentSessionStartedAt = &started
	if res := ComputePlayTimeAdjustment(running, 1000, false, now); res.OK || res.Reason != "running" {
		t.Fatalf("expected running rejection, got %+v", res)
	}
	if res := ComputePlayTimeAdjustment(game, -1, false, now); res.OK || res.Reason != "invalid-target" {
		t.Fatalf("expected invalid-target, got %+v", res)
	}
	if res := ComputePlayTimeAdjustment(game, MaxAdjustmentSeconds+1, false, now); res.OK || res.Reason != "out-of-range" {
		t.Fatalf("expected out-of-range, got %+v", res)
	}
}

func TestSessionManagerLiveWindowsSmoke(t *testing.T) {
	// Spawn a real controlled cmd.exe child running briefly so Win32SnapshotProvider tracks real (PID, CreationTime).
	bat := filepath.Join(t.TempDir(), "smoke.bat")
	if err := os.WriteFile(bat, []byte("@echo off\r\nping -n 2 127.0.0.1 >nul\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("cmd.exe", "/c", bat)
	cmd.Dir = filepath.Dir(bat)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child failed: %v", err)
	}
	pid := uint32(cmd.Process.Pid)
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})

	obs := win32.ReadProcessIdentity(pid, 0)
	if obs.State != win32.ProcessAlive || obs.Identity.CreationTime <= 0 {
		t.Fatalf("expected live Win32 identity for test child, got %+v", obs)
	}

	journal := NewFileJournalStore(filepath.Join(t.TempDir(), "play-session-journal.json"))
	store := newMemSessionStore([]domain.Game{{ID: "g-live", Title: "Smoke"}})
	var ended *domain.PlaySessionEndedEvent
	mgr := NewManager(ManagerConfig{
		Store:    store,
		Journal:  journal,
		Snapshot: Win32SnapshotProvider,
		OnEnded:  func(ev domain.PlaySessionEndedEvent) { cp := ev; ended = &cp },
	})

	_, err := mgr.StartSession(t.Context(), StartParams{
		GameID:            "g-live",
		SessionID:         "s-live",
		TrackedIdentities: []domain.ProcessIdentity{obs.Identity},
		TrackPlayTime:     true,
	}, false)
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}

	state, err := mgr.PollSessionOnce(t.Context(), "s-live")
	if err != nil || state != "running" {
		t.Fatalf("expected running poll state for live child, got state=%s err=%v", state, err)
	}

	// Wait for child to finish, then confirm 2 empty polls complete the session cleanly.
	_ = cmd.Wait()
	state1, _ := mgr.PollSessionOnce(t.Context(), "s-live")
	state2, _ := mgr.PollSessionOnce(t.Context(), "s-live")
	if state1 != "exit_candidate" || state2 != "finished" || ended == nil {
		t.Fatalf("expected exit_candidate -> finished with ended event, got %s -> %s ended=%+v", state1, state2, ended)
	}
	if _, ok := store.games["g-live"]; !ok || store.games["g-live"].PlayCount != 1 {
		t.Fatalf("expected completed session persisted to store: %+v", store.games["g-live"])
	}
	// Ensure journal removed after completion.
	allJ, err := journal.ReadAll()
	if err != nil || len(allJ) != 0 {
		t.Fatalf("expected empty journal after completion, got %+v err=%v", allJ, err)
	}
}
