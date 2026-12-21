package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

type recordingDialogProvider struct {
	lastOpenDir string
	returnPath  string
}

func (r *recordingDialogProvider) OpenFile(_, defaultDir string, _ []DialogFilter) (string, error) {
	r.lastOpenDir = defaultDir
	return r.returnPath, nil
}
func (r *recordingDialogProvider) SaveFile(_, _, _ string, _ []DialogFilter) (string, error) {
	return "", nil
}
func (r *recordingDialogProvider) OpenDirectory(_, _ string) (string, error) { return "", nil }
func (r *recordingDialogProvider) ConfirmChoice(_, _ string, _ []string, _, cancelIdx int) (int, error) {
	return cancelIdx, nil
}

func TestResolveDialogDefaultDir(t *testing.T) {
	root := t.TempDir()
	gameDir := filepath.Join(root, "2.2")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(gameDir, "game_v1.1.exe")
	if err := os.WriteFile(exePath, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Existing .exe file -> resolves to its parent directory
	if got := resolveDialogDefaultDir(exePath); got != gameDir {
		t.Fatalf("existing exe: got %q, want %q", got, gameDir)
	}
	// 2. Deleted/renamed .exe inside existing folder -> still opens parent folder
	missingExe := filepath.Join(gameDir, "removed.exe")
	if got := resolveDialogDefaultDir(missingExe); got != gameDir {
		t.Fatalf("missing exe in existing dir: got %q, want %q", got, gameDir)
	}
	// 3. Moved subfolder -> walks up to nearest existing ancestor directory
	movedSubdirExe := filepath.Join(root, "deleted-folder", "nested", "game.exe")
	if got := resolveDialogDefaultDir(movedSubdirExe); got != root {
		t.Fatalf("moved subfolder: got %q, want %q", got, root)
	}
	// 4. Existing directory -> preserved unchanged
	if got := resolveDialogDefaultDir(gameDir); got != gameDir {
		t.Fatalf("existing dir: got %q, want %q", got, gameDir)
	}
	// 5. Empty or relative path -> safely falls back to ""
	if got := resolveDialogDefaultDir(""); got != "" {
		t.Fatalf("empty path: got %q, want empty", got)
	}
	if got := resolveDialogDefaultDir("relative.exe"); got != "" {
		t.Fatalf("relative path: got %q, want empty", got)
	}
}

func TestPickLaunchFileResolvesParentDirectory(t *testing.T) {
	root := t.TempDir()
	gameDir := filepath.Join(root, "tsuki")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldExe := filepath.Join(gameDir, "old.exe")
	newExe := filepath.Join(gameDir, "new.exe")
	if err := os.WriteFile(oldExe, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newExe, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := &recordingDialogProvider{returnPath: newExe}
	c, err := NewContainer(Config{
		UserDataDir:      t.TempDir(),
		SkipStartupAsync: true,
		Dialogs:          rec,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	picked, err := c.Import.PickLaunchFile(oldExe)
	if err != nil {
		t.Fatalf("PickLaunchFile: %v", err)
	}
	if rec.lastOpenDir != gameDir {
		t.Fatalf("OpenFile defaultDir = %q, want parent dir %q", rec.lastOpenDir, gameDir)
	}
	if picked == nil || picked.ExecutablePath != newExe {
		t.Fatalf("picked = %+v, want %q", picked, newExe)
	}
}
