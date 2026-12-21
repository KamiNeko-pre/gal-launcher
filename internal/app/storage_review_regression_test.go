package app_test

import (
	"context"
	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/storage"
	"os"
	"path/filepath"
	"testing"
)

func reviewStorageFixture(t *testing.T, dlg *spyConfirmDialogs, recycle func(string) error) *app.Container {
	t.Helper()
	c, err := app.NewContainer(app.Config{UserDataDir: t.TempDir(), SkipStartupAsync: true, Dialogs: dlg, RecycleFn: recycle})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Shutdown(context.Background()) })
	return c
}
func reviewAddGame(t *testing.T, c *app.Container, g domain.Game) {
	t.Helper()
	if err := c.Repo.UpsertGame(context.Background(), g); err != nil {
		t.Fatal(err)
	}
}
func reviewCorruptGame(t *testing.T, c *app.Container, id string) {
	t.Helper()
	if _, err := c.Repo.DB().Exec("UPDATE games SET payload_json='{' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
}
func TestStorageReviewArchiveLookupFailsClosed(t *testing.T) {
	recycled := false
	c := reviewStorageFixture(t, &spyConfirmDialogs{}, func(string) error { recycled = true; return nil })
	dir := filepath.Join(t.TempDir(), "Games", "shared")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		reviewAddGame(t, c, domain.Game{ID: id, Title: id, ExecutablePath: filepath.Join(dir, id+".exe"), InstallPath: dir})
	}
	reviewCorruptGame(t, c, "b")
	_, _ = c.Backup.ArchiveGame(app.ArchiveGameRequest{GameID: "a", MoveFilesToRecycleBin: true})
	if recycled {
		t.Fatal("sent shared folder to recycle despite failed ownership scan")
	}
}
func TestStorageReviewRestoreReservedOrActive(t *testing.T) {
	c := reviewStorageFixture(t, &spyConfirmDialogs{}, nil)
	dir := t.TempDir()
	slot := filepath.Join(dir, "slot")
	if err := os.WriteFile(slot, []byte("before"), 0644); err != nil {
		t.Fatal(err)
	}
	reviewAddGame(t, c, domain.Game{ID: "g", Title: "G", SavePaths: []string{dir}})
	b, err := c.Backup.CreateSaveBackup("g")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(slot, []byte("playing"), 0644); err != nil {
		t.Fatal(err)
	}
	if !c.Sessions.ReserveLaunch("g") {
		t.Fatal("reservation failed")
	}
	_, err = c.Backup.RestoreSaveBackup("g", b.ID)
	c.Sessions.ReleaseReservation("g")
	if code, _ := domain.ErrorCodeOf(err); code != domain.ErrGameRunning {
		t.Errorf("pending launch restore: %v", err)
	}
	if err = c.Repo.StartSession(context.Background(), "g", "s", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	_, err = c.Backup.RestoreSaveBackup("g", b.ID)
	if code, _ := domain.ErrorCodeOf(err); code != domain.ErrGameRunning {
		t.Errorf("persisted active restore: %v", err)
	}
	if raw, _ := os.ReadFile(slot); string(raw) != "playing" {
		t.Error("live save overwritten")
	}
}
func TestStorageReviewCorruptLibraryWithBackup(t *testing.T) {
	for _, mode := range []string{"portable", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			tmp := t.TempDir()
			source := filepath.Join(tmp, "library", "games.json")
			if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(source, []byte(`{"version":1,"games":[{"id":"restored","title":"restored"}],"bookshelves":[]}`), 0644); err != nil {
				t.Fatal(err)
			}
			dlg := &spyConfirmDialogs{openFile: source, confirmChoice: 0}
			c := reviewStorageFixture(t, dlg, nil)
			reviewAddGame(t, c, domain.Game{ID: "broken", Title: "broken"})
			reviewCorruptGame(t, c, "broken")
			if mode == "portable" {
				res, err := c.Backup.ImportPortableLibrary()
				if err != nil || res == nil || res.PreRestoreBackupPath == "" {
					t.Fatalf("portable restore %+v %v", res, err)
				}
				old, err := storage.Open(res.PreRestoreBackupPath)
				if err != nil {
					t.Fatal(err)
				}
				defer old.Close()
				var raw string
				if err := old.DB().QueryRow("SELECT payload_json FROM games WHERE id='broken'").Scan(&raw); err != nil || raw != "{" {
					t.Fatalf("old bytes lost: %q %v", raw, err)
				}
			} else {
				if _, err := c.Backup.ImportLegacyV3Library(source); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := c.Repo.GetGame(context.Background(), "restored"); err != nil {
				t.Fatal(err)
			}
			if dlg.confirmCalls == 0 {
				t.Fatal("did not confirm replacement of corrupted library")
			}
		})
	}
}
func TestStorageReviewDamagedGameWithActiveJournalBlocksRestore(t *testing.T) {
	dlg := &spyConfirmDialogs{}
	c := reviewStorageFixture(t, dlg, nil)
	reviewAddGame(t, c, domain.Game{ID: "g", Title: "g"})
	reviewCorruptGame(t, c, "g")
	if _, err := c.Repo.DB().Exec("INSERT INTO play_session_journal(session_id,game_id,started_at) VALUES ('s','g','2026-12-01T12:00:00Z')"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Backup.ImportPortableLibrary(); err == nil {
		t.Fatal("restore must fail")
	} else if code, _ := domain.ErrorCodeOf(err); code != domain.ErrGameRunning {
		t.Fatal(err)
	}
}
func TestStorageReviewAlternateRestoreHonorsLaunchReservation(t *testing.T) {
	c := reviewStorageFixture(t, &spyConfirmDialogs{}, nil)
	dir := t.TempDir()
	slot := filepath.Join(dir, "slot")
	if err := os.WriteFile(slot, []byte("before"), 0644); err != nil {
		t.Fatal(err)
	}
	reviewAddGame(t, c, domain.Game{ID: "g", Title: "g", SavePaths: []string{dir}, Archived: true})
	b, err := c.Backup.CreateSaveBackup("g")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Sessions.ReserveLaunch("g") {
		t.Fatal("reserve")
	}
	defer c.Sessions.ReleaseReservation("g")
	if _, err := c.Backup.UnarchiveAndRebindGame("g", "steam://rungameid/42", dir, b.ID); err == nil {
		t.Fatal("replacement restore during reserved launch must fail")
	} else if code, _ := domain.ErrorCodeOf(err); code != domain.ErrGameRunning {
		t.Fatal(err)
	}
}
func TestStorageReviewCloudAcrossIndependentSteamImports(t *testing.T) {
	cloud := t.TempDir()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "slot"), []byte("game"), 0644); err != nil {
		t.Fatal(err)
	}
	makeC := func(id string, appID int) *app.Container {
		c := reviewStorageFixture(t, &spyConfirmDialogs{}, nil)
		reviewAddGame(t, c, domain.Game{ID: id, Title: "Game", SteamAppID: appID, SavePaths: []string{src}})
		_, err := c.Backup.SaveCloudSyncSettings(domain.SaveCloudSyncSettingsRequest{Enabled: true, Provider: "local", LocalFolderPath: cloud})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, b, other := makeC("local-a", 42), makeC("local-b", 42), makeC("local-c", 43)
	if _, err := a.Backup.CreateSaveBackup("local-a"); err != nil {
		t.Fatal(err)
	}
	if r, err := a.Backup.SyncGameSaves("local-a", "push"); err != nil || r.Uploaded != 1 {
		t.Fatalf("push %v %v", r, err)
	}
	if r, err := b.Backup.SyncGameSaves("local-b", "pull"); err != nil || r.Downloaded != 1 {
		t.Fatalf("pull same Steam %v %v", r, err)
	}
	// Preserve access to the old local-ID namespace, then publish for independent installs.
	if err := os.MkdirAll(filepath.Join(cloud, "games"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(cloud, "steam-games", "42"), filepath.Join(cloud, "games", "local-a")); err != nil {
		t.Fatal(err)
	}
	legacy := makeC("local-a", 42)
	if r, err := legacy.Backup.SyncGameSaves("local-a", "both"); err != nil || r.Downloaded != 1 || r.Uploaded != 1 {
		t.Fatalf("migrate legacy: %+v %v", r, err)
	}
	fresh := makeC("new-pc", 42)
	if r, err := fresh.Backup.SyncGameSaves("new-pc", "pull"); err != nil || r.Downloaded != 1 {
		t.Fatalf("republished backup: %+v %v", r, err)
	}
	if r, err := other.Backup.SyncGameSaves("local-c", "pull"); err != nil || r.Downloaded != 0 {
		t.Fatalf("pull distinct Steam %v %v", r, err)
	}
}
