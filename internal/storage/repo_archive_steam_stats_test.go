package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestAddManualPlaySessionAndCloudSyncStorage(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "library.db")
	repo, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer repo.Close()

	ctx := context.Background()
	last := "2026-10-10T10:00:00Z"
	game := domain.Game{
		ID:               "g-1",
		Title:            "Test Game",
		Status:           domain.StatusInProgress,
		PlayCount:        1,
		TotalPlaySeconds: 3600,
		LastPlayedAt:     &last,
		CreatedAt:        "2026-10-01T00:00:00Z",
		UpdatedAt:        "2026-10-10T10:00:00Z",
		Sessions: []domain.PlaySession{
			{
				SessionID:       "s-1",
				StartedAt:       "2026-10-10T09:00:00Z",
				EndedAt:         "2026-10-10T10:00:00Z",
				DurationSeconds: 3600,
			},
		},
	}
	if err := repo.UpsertGame(ctx, game); err != nil {
		t.Fatalf("UpsertGame failed: %v", err)
	}

	// Backdate manual session before existing LastPlayedAt -> should not regress LastPlayedAt.
	updated, err := repo.AddManualPlaySession(ctx, "g-1", domain.PlaySession{
		StartedAt:       "2026-09-01T12:00:00+08:00",
		EndedAt:         "2026-09-01T13:00:00+08:00",
		DurationSeconds: 3600,
		Note:            "离线推完第一章",
	})
	if err != nil {
		t.Fatalf("AddManualPlaySession failed: %v", err)
	}
	if updated.TotalPlaySeconds != 7200 || updated.PlayCount != 2 || len(updated.Sessions) != 2 {
		t.Fatalf("unexpected updated totals: play=%d count=%d sessions=%d", updated.TotalPlaySeconds, updated.PlayCount, len(updated.Sessions))
	}
	if updated.LastPlayedAt == nil || *updated.LastPlayedAt != last {
		t.Fatalf("expected LastPlayedAt to remain %q, got %v", last, updated.LastPlayedAt)
	}
	reloaded, err := repo.GetGame(ctx, "g-1")
	if err != nil || len(reloaded.Sessions) != 2 || reloaded.Sessions[0].Note != "离线推完第一章" {
		t.Fatalf("expected persisted note after reload, got %+v err=%v", reloaded.Sessions, err)
	}

	// Cloud sync settings round-trip
	err = repo.SaveStoredCloudSyncSettings(ctx, StoredCloudSyncSettings{
		Enabled:              true,
		Provider:             "webdav",
		WebDAVURL:            "https://dav.example.com/dav/",
		WebDAVUsername:       "user",
		EncryptedPasswordB64: "cipher-b64",
		AutoBackupOnExit:     true,
		MaxBackupsPerGame:    7,
		UpdatedAt:            time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("SaveStoredCloudSyncSettings failed: %v", err)
	}
	gotCfg, err := repo.GetStoredCloudSyncSettings(ctx)
	if err != nil {
		t.Fatalf("GetStoredCloudSyncSettings failed: %v", err)
	}
	if !gotCfg.Enabled || gotCfg.Provider != "webdav" || gotCfg.MaxBackupsPerGame != 7 || gotCfg.EncryptedPasswordB64 != "cipher-b64" {
		t.Fatalf("unexpected stored cloud sync settings: %+v", gotCfg)
	}
}
