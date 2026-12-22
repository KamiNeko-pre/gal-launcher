package storage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestLegacyImporterParityAndCorruptRejection(t *testing.T) {
	ctx := context.Background()
	repo := openTestRepo(t)
	legacyDir := t.TempDir()
	libDir := filepath.Join(legacyDir, "library")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	gamesDoc := map[string]any{
		"version":  3,
		"revision": 7,
		"bookshelves": []map[string]any{
			{"id": "shelf-1", "name": "精选", "createdAt": "2026-01-01T00:00:00Z"},
		},
		"games": []map[string]any{
			{
				"id":               "g-unicode",
				"title":            "CLANNAD",
				"originalTitle":    "クラナド",
				"titleAliases":     []any{"CLANNAD Full Voice", map[string]any{"title": "团子大家族", "language": "zh"}},
				"developer":        "Key",
				"releaseDate":      "2004-04-28",
				"installPath":      `D:\游戏\CLANNAD`,
				"executablePath":   `D:\游戏\CLANNAD\SiglusEngine.exe`,
				"workingDirectory": `D:\游戏\CLANNAD`,
				"coverPath":        `D:\游戏\CLANNAD\cover.jpg`,
				"backgroundPath":   "",
				"status":           "已通关",
				"tags":             []string{"校园", "感人"},
				"rating":           9.5,
				"bgmScore":         9.3,
				"playCount":        3,
				"totalPlaySeconds": 12345,
				"bookshelfIds":     []string{"shelf-1"},
				"sessions": []map[string]any{
					{"sessionId": "s1", "startedAt": "2026-01-02T10:00:00Z", "endedAt": "2026-01-02T11:00:00Z", "durationSeconds": 3600},
				},
				"createdAt": "2026-01-01T00:00:00Z",
				"updatedAt": "2026-01-02T11:00:00Z",
			},
			{
				"id":               "g-unfiled",
				"title":            "Unfiled VN",
				"originalTitle":    "未分類",
				"status":           "未开始",
				"tags":             []string{},
				"totalPlaySeconds": 55,
				"bookshelfIds":     []string{},
				"createdAt":        "2026-01-03T00:00:00Z",
				"updatedAt":        "2026-01-03T00:00:00Z",
			},
		},
		"collectionPreferences": map[string]any{
			"all":           map[string]any{"sort": "manual", "direction": "asc", "gameOrderIds": []string{"g-unfiled", "g-unicode"}},
			"shelf:shelf-1": map[string]any{"sort": "title", "direction": "asc", "gameOrderIds": []string{"g-unicode"}},
		},
	}
	gamesBytes, _ := json.MarshalIndent(gamesDoc, "", "  ")
	gamesFile := filepath.Join(libDir, "games.json")
	if err := os.WriteFile(gamesFile, gamesBytes, 0o644); err != nil {
		t.Fatalf("write games.json: %v", err)
	}

	journalBytes := []byte(`{"sess-live":{"gameId":"g-unfiled","sessionId":"sess-live","startedAt":"2026-02-01T10:00:00Z","startedMs":1769940000000,"snapshotSeconds":420}}`)
	if err := os.WriteFile(filepath.Join(libDir, "play-session-journal.json"), journalBytes, 0o644); err != nil {
		t.Fatalf("write journal: %v", err)
	}

	// Legacy recently-removed.json with duplicate IDs and missing expiresAt
	trashBytes := []byte(`{"version":1,"entries":[
		{"id":"old-1","removedAt":"2026-05-01T00:00:00Z","game":{"id":"old-1","title":"Older"}},
		{"id":"old-1","removedAt":"2026-05-10T00:00:00Z","game":{"id":"old-1","title":"Newer"}}
	]}`)
	if err := os.WriteFile(filepath.Join(libDir, "recently-removed.json"), trashBytes, 0o644); err != nil {
		t.Fatalf("write trash: %v", err)
	}

	prefsBytes := []byte(`{"startFullscreen":true,"metadataProviders":{"disabled":["steam"],"capabilityOff":{"bangumi":["rating"]}}}`)
	if err := os.WriteFile(filepath.Join(legacyDir, "launcher-preferences.json"), prefsBytes, 0o644); err != nil {
		t.Fatalf("write prefs: %v", err)
	}

	storageBytes := []byte(`{"cacheRoot":"D:\\缓存\\gal","cacheLimitBytes":536870912}`)
	if err := os.WriteFile(filepath.Join(libDir, "storage-settings.json"), storageBytes, 0o644); err != nil {
		t.Fatalf("write storage settings: %v", err)
	}

	report, err := repo.ImportLegacyUserData(ctx, legacyDir)
	if err != nil {
		t.Fatalf("ImportLegacyUserData: %v", err)
	}
	if !report.ParityVerified || report.GamesImported != 2 || report.TotalPlaySeconds != 12400 || report.ActiveJournalCount != 1 || report.TrashImported != 1 {
		t.Fatalf("unexpected import report: %+v", report)
	}

	// Verify journal and trash survive closing & reopening the SQLite database.
	dbPath := repo.Path()
	_ = repo.Close()
	reopened, err := Open(dbPath)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer reopened.Close()
	repo = reopened

	unfiledGame, err := repo.GetGame(ctx, "g-unfiled")
	if err != nil {
		t.Fatalf("GetGame g-unfiled: %v", err)
	}
	if unfiledGame.CurrentSessionID == nil || *unfiledGame.CurrentSessionID != "sess-live" ||
		unfiledGame.CurrentSessionObservedSecs == nil || *unfiledGame.CurrentSessionObservedSecs != 420 {
		t.Fatalf("in-flight journal did not survive DB reopen: %+v", unfiledGame)
	}
	persistedJournal, err := repo.ListPlaySessionJournal(ctx)
	if err != nil || persistedJournal["sess-live"].SnapshotSeconds != 420 {
		t.Fatalf("ListPlaySessionJournal mismatch: %+v (err=%v)", persistedJournal, err)
	}
	trashList, err := repo.ListRecentlyRemoved(ctx, time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC))
	if err != nil || len(trashList) != 1 || trashList[0].Game.Title != "Newer" {
		t.Fatalf("expected deduplicated unexpired trash entry 'Newer', got %+v (err=%v)", trashList, err)
	}

	// Verify read-only guarantee on legacy games.json
	afterBytes, _ := os.ReadFile(gamesFile)
	if string(afterBytes) != string(gamesBytes) {
		t.Fatalf("legacy games.json was modified during import")
	}

	// Corrupt JSON must return ErrLibraryCorrupt with preserved bytes and NOT wipe existing SQLite data.
	corruptDir := t.TempDir()
	corruptLib := filepath.Join(corruptDir, "library")
	_ = os.MkdirAll(corruptLib, 0o755)
	corruptPayload := []byte(`{"version": 3, "games": [ { "id": "broken" `)
	_ = os.WriteFile(filepath.Join(corruptLib, "games.json"), corruptPayload, 0o644)

	_, err = repo.ImportLegacyUserData(ctx, corruptDir)
	if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrLibraryCorrupt {
		t.Fatalf("expected ErrLibraryCorrupt, got %v", err)
	}
	de, ok := err.(*domain.DomainError)
	if !ok || string(de.PreservedBytes) != string(corruptPayload) {
		t.Fatalf("expected PreservedBytes to retain corrupt file contents")
	}

	// Future version must be blocked cleanly.
	futureDir := t.TempDir()
	futureLib := filepath.Join(futureDir, "library")
	_ = os.MkdirAll(futureLib, 0o755)
	_ = os.WriteFile(filepath.Join(futureLib, "games.json"), []byte(`{"version": 99, "games": []}`), 0o644)
	_, err = repo.ImportLegacyUserData(ctx, futureDir)
	if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrFutureVersion {
		t.Fatalf("expected ErrFutureVersion, got %v", err)
	}

	// Existing SQLite games remain intact after failed imports.
	stillThere, err := repo.ListGames(ctx)
	if err != nil || len(stillThere) != 2 {
		t.Fatalf("existing games were affected by failed import: len=%d err=%v", len(stillThere), err)
	}
}

