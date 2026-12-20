package app

import (
	"context"
	"encoding/json"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/session"
	"gal-launcher-v2/internal/storage"
	"path/filepath"
	"testing"
)

func TestReviewSQLiteJournalIsolatesCorruptRows(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	adapter := sqliteJournalStore{repo: db}
	for _, id := range []string{"good", "bad", "outer", "legacy"} {
		g := domain.Game{ID: id, Title: id}
		if err := db.UpsertGame(t.Context(), g); err != nil {
			t.Fatal(err)
		}
		snap, _ := json.Marshal(session.SessionSnapshot{SessionID: id, GameID: id, StartedAt: "2026-10-01T00:00:00Z", TrackedIdentities: []domain.ProcessIdentity{{PID: 121, CreationTime: 4}}, TrackPlayTime: true})
		raw := string(snap)
		if id == "legacy" {
			raw = ""
		}
		if id == "bad" {
			raw = "{"
		}
		if err := db.SaveJournalPayload(t.Context(), id, id, "2026-10-01T00:00:00Z", 0, 29, raw); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.DB().Exec("UPDATE app_settings SET value_json='{' WHERE key='journal_snap_outer'"); err != nil {
		t.Fatal(err)
	}
	rows, err := adapter.ReadAll()
	if err == nil || rows["good"].GameID != "good" || rows["legacy"].SnapshotSeconds != 29 || len(rows) != 2 {
		t.Fatalf("expected valid and legacy snapshots plus corruption warning: %+v %v", rows, err)
	}
	if err := db.StartSession(context.Background(), "legacy", "legacy", "2026-10-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	m := session.NewManager(session.ManagerConfig{Store: db, Journal: &adapter, Snapshot: func() ([]domain.ProcessIdentity, error) { return nil, nil }})
	rep, err := m.RecoverSessions(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	g, err := db.GetGame(t.Context(), "legacy")
	if err != nil || g.TotalPlaySeconds != 29 || g.CurrentSessionID != nil || len(rep.ResumedGameIDs) != 0 {
		t.Fatalf("legacy must settle observed time once, not freeze: %+v %+v %v", g, rep, err)
	}
}
