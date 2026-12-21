package app_test

import (
	"context"
	"encoding/json"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/session"
)

func TestArchiveUnarchivePinDeleteAndPurgeOrphanAssets(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "userData")
	c, err := app.NewContainer(app.Config{
		UserDataDir:      userData,
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
	})
	if err != nil {
		t.Fatalf("NewContainer failed: %v", err)
	}
	defer c.Shutdown(context.Background())

	ctx := context.Background()
	installOld := filepath.Join(tmp, "Games", "Senren")
	saveOld := filepath.Join(installOld, "savedata")
	exeOld := filepath.Join(installOld, "senren.exe")
	if err := os.MkdirAll(saveOld, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exeOld, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveOld, "slot1.bin"), []byte("true-end"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Create 3 archived cover assets: one for active game, one for trash game, one orphan.
	coverSrc1 := filepath.Join(tmp, "c1.png")
	coverSrc2 := filepath.Join(tmp, "c2.png")
	coverSrc3 := filepath.Join(tmp, "c3.png")
	writeTestPNG(t, coverSrc1, 10, 10, color.RGBA{255, 0, 0, 255})
	writeTestPNG(t, coverSrc2, 10, 10, color.RGBA{0, 255, 0, 255})
	writeTestPNG(t, coverSrc3, 10, 10, color.RGBA{0, 0, 255, 255})

	a1, err := c.Archiver.ArchiveFile(coverSrc1)
	if err != nil {
		t.Fatal(err)
	}
	a2, err := c.Archiver.ArchiveFile(coverSrc2)
	if err != nil {
		t.Fatal(err)
	}
	a3, err := c.Archiver.ArchiveFile(coverSrc3)
	if err != nil {
		t.Fatal(err)
	}

	g1 := domain.Game{
		ID:               "g-archive",
		Title:            "千恋＊万花",
		Developer:        "ゆずソフト",
		InstallPath:      installOld,
		ExecutablePath:   exeOld,
		SavePaths:        []string{saveOld},
		CoverPath:        a1.Path,
		Status:           domain.StatusCompleted,
		Rating:           9.2,
		TotalPlaySeconds: 18000,
		PlayCount:        5,
		Tags:             []string{"纯爱", "和风"},
		CreatedAt:        "2026-01-01T00:00:00Z",
		UpdatedAt:        "2026-01-01T00:00:00Z",
	}
	gTrash := domain.Game{
		ID:        "g-trash",
		Title:     "Trash Game",
		CoverPath: a2.Path,
		Status:    domain.StatusNotStarted,
		Tags:      []string{},
		CreatedAt: "2026-01-01T00:00:00Z",
		UpdatedAt: "2026-01-01T00:00:00Z",
	}
	if err := c.Repo.UpsertGame(ctx, g1); err != nil {
		t.Fatal(err)
	}
	if err := c.Repo.UpsertGame(ctx, gTrash); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Backup.SoftDeleteGames([]string{"g-trash"}, "test"); err != nil {
		t.Fatal(err)
	}

	// PurgeOrphanAssets should keep a1 (active) and a2 (trash) and delete a3 (orphan).
	purged, err := c.Backup.PurgeOrphanAssets()
	if err != nil {
		t.Fatalf("PurgeOrphanAssets failed: %v", err)
	}
	if purged != 1 {
		t.Fatalf("expected 1 orphan purged, got %d", purged)
	}
	if _, err := os.Stat(a1.Path); err != nil {
		t.Fatalf("active cover should remain: %v", err)
	}
	if _, err := os.Stat(a2.Path); err != nil {
		t.Fatalf("trash cover should remain: %v", err)
	}
	if _, err := os.Stat(a3.Path); !os.IsNotExist(err) {
		t.Fatalf("orphan cover should be deleted, err=%v", err)
	}

	// Archive game (pinSave + moveFilesToRecycleBin)
	archRes, err := c.Backup.ArchiveGame(app.ArchiveGameRequest{
		GameID:                "g-archive",
		PinSave:               true,
		SaveNote:              "全线收集完毕",
		MoveFilesToRecycleBin: true,
	})
	if err != nil {
		t.Fatalf("ArchiveGame failed: %v", err)
	}
	if !archRes.Game.Archived || archRes.Game.ExecutablePath != "" || archRes.Game.InstallPath != "" {
		t.Fatalf("expected archived game with cleared paths, got %+v", archRes.Game)
	}
	if archRes.Game.TotalPlaySeconds != 18000 || archRes.Game.Rating != 9.2 || archRes.Game.Developer != "ゆずソフト" {
		t.Fatalf("archived game lost metadata/playtime: %+v", archRes.Game)
	}
	if archRes.Backup == nil || !archRes.Backup.Pinned || archRes.Backup.Note != "全线收集完毕" {
		t.Fatalf("expected pinned archive backup, got %+v", archRes.Backup)
	}
	if !archRes.MovedToRecycleBin {
		t.Fatalf("expected MovedToRecycleBin=true, warning=%q", archRes.RecycleWarning)
	}
	if _, err := os.Stat(installOld); !os.IsNotExist(err) {
		t.Fatalf("expected installOld to be recycled, err=%v", err)
	}

	// Reinstall on new drive and unarchive + restore save!
	installNew := filepath.Join(tmp, "D_Drive", "Games", "Senren")
	exeNew := filepath.Join(installNew, "senren.exe")
	if err := os.MkdirAll(installNew, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exeNew, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	unarchRes, err := c.Backup.UnarchiveAndRebindGame("g-archive", exeNew, installNew, archRes.Backup.ID)
	if err != nil {
		t.Fatalf("UnarchiveAndRebindGame failed: %v", err)
	}
	if unarchRes.Game.Archived || unarchRes.Game.ExecutablePath != exeNew || unarchRes.Game.InstallPath != installNew {
		t.Fatalf("unexpected unarchived game: %+v", unarchRes.Game)
	}
	restoredSaveFile := filepath.Join(installNew, "savedata", "slot1.bin")
	gotSave, err := os.ReadFile(restoredSaveFile)
	if err != nil || string(gotSave) != "true-end" {
		t.Fatalf("expected restored save at new drive %q, got %q err=%v", restoredSaveFile, string(gotSave), err)
	}

	// Pin/unpin & delete save backup
	unpinned, err := c.Backup.PinSaveBackup("g-archive", archRes.Backup.ID, false, "edited-note")
	if err != nil || unpinned.Pinned || unpinned.Note != "edited-note" {
		t.Fatalf("PinSaveBackup failed: %+v err=%v", unpinned, err)
	}
	if err := c.Backup.DeleteSaveBackup("g-archive", archRes.Backup.ID); err != nil {
		t.Fatalf("DeleteSaveBackup failed: %v", err)
	}
}

func TestCloudSyncSettingsDPAPIAndSyncSaves(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "userData")
	syncDir := filepath.Join(tmp, "sync-cloud")
	c, err := app.NewContainer(app.Config{
		UserDataDir:      userData,
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	// Save WebDAV password -> verify DPAPI encrypted in SQLite and never returned in plaintext
	saved, err := c.Backup.SaveCloudSyncSettings(domain.SaveCloudSyncSettingsRequest{
		Enabled:           true,
		Provider:          "webdav",
		WebDAVURL:         "https://dav.example.com/dav",
		WebDAVUsername:    "alice",
		WebDAVPassword:    "super-secret-app-pw",
		AutoBackupOnExit:  true,
		MaxBackupsPerGame: 5,
	})
	if err != nil {
		t.Fatalf("SaveCloudSyncSettings failed: %v", err)
	}
	if !saved.HasPassword {
		t.Fatalf("expected HasPassword=true")
	}
	rawBytes, _ := json.Marshal(saved)
	if strings.Contains(string(rawBytes), "super-secret-app-pw") {
		t.Fatalf("plaintext password leaked in CloudSyncSettings JSON: %s", rawBytes)
	}
	stored, err := c.Repo.GetStoredCloudSyncSettings(context.Background())
	if err != nil || stored.EncryptedPasswordB64 == "" || strings.Contains(stored.EncryptedPasswordB64, "super-secret-app-pw") {
		t.Fatalf("expected DPAPI encrypted password in storage, got %+v err=%v", stored, err)
	}

	// Switch to local folder backend, test connection, and push a save backup
	if _, err := c.Backup.SaveCloudSyncSettings(domain.SaveCloudSyncSettingsRequest{
		Enabled:         true,
		Provider:        "local",
		LocalFolderPath: syncDir,
	}); err != nil {
		t.Fatal(err)
	}
	testRes, err := c.Backup.TestCloudSyncConnection(domain.SaveCloudSyncSettingsRequest{
		Provider:        "local",
		LocalFolderPath: syncDir,
	})
	if err != nil || !testRes.OK {
		t.Fatalf("TestCloudSyncConnection failed: %+v err=%v", testRes, err)
	}

	saveDir := filepath.Join(tmp, "game-saves")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "s1.dat"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Repo.UpsertGame(context.Background(), domain.Game{
		ID:        "g-sync",
		Title:     "Sync Game",
		SavePaths: []string{saveDir},
		Status:    domain.StatusInProgress,
		Tags:      []string{},
		CreatedAt: "2026-01-01T00:00:00Z",
		UpdatedAt: "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Backup.CreateSaveBackup("g-sync"); err != nil {
		t.Fatal(err)
	}
	syncRes, err := c.Backup.SyncGameSaves("g-sync", "push")
	if err != nil || !syncRes.OK || syncRes.Uploaded != 1 {
		t.Fatalf("SyncGameSaves failed: %+v err=%v", syncRes, err)
	}
}

func TestSteamImportAndPlayStatsIsolation(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "userData")
	c, err := app.NewContainer(app.Config{
		UserDataDir:      userData,
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	ctx := context.Background()
	adj := int64(7200) // +2 hours manual adjustment: MUST NOT appear in heatmap!
	existing := domain.Game{
		ID:                        "g-existing",
		Title:                     "ATRI -My Dear Moments-",
		Developer:                 "Frontwing",
		Status:                    domain.StatusCompleted,
		TotalPlaySeconds:          3600, // 1h tracked session
		PlayCount:                 1,
		PlayTimeAdjustmentSeconds: &adj,
		Tags:                      []string{"科幻", "催泪"},
		CreatedAt:                 "2026-01-01T00:00:00Z",
		UpdatedAt:                 "2026-01-01T00:00:00Z",
		Sessions: []domain.PlaySession{
			{
				SessionID:       "s-real-1",
				StartedAt:       time.Date(2026, 5, 10, 20, 0, 0, 0, time.Local).Format(time.RFC3339),
				EndedAt:         time.Date(2026, 5, 10, 21, 0, 0, 0, time.Local).Format(time.RFC3339),
				DurationSeconds: 3600,
			},
		},
	}
	if err := c.Repo.UpsertGame(ctx, existing); err != nil {
		t.Fatal(err)
	}

	s1, s2, s3 := int64(18000), int64(72000), int64(19200)
	// Mock Steam Web API and verify ImportSteamGames keeps TotalPlaySeconds untouched!
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"response": {
				"game_count": 2,
				"games": [
					{"appid": 1230140, "name": "ATRI -My Dear Moments-", "playtime_forever": 300, "rtime_last_played": 1730000000},
					{"appid": 412830, "name": "STEINS;GATE", "playtime_forever": 1200, "rtime_last_played": 1730000000}
				]
			}
		}`))
	}))
	defer srv.Close()

	scanRes, err := c.Import.FetchSteamOwnedGamesFromBaseURL(srv.URL, "76561198000000000", "k")
	if err != nil {
		t.Fatalf("FetchSteamOwnedGamesFromBaseURL failed: %v", err)
	}
	if len(scanRes.Games) != 2 {
		t.Fatalf("expected 2 Steam candidates, got %d", len(scanRes.Games))
	}

	applyRes, err := c.Import.ImportSteamGames([]domain.SteamImportSelection{
		{AppID: 1230140, Name: "ATRI -My Dear Moments-", PlaytimeSeconds: &s1, LaunchMode: "steam"},
		{AppID: 412830, Name: "STEINS;GATE", PlaytimeSeconds: &s2, LaunchMode: "steam"},
	})
	if err != nil {
		t.Fatalf("ImportSteamGames failed: %v", err)
	}
	if len(applyRes.Updated) != 1 || len(applyRes.Created) != 1 {
		t.Fatalf("expected 1 updated and 1 created, got %+v", applyRes)
	}
	if applyRes.Updated[0].ExecutablePath != "steam://rungameid/1230140" {
		t.Fatalf("matched game without a launcher did not acquire its Steam target: %q", applyRes.Updated[0].ExecutablePath)
	}
	if applyRes.Updated[0].TotalPlaySeconds != 3600 || applyRes.Updated[0].SteamPlaySeconds != 18000 {
		t.Fatalf("Steam playtime polluted TotalPlaySeconds! got total=%d steam=%d", applyRes.Updated[0].TotalPlaySeconds, applyRes.Updated[0].SteamPlaySeconds)
	}
	if applyRes.Created[0].ExecutablePath != "steam://rungameid/412830" || applyRes.Created[0].TotalPlaySeconds != 0 {
		t.Fatalf("unexpected created Steam game: %+v", applyRes.Created[0])
	}

	// Re-importing same Steam game must be idempotent (update, never duplicate or stack playtime)
	apply2, err := c.Import.ImportSteamGames([]domain.SteamImportSelection{
		{AppID: 1230140, Name: "ATRI -My Dear Moments-", PlaytimeSeconds: &s3, LaunchMode: "steam"},
	})
	if err != nil || len(apply2.Updated) != 1 || len(apply2.Created) != 0 || apply2.Updated[0].TotalPlaySeconds != 3600 || apply2.Updated[0].SteamPlaySeconds != 19200 {
		t.Fatalf("idempotent re-import failed: %+v err=%v", apply2, err)
	}

	// Add manual play session on 2026-05-11 (90 minutes = 5400s)
	manualUpdated, err := c.Session.AddManualPlaySession(domain.AddManualSessionRequest{
		GameID:          "g-existing",
		Date:            "2026-05-11",
		DurationMinutes: 90,
		Note:            "推完亚托莉线",
	})
	if err != nil {
		t.Fatalf("AddManualPlaySession failed: %v", err)
	}
	if manualUpdated.TotalPlaySeconds != 3600+5400 || manualUpdated.PlayCount != 2 {
		t.Fatalf("unexpected totals after manual session: %+v", manualUpdated)
	}
	reloadedManual, err := c.Repo.GetGame(ctx, "g-existing")
	if err != nil || len(reloadedManual.Sessions) != 2 || reloadedManual.Sessions[1].Note != "推完亚托莉线" {
		t.Fatalf("expected manual session note to persist across reload, got %+v err=%v", reloadedManual.Sessions, err)
	}

	stats, err := c.Session.GetPlayStats(2026)
	if err != nil {
		t.Fatalf("GetPlayStats failed: %v", err)
	}
	// Strictly 3600 + 5400 = 9000s (must NOT include 7200s adjustment or 19200s+72000s Steam playtime!)
	if stats.TotalSeconds != 9000 || stats.TotalSessions != 2 || stats.ActiveDays != 2 || stats.LongestStreakDays != 2 {
		t.Fatalf("unexpected stats summary (check adjustment/steam exclusion!): %+v", stats)
	}
	if stats.MonthlySeconds[4] != 9000 { // May is index 4
		t.Fatalf("expected May seconds 9000, got %d", stats.MonthlySeconds[4])
	}
	// Date-only entries count in the day/month totals, but must not invent a clock time.
	if stats.HourlySeconds != ([24]int64{20: 3600}) || stats.HourlySessions != ([24]int{20: 1}) {
		t.Fatalf("expected only the timed 20:00 session in hourly stats, got seconds=%v sessions=%v", stats.HourlySeconds, stats.HourlySessions)
	}
}

func TestAutoBackupOnSessionExitAndPrune(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "userData")
	emitter := &recordingEmitter{}
	c, err := app.NewContainer(app.Config{
		UserDataDir:      userData,
		SkipStartupAsync: true,
		Emitter:          emitter,
		Dialogs:          &stubDialogs{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	ctx := context.Background()
	saveDir := filepath.Join(tmp, "game-saves")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "slot.dat"), []byte("save-v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	g := domain.Game{
		ID:        "g-auto-backup",
		Title:     "Auto Backup Game",
		SavePaths: []string{saveDir},
		Status:    domain.StatusInProgress,
		Tags:      []string{},
		CreatedAt: "2026-01-01T00:00:00Z",
		UpdatedAt: "2026-01-01T00:00:00Z",
	}
	if err := c.Repo.UpsertGame(ctx, g); err != nil {
		t.Fatal(err)
	}

	if _, err := c.Backup.SaveCloudSyncSettings(domain.SaveCloudSyncSettingsRequest{
		Enabled:           false,
		AutoBackupOnExit:  true,
		MaxBackupsPerGame: 1,
	}); err != nil {
		t.Fatal(err)
	}

	bPinned, err := c.Backup.CreateSaveBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Backup.PinSaveBackup(g.ID, bPinned.ID, true, "keep"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	bOldUnpinned, err := c.Backup.CreateSaveBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := c.Sessions.StartSession(ctx, session.StartParams{
		GameID:            g.ID,
		SessionID:         "sess-auto-1",
		StartedAt:         time.Now().UTC().Format(time.RFC3339Nano),
		TrackPlayTime:     true,
		StartFrozenReason: "access-denied",
	}, false); err != nil {
		t.Fatal(err)
	}
	if err := c.Session.ForceEndSession("sess-auto-1"); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	var list []domain.SaveBackup
	for time.Now().Before(deadline) {
		list, err = c.Backup.ListSaveBackups(g.ID)
		if err == nil {
			hasAutoExit := false
			for _, b := range list {
				if b.Reason == "auto-exit" {
					hasAutoExit = true
				}
			}
			if hasAutoExit && len(list) == 2 {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}

	if len(list) != 2 {
		t.Fatalf("expected 2 backups (1 pinned + 1 newest auto-exit), got %d: %+v", len(list), list)
	}
	seenIDs := map[string]bool{}
	for _, b := range list {
		seenIDs[b.ID] = true
	}
	if !seenIDs[bPinned.ID] {
		t.Fatalf("pinned backup %s must never be pruned", bPinned.ID)
	}
	if seenIDs[bOldUnpinned.ID] {
		t.Fatalf("old unpinned backup %s should have been pruned", bOldUnpinned.ID)
	}
}
