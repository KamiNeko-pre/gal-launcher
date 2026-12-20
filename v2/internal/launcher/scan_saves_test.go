package launcher

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestScanLaunchCandidatesAndPEClassification(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Library")
	gameA := filepath.Join(root, "作品A")
	gameB := filepath.Join(root, "作品B")
	writeMinimalGUIPE(t, filepath.Join(gameA, "game.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(gameA, "GAME_CHS.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(gameA, "config.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(gameA, "data", "nested-helper.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(gameB, "start.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(gameB, "cli-tool.exe"), 3) // Console subsystem -> needsReview
	if err := os.WriteFile(filepath.Join(gameB, "disc.iso"), []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := ScanLaunchCandidates(context.Background(), root, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanLaunchCandidates failed: %v", err)
	}
	if res.GameFolderCount != 2 {
		t.Fatalf("expected 2 game folders, got %d", res.GameFolderCount)
	}

	var foundChs, foundCLI bool
	for _, c := range res.Candidates {
		if strings.EqualFold(filepath.Base(c.ExecutablePath), "GAME_CHS.exe") {
			foundChs = true
			if !c.Recommended || c.NeedsReview {
				t.Fatalf("expected GAME_CHS.exe to be recommended, got %+v", c)
			}
		}
		if strings.EqualFold(filepath.Base(c.ExecutablePath), "cli-tool.exe") {
			foundCLI = true
			if c.Recommended || !c.NeedsReview {
				t.Fatalf("expected console subsystem exe to require review, got %+v", c)
			}
		}
	}
	if !foundChs || !foundCLI {
		t.Fatalf("missing expected candidates: chs=%v cli=%v", foundChs, foundCLI)
	}
}

func TestScanLimitsAndCancelPreservesPartialResults(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Roots")
	root1 := filepath.Join(root, "r1")
	root2 := filepath.Join(root, "r2")
	writeMinimalGUIPE(t, filepath.Join(root1, "GameOne", "start.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(root2, "GameTwo", "start.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(root2, "GameThree", "a.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(root2, "GameThree", "b.exe"), 2)

	// Test MaxFiles budget
	limited, err := ScanLaunchCandidates(context.Background(), root2, ScanOptions{MaxFiles: 1})
	if err != nil {
		t.Fatalf("limited scan failed: %v", err)
	}
	if !limited.LimitReached || limited.ScannedFiles != 1 {
		t.Fatalf("expected MaxFiles=1 limitReached, got %+v", limited)
	}

	// Test cancel preserving completed earlier root results
	ctx, cancel := context.WithCancel(context.Background())
	res, err := ScanMultipleRoots(ctx, []string{root1, root2}, ScanOptions{
		OnProgress: func(p domain.LaunchScanProgress) {
			if p.ScannedFiles >= 1 {
				cancel()
			}
		},
	})
	if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrCancelled {
		t.Fatalf("expected ErrCancelled, got %v", err)
	}
	if len(res.Candidates) == 0 {
		t.Fatal("expected completed partial candidates from root1 before cancel")
	}
}

func TestSaveBackupManifestAndRestore(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "app-data")
	saveDir := filepath.Join(tmp, "saves", "slotdir")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "slot1.dat"), []byte("progress-a"), 0o644); err != nil {
		t.Fatal(err)
	}

	t1 := time.Date(2026, 9, 8, 1, 2, 3, 0, time.UTC)
	backup, err := CreateSaveBackup(userData, "game-1", []string{saveDir}, "manual", t1)
	if err != nil {
		t.Fatalf("CreateSaveBackup failed: %v", err)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(backup.Directory, "manifest.json"))
	if err != nil {
		t.Fatalf("manifest.json missing: %v", err)
	}
	var parsed domain.SaveBackup
	if err := json.Unmarshal(manifestBytes, &parsed); err != nil || parsed.ID != backup.ID {
		t.Fatalf("invalid manifest.json: %v", err)
	}

	// Modify save directory
	if err := os.WriteFile(filepath.Join(saveDir, "slot1.dat"), []byte("progress-b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "extra.dat"), []byte("remove-me"), 0o644); err != nil {
		t.Fatal(err)
	}

	t2 := time.Date(2026, 9, 8, 2, 2, 3, 0, time.UTC)
	_, preRestore, err := RestoreSaveBackup(userData, "game-1", []string{saveDir}, backup.ID, t2)
	if err != nil {
		t.Fatalf("RestoreSaveBackup failed: %v", err)
	}

	restoredData, err := os.ReadFile(filepath.Join(saveDir, "slot1.dat"))
	if err != nil || string(restoredData) != "progress-a" {
		t.Fatalf("expected restored progress-a, got %q err=%v", string(restoredData), err)
	}
	if _, err := os.Stat(filepath.Join(saveDir, "extra.dat")); !os.IsNotExist(err) {
		t.Fatalf("expected extra.dat to be removed on restore")
	}
	preData, err := os.ReadFile(filepath.Join(preRestore.Directory, "0", "slot1.dat"))
	if err != nil || string(preData) != "progress-b" {
		t.Fatalf("expected before-restore snapshot to hold progress-b, got %q err=%v", string(preData), err)
	}

	otherSaveDir := filepath.Join(tmp, "other-saves")
	if err := os.MkdirAll(otherSaveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RestoreSaveBackup(userData, "game-1", []string{otherSaveDir}, backup.ID, t2); err == nil {
		t.Fatal("expected error restoring backup with mismatched savePaths")
	}
}

type fakeDirEntry struct {
	name string
	mode fs.FileMode
}

func (e fakeDirEntry) Name() string               { return e.name }
func (e fakeDirEntry) IsDir() bool                { return e.mode.IsDir() }
func (e fakeDirEntry) Type() fs.FileMode          { return e.mode.Type() }
func (e fakeDirEntry) Info() (fs.FileInfo, error) { return fakeFileInfo{name: e.name, isDir: e.mode.IsDir()}, nil }

func TestScanSkipsSymlinksAndRespectsDepthAndFolderCaps(t *testing.T) {
	root := `D:\GamesRoot`
	gameA := filepath.Join(root, "GameA")
	deep := filepath.Join(gameA, "sub")
	blocked := filepath.Join(root, "Blocked")
	folder2 := filepath.Join(root, "GameB")

	fsMock := fakeFS{
		statFn: func(p string) (fs.FileInfo, error) {
			return fakeFileInfo{name: filepath.Base(p), isDir: true}, nil
		},
		readDirFn: func(p string) ([]fs.DirEntry, error) {
			switch p {
			case root:
				return []fs.DirEntry{
					fakeDirEntry{name: "JumpLink", mode: fs.ModeSymlink},
					fakeDirEntry{name: "GameA", mode: fs.ModeDir},
					fakeDirEntry{name: "Blocked", mode: fs.ModeDir},
					fakeDirEntry{name: "GameB", mode: fs.ModeDir},
				}, nil
			case gameA:
				return []fs.DirEntry{
					fakeDirEntry{name: "sub", mode: fs.ModeDir},
				}, nil
			case deep:
				return []fs.DirEntry{
					fakeDirEntry{name: "start.exe", mode: 0},
				}, nil
			case blocked:
				return nil, fs.ErrPermission
			case folder2:
				return []fs.DirEntry{
					fakeDirEntry{name: "start.exe", mode: 0},
				}, nil
			default:
				return nil, nil
			}
		},
	}

	res, err := ScanLaunchCandidates(context.Background(), root, ScanOptions{
		MaxDepth:       IntPtr(0),
		MaxGameFolders: 2,
		FS:             fsMock,
	})
	if err != nil {
		t.Fatalf("ScanLaunchCandidates failed: %v", err)
	}
	if res.SkippedLinks != 1 {
		t.Fatalf("expected 1 skipped symlink, got %d", res.SkippedLinks)
	}
	if res.SkippedDirectories != 1 {
		t.Fatalf("expected 1 unreadable dir, got %d", res.SkippedDirectories)
	}
	if !res.LimitReached {
		t.Fatal("expected limitReached for depth/folder caps")
	}
	var sawDepth, sawFolder, sawSym bool
	for _, it := range res.Items {
		for _, iss := range it.Issues {
			switch iss.Code {
			case "depth-limit":
				sawDepth = true
			case "folder-limit":
				sawFolder = true
			case "symbolic-link":
				sawSym = true
			}
		}
	}
	if !sawDepth || !sawFolder || !sawSym {
		t.Fatalf("missing expected issues: depth=%v folder=%v sym=%v", sawDepth, sawFolder, sawSym)
	}
}

func TestScanGenericGalgameNamesAndWrapperCategoryUnwrapping(t *testing.T) {
	root := filepath.Join(t.TempDir(), "GalLibrary")

	// 1. Ordinary Galgame exe name alongside maintenance/console tools -> should auto-recommend!
	single := filepath.Join(root, "千恋万花")
	writeMinimalGUIPE(t, filepath.Join(single, "senren.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(single, "unins000.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(single, "cli-helper.exe"), 3)

	// 2. Category/publisher wrapper folder containing two nested game folders -> unwrap into 2 games!
	yuzu := filepath.Join(root, "柚子社合集")
	writeMinimalGUIPE(t, filepath.Join(yuzu, "魔女的夜宴", "sabbat.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(yuzu, "魔女的夜宴", "config.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(yuzu, "RIDDLE JOKER", "riddle.exe"), 2)

	// 3. Ambiguous dual valid GUI exes at same depth -> stays needsReview!
	ambiguous := filepath.Join(root, "双版本游戏")
	writeMinimalGUIPE(t, filepath.Join(ambiguous, "alpha.exe"), 2)
	writeMinimalGUIPE(t, filepath.Join(ambiguous, "beta.exe"), 2)

	res, err := ScanLaunchCandidates(context.Background(), root, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanLaunchCandidates failed: %v", err)
	}
	if res.GameFolderCount != 4 {
		t.Fatalf("expected 4 game folders (1 single + 2 unwrapped + 1 ambiguous), got %d", res.GameFolderCount)
	}

	byBase := make(map[string]domain.LaunchCandidate)
	for _, c := range res.Candidates {
		byBase[strings.ToLower(filepath.Base(c.ExecutablePath))] = c
	}

	for _, want := range []struct {
		exe   string
		title string
	}{
		{"senren.exe", "千恋万花"},
		{"sabbat.exe", "魔女的夜宴"},
		{"riddle.exe", "RIDDLE JOKER"},
	} {
		got, ok := byBase[want.exe]
		if !ok {
			t.Fatalf("missing expected candidate %s", want.exe)
		}
		if !got.Recommended || got.NeedsReview {
			t.Fatalf("expected %s to be auto-recommended, got %+v", want.exe, got)
		}
		if got.Title != want.title {
			t.Fatalf("expected %s title=%q, got %q (installPath=%q)", want.exe, want.title, got.Title, got.InstallPath)
		}
	}

	if byBase["alpha.exe"].Recommended || byBase["beta.exe"].Recommended {
		t.Fatalf("expected ambiguous dual GUI exes to remain unrecommended: alpha=%+v beta=%+v", byBase["alpha.exe"], byBase["beta.exe"])
	}
}

