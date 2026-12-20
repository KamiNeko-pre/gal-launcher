package app_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

func stubAppShortcutReader(targets map[string]win32.ShortcutInfo) func(string) (win32.ShortcutInfo, error) {
	return func(lnkPath string) (win32.ShortcutInfo, error) {
		key := strings.ToLower(filepath.Clean(lnkPath))
		if info, ok := targets[key]; ok {
			return info, nil
		}
		return win32.ShortcutInfo{}, os.ErrNotExist
	}
}

func TestThreePillarsPrivacySaveDiscoveryAndFolderDedup(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "ud")
	gameDir := filepath.Join(tmp, "Games", "Senren")
	if err := os.MkdirAll(filepath.Join(gameDir, "savedata_chs"), 0o755); err != nil {
		t.Fatal(err)
	}
	exeA := filepath.Join(gameDir, "senren.exe")
	exeB := filepath.Join(gameDir, "senren_chs.exe")
	lnkA := filepath.Join(gameDir, "senren.lnk")
	for _, p := range []string{exeA, exeB, lnkA} {
		if err := os.WriteFile(p, []byte("stub"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(gameDir, "data.xp3"), []byte("xp3"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gameDir, "savedata_chs", "data00.ksd"), []byte("ksd"), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := app.NewContainer(app.Config{
		UserDataDir:      userData,
		SkipStartupAsync: true,
		ShortcutReader: stubAppShortcutReader(map[string]win32.ShortcutInfo{
			strings.ToLower(filepath.Clean(lnkA)): {TargetPath: exeA},
		}),
	})
	if err != nil {
		t.Fatalf("NewContainer failed: %v", err)
	}
	defer c.Shutdown(context.Background())

	// 1. Privacy settings persistence via WindowService.SetMachinePreferences.
	prefs, err := c.Window.SetMachinePreferences(app.MachinePreferencesPatch{
		Privacy: &domain.PrivacySettings{
			NsfwMode:    "blur-r18",
			HoverReveal: false,
		},
	})
	if err != nil {
		t.Fatalf("SetMachinePreferences(Privacy) failed: %v", err)
	}
	if prefs.Privacy.NsfwMode != "blur-r18" || prefs.Privacy.HoverReveal {
		t.Fatalf("expected persisted blur-r18 + hoverReveal=false, got %+v", prefs.Privacy)
	}

	// 2. Import primary exeA, then test:
	//    (a) importing exeB with DedupeByFolder=true returns existing game (no duplicate!)
	//    (b) importing lnkA pointing to exeA returns existing game even with DedupeByFolder=false!
	//    (c) explicit single-file import of exeB with DedupeByFolder=false still allows distinct multi-game entry!
	first, err := c.Import.ImportGames([]app.PickedLaunchFile{{
		Title:            "千恋万花",
		ExecutablePath:   exeA,
		InstallPath:      gameDir,
		WorkingDirectory: gameDir,
		DedupeByFolder:   true,
	}})
	if err != nil || len(first) != 1 {
		t.Fatalf("first import failed: len=%d err=%v", len(first), err)
	}

	dupFolder, err := c.Import.ImportGames([]app.PickedLaunchFile{{
		Title:            "千恋万花 汉化版",
		ExecutablePath:   exeB,
		InstallPath:      gameDir,
		WorkingDirectory: gameDir,
		DedupeByFolder:   true,
	}})
	if err != nil || len(dupFolder) != 1 || dupFolder[0].ID != first[0].ID {
		t.Fatalf("expected DedupeByFolder=true to return existing game %s, got %+v err=%v", first[0].ID, dupFolder, err)
	}

	dupLnk, err := c.Import.ImportGames([]app.PickedLaunchFile{{
		Title:            "千恋万花 快捷方式",
		ExecutablePath:   lnkA,
		InstallPath:      gameDir,
		WorkingDirectory: gameDir,
		DedupeByFolder:   false,
	}})
	if err != nil || len(dupLnk) != 1 || dupLnk[0].ID != first[0].ID {
		t.Fatalf("expected .lnk targeting exeA to dedupe to %s, got %+v err=%v", first[0].ID, dupLnk, err)
	}

	// 3. Per-game Nsfw patch (true -> false -> ClearNsfw nil).
	nsfwTrue := true
	g1, err := c.Library.PatchGame(first[0].ID, domain.GamePatch{Mode: "manual", Nsfw: &nsfwTrue})
	if err != nil || g1.Nsfw == nil || !*g1.Nsfw {
		t.Fatalf("expected Nsfw=true, got %+v err=%v", g1.Nsfw, err)
	}
	nsfwFalse := false
	g2, err := c.Library.PatchGame(first[0].ID, domain.GamePatch{Mode: "manual", Nsfw: &nsfwFalse})
	if err != nil || g2.Nsfw == nil || *g2.Nsfw {
		t.Fatalf("expected Nsfw=false, got %+v err=%v", g2.Nsfw, err)
	}
	g3, err := c.Library.PatchGame(first[0].ID, domain.GamePatch{Mode: "manual", ClearNsfw: true})
	if err != nil || g3.Nsfw != nil {
		t.Fatalf("expected ClearNsfw to reset Nsfw to nil, got %+v err=%v", g3.Nsfw, err)
	}

	// 4. BackupService.DiscoverSavePathCandidates & backward-compatible FindSavePathCandidates.
	cands, err := c.Backup.DiscoverSavePathCandidates(first[0].ID)
	if err != nil || len(cands) == 0 {
		t.Fatalf("expected discovered save path candidate, got %+v err=%v", cands, err)
	}
	if cands[0].Engine != "Kirikiri" || !strings.HasSuffix(strings.ToLower(cands[0].Path), "savedata_chs") {
		t.Fatalf("expected Kirikiri savedata_chs candidate, got %+v", cands[0])
	}
	legacyPaths, err := c.Backup.FindSavePathCandidates(first[0].ID)
	if err != nil || len(legacyPaths) != len(cands) || legacyPaths[0] != cands[0].Path {
		t.Fatalf("FindSavePathCandidates should match DiscoverSavePathCandidates: legacy=%+v rich=%+v err=%v", legacyPaths, cands, err)
	}

	// 5. Explicit multi-game single-file counterexample: DedupeByFolder=false creates a second entry in same folder.
	explicitSecond, err := c.Import.ImportGames([]app.PickedLaunchFile{{
		Title:            "同目录独立作品",
		ExecutablePath:   exeB,
		InstallPath:      gameDir,
		WorkingDirectory: gameDir,
		DedupeByFolder:   false,
	}})
	if err != nil || len(explicitSecond) != 1 || explicitSecond[0].ID == first[0].ID {
		t.Fatalf("expected explicit DedupeByFolder=false import to allow distinct game in same folder, got %+v err=%v", explicitSecond, err)
	}
}
