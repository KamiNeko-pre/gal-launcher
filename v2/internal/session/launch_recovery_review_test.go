package session

import (
	"errors"
	"gal-launcher-v2/internal/domain"
	"path/filepath"
	"testing"
	"time"
)

type reviewReadError struct {
	JournalStore
	err error
}

func (j reviewReadError) ReadAll() (map[string]SessionSnapshot, error) {
	out, e := j.JournalStore.ReadAll()
	if e != nil {
		return nil, e
	}
	return out, j.err
}

func TestReviewPartialJournalAndUnrecoverableLegacyIdentity(t *testing.T) {
	started := "2026-10-01T00:00:00Z"
	good, bad := "valid", "damaged"
	secs := int64(49)
	j := writeJournalEntry(t, SessionSnapshot{GameID: "a", SessionID: good, StartedAt: started, SnapshotSeconds: 98, SnapshotClock: SnapshotClockVersion, TrackPlayTime: true, TrackedIdentities: []domain.ProcessIdentity{{PID: 129, CreationTime: 2}}})
	store := newMemSessionStore([]domain.Game{{ID: "a", CurrentSessionID: &good, CurrentSessionStartedAt: &started}, {ID: "b", CurrentSessionID: &bad, CurrentSessionStartedAt: &started, CurrentSessionObservedSecs: &secs}})
	m := NewManager(ManagerConfig{Store: store, Journal: reviewReadError{j, errors.New("row damaged")}, Snapshot: func() ([]domain.ProcessIdentity, error) { return []domain.ProcessIdentity{}, nil }})
	rep, e := m.RecoverSessions(t.Context(), false)
	if e != nil || !rep.JournalDamaged || store.games["a"].TotalPlaySeconds != 98 || store.games["b"].CurrentSessionID == nil {
		t.Fatalf("valid row should settle; retain unresolved row: %+v %+v %v", store.games, rep, e)
	}
}
func TestReviewRestoreSharedISOLeasesBeforeReleasingEndedSession(t *testing.T) {
	started := "2026-10-01T00:00:00Z"
	gone, live := "ended", "running"
	j := NewFileJournalStore(filepath.Join(t.TempDir(), "journal.json"))
	registered := make(map[string]bool)
	st := newMemSessionStore([]domain.Game{{ID: "a", CurrentSessionID: &gone, CurrentSessionStartedAt: &started}, {ID: "b", CurrentSessionID: &live, CurrentSessionStartedAt: &started}})
	claims := func(id string) (string, string) { return `D:\games\x.iso`, "same-arrival" }
	first := NewManager(ManagerConfig{Store: st, Journal: j, ISOLeaseProof: claims})
	for i, sid := range []string{gone, live} {
		id := []string{"a", "b"}[i]
		_, e := first.StartSession(t.Context(), StartParams{GameID: id, SessionID: sid, StartedAt: started, ISOLeaseID: "iso-" + sid, TrackPlayTime: true, TrackedIdentities: []domain.ProcessIdentity{{PID: uint32(101 + i), CreationTime: 50}}}, false)
		if e != nil {
			t.Fatal(e)
		}
	}
	if err := first.ShutdownSnapshot(); err != nil {
		t.Fatal(err)
	}
	var releases []string
	second := NewManager(ManagerConfig{Store: st, Journal: j, ISOLeaseProof: claims, RestoreISOLease: func(id, path, token string) {
		if path == `D:\games\x.iso` && token == "same-arrival" {
			registered[id] = true
		}
	},
		OnISORelease: func(id string) {
			if len(registered) != 2 {
				t.Error("released before all shared leases were registered")
			}
			releases = append(releases, id)
		}, Snapshot: func() ([]domain.ProcessIdentity, error) {
			return []domain.ProcessIdentity{{PID: 102, CreationTime: 50}}, nil
		}})
	report, e := second.RecoverSessions(t.Context(), false)
	if e != nil || len(report.ResumedGameIDs) != 1 || len(releases) != 1 || releases[0] != "iso-"+gone {
		t.Fatalf("unexpected restore %#v released %v: %v", report, releases, e)
	}
	if e := second.ForceEndSession(t.Context(), live); e != nil || len(releases) != 2 || releases[1] != "iso-"+live {
		t.Fatalf("live lease not released %v %v", releases, e)
	}
}

func TestReviewDuplicateStartKeepsSingleMonitor(t *testing.T) {
	m := NewManager(ManagerConfig{InitialPollDelay: time.Hour})
	params := StartParams{GameID: "same", SessionID: "S", TrackPlayTime: true}
	a, e := m.StartSession(t.Context(), params, false)
	if e != nil {
		t.Fatal(e)
	}
	b, e := m.StartSession(t.Context(), params, false)
	if e != nil || a != b {
		t.Fatalf("replace active timer: %p -> %p %v", a, b, e)
	}
}