func TestPortableBackupSameFilenameSHA256NoCollision(t *testing.T) {
	ctx := context.Background()
	repo := openTestRepo(t)
	now := time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC)

	srcDirA := filepath.Join(t.TempDir(), "游戏A")
	srcDirB := filepath.Join(t.TempDir(), "游戏B")
	_ = os.MkdirAll(srcDirA, 0o755)
	_ = os.MkdirAll(srcDirB, 0o755)

	coverA := filepath.Join(srcDirA, "cover.jpg")
	coverB := filepath.Join(srcDirB, "cover.jpg")
	bytesA := []byte("IMAGE_CONTENT_ALPHA_001")
	bytesB := []byte("IMAGE_CONTENT_BETA_002")
	_ = os.WriteFile(coverA, bytesA, 0o644)
	_ = os.WriteFile(coverB, bytesB, 0o644)

	_, _ = repo.SaveMachinePreferences(ctx, domain.MachinePreferences{StartFullscreen: true})
	_ = repo.UpsertGame(ctx, domain.Game{ID: "ga", Title: "Game A", CoverPath: coverA, BackgroundPath: coverA, Status: domain.StatusNotStarted, Tags: []string{}})
	_ = repo.UpsertGame(ctx, domain.Game{ID: "gb", Title: "Game B", CoverPath: coverB, BackgroundPath: `D:\missing\bg.png`, Status: domain.StatusNotStarted, Tags: []string{}})
	_ = repo.UpsertGame(ctx, domain.Game{ID: "gc", Title: "Game C", CoverPath: "https://example.com/cover.jpg", BackgroundPath: "data:image/png;base64,AAAA", Status: domain.StatusNotStarted, Tags: []string{}})

	backupFile := filepath.Join(t.TempDir(), "portable-backup.json")
	exportReport, err := repo.ExportPortableBackup(ctx, backupFile, now)
	if err != nil {
		t.Fatalf("ExportPortableBackup: %v", err)
	}
	if len(exportReport.Copied) != 2 || len(exportReport.Missing) != 1 {
		t.Fatalf("expected 2 copied and 1 missing, got copied=%d missing=%d", len(exportReport.Copied), len(exportReport.Missing))
	}
	if exportReport.Copied[0].SHA256 == exportReport.Copied[1].SHA256 {
		t.Fatalf("different image contents produced identical SHA256")
	}

	// Verify machine preferences are NOT in exported JSON.
	rawExport, _ := os.ReadFile(backupFile)
	if len(rawExport) == 0 || strings.Contains(string(rawExport), "startFullscreen") {
		t.Fatalf("machine preferences leaked into portable backup")
	}

	// Import into a brand new repository and verify both covers exist with distinct bytes.
	targetRepo := openTestRepo(t)
	archiveDir := filepath.Join(t.TempDir(), "assets")
	importReport, err := targetRepo.ImportPortableBackup(ctx, backupFile, archiveDir)
	if err != nil {
		t.Fatalf("ImportPortableBackup: %v", err)
	}
	if importReport.Restored == 0 {
		t.Fatalf("expected restored images > 0")
	}
	ga, err := targetRepo.GetGame(ctx, "ga")
	if err != nil {
		t.Fatalf("GetGame ga: %v", err)
	}
	gb, err := targetRepo.GetGame(ctx, "gb")
	if err != nil {
		t.Fatalf("GetGame gb: %v", err)
	}
	if ga.CoverPath == gb.CoverPath {
		t.Fatalf("same-filename images collided on import: %q", ga.CoverPath)
	}
	gotA, _ := os.ReadFile(ga.CoverPath)
	gotB, _ := os.ReadFile(gb.CoverPath)
	if string(gotA) != string(bytesA) || string(gotB) != string(bytesB) {
		t.Fatalf("restored image bytes mismatch")
	}
	if gb.BackgroundPath != "" {
		t.Fatalf("expected missing background to clear to empty string, got %q", gb.BackgroundPath)
	}
	gc, err := targetRepo.GetGame(ctx, "gc")
	if err != nil {
		t.Fatalf("GetGame gc: %v", err)
	}
	if gc.CoverPath != "https://example.com/cover.jpg" || gc.BackgroundPath != "data:image/png;base64,AAAA" {
		t.Fatalf("remote/data URLs were wiped on portable import: cover=%q bg=%q", gc.CoverPath, gc.BackgroundPath)
	}

	// Verify filenames starting with ".." (e.g. "..cover.jpg") inside backupDir are NOT rejected as traversal.
	dotDir := t.TempDir()
	dotAssets := filepath.Join(dotDir, "dot.assets")
	_ = os.MkdirAll(dotAssets, 0o755)
	_ = os.WriteFile(filepath.Join(dotAssets, "..cover.jpg"), bytesA, 0o644)
	dotBackup := filepath.Join(dotDir, "dot.json")
	_ = os.WriteFile(dotBackup, []byte(`{"version":3,"games":[{"id":"gd","title":"Dot","coverPath":"dot.assets/..cover.jpg"}]}`), 0o644)
	dotRepo := openTestRepo(t)
	if _, err := dotRepo.ImportPortableBackup(ctx, dotBackup, archiveDir); err != nil {
		t.Fatalf("ImportPortableBackup dot filename: %v", err)
	}
	gd, _ := dotRepo.GetGame(ctx, "gd")
	if gd.CoverPath == "" {
		t.Fatalf("expected ..cover.jpg to import cleanly without false traversal rejection")
	}
}

