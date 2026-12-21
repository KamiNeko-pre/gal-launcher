package launcher

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestDeriveInstallationStatusArchivedAndWishlist(t *testing.T) {
	deps := StatusDependencies{FS: fakeFS{}}

	archived := domain.Game{
		ID:             "g-arch",
		ExecutablePath: `D:\missing\game.exe`,
		Archived:       true,
		ArchivedAt:     "2026-12-01T00:00:00Z",
	}
	if got := DeriveInstallationStatus(archived, deps); got != "archived" {
		t.Fatalf("expected archived, got %q", got)
	}

	wishlist := domain.Game{
		ID:     "g-wish",
		Status: domain.StatusWantToPlay,
	}
	if got := DeriveInstallationStatus(wishlist, deps); got != "wishlist" {
		t.Fatalf("expected wishlist for want-to-play without exe/iso, got %q", got)
	}

	wantWithMissingExe := domain.Game{
		ID:             "g-want-exe",
		Status:         domain.StatusWantToPlay,
		ExecutablePath: `D:\missing\game.exe`,
	}
	if got := DeriveInstallationStatus(wantWithMissingExe, deps); got != "location-unavailable" {
		t.Fatalf("expected location-unavailable when exe path is configured on unavailable drive, got %q", got)
	}
}

func TestSingleFileAndMixedSaveBackupRestore(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "ud")
	saveFile := filepath.Join(tmp, "saves", "global.sav")
	saveDir := filepath.Join(tmp, "saves", "slots")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(saveFile, []byte("file-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "slot1.dat"), []byte("dir-v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	backup, err := CreateSaveBackup(userData, "game-sf", []string{saveFile, saveDir}, "manual", t1)
	if err != nil {
		t.Fatalf("CreateSaveBackup failed: %v", err)
	}
	if len(backup.Sources) != 2 || !backup.Sources[0].IsFile || backup.Sources[1].IsFile {
		t.Fatalf("expected IsFile=true for file and false for dir, got %+v", backup.Sources)
	}

	// Mutate both file and directory.
	if err := os.WriteFile(saveFile, []byte("file-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "slot1.dat"), []byte("dir-v2"), 0o644); err != nil {
		t.Fatal(err)
	}

	t2 := t1.Add(time.Hour)
	_, preRestore, err := RestoreSaveBackup(userData, "game-sf", []string{saveFile, saveDir}, backup.ID, t2)
	if err != nil {
		t.Fatalf("RestoreSaveBackup failed: %v", err)
	}

	gotFile, err := os.ReadFile(saveFile)
	if err != nil || string(gotFile) != "file-v1" {
		t.Fatalf("expected restored saveFile=file-v1, got %q err=%v", string(gotFile), err)
	}
	gotDirFile, err := os.ReadFile(filepath.Join(saveDir, "slot1.dat"))
	if err != nil || string(gotDirFile) != "dir-v1" {
		t.Fatalf("expected restored slot1.dat=dir-v1, got %q err=%v", string(gotDirFile), err)
	}
	preFile, err := os.ReadFile(filepath.Join(preRestore.Directory, "0"))
	if err != nil || string(preFile) != "file-v2" {
		t.Fatalf("expected preRestore file-v2, got %q err=%v", string(preFile), err)
	}

	// Type mismatch (directory where single-file backup was recorded) must fail cleanly.
	_ = os.Remove(saveFile)
	_ = os.MkdirAll(saveFile, 0o755)
	if _, _, err := RestoreSaveBackup(userData, "game-sf", []string{saveFile, saveDir}, backup.ID, t2); err == nil {
		t.Fatal("expected error when save path type changed from file to directory")
	}
}