func TestLegacyImporterRejectsEmptyAndUnrelatedJSON(t *testing.T) {
	ctx := context.Background()
	repo := openTestRepo(t)

	// 1. Empty directory
	emptyDir := t.TempDir()
	if _, err := repo.ImportLegacyUserData(ctx, emptyDir); err == nil {
		t.Fatal("expected empty directory to return ErrValidation")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrValidation {
		t.Fatalf("expected ErrValidation for empty dir, got %v", err)
	}

	// 2. Directory containing only an unrelated JSON config file
	unrelatedDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(unrelatedDir, "config.json"), []byte(`{"theme":"dark","lang":"zh"}`), 0o644)
	if _, err := repo.ImportLegacyUserData(ctx, unrelatedDir); err == nil {
		t.Fatal("expected directory with unrelated JSON to return ErrValidation")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrValidation {
		t.Fatalf("expected ErrValidation for unrelated JSON dir, got %v", err)
	}

	// 3. Wrong file path passed directly instead of a userData directory
	wrongFile := filepath.Join(t.TempDir(), "random.json")
	_ = os.WriteFile(wrongFile, []byte(`{"foo":"bar"}`), 0o644)
	if _, err := repo.ImportLegacyUserData(ctx, wrongFile); err == nil {
		t.Fatal("expected unrelated file path to return ErrValidation")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrValidation {
		t.Fatalf("expected ErrValidation for unrelated file path, got %v", err)
	}

	// 4. library/games.json with unrelated JSON shape
	badShapeDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(badShapeDir, "library"), 0o755)
	_ = os.WriteFile(filepath.Join(badShapeDir, "library", "games.json"), []byte(`{"hello":"world"}`), 0o644)
	if _, err := repo.ImportLegacyUserData(ctx, badShapeDir); err == nil {
		t.Fatal("expected invalid library/games.json shape to fail")
	}

	// 5. Counterexample: valid empty legacy games.json (explicit games array) still succeeds.
	validEmptyDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(validEmptyDir, "library"), 0o755)
	_ = os.WriteFile(filepath.Join(validEmptyDir, "library", "games.json"), []byte(`{"version":3,"games":[]}`), 0o644)
	rep, err := repo.ImportLegacyUserData(ctx, validEmptyDir)
	if err != nil || rep.GamesImported != 0 || !rep.ParityVerified {
		t.Fatalf("expected valid legacy games.json with empty array to succeed, got rep=%+v err=%v", rep, err)
	}
}
