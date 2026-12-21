package launcher

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

func TestConfirmLaunchWrapperExitAndPIDReuse(t *testing.T) {
	// Case A: wrapper returns Exited: false at WaitExitTimeout, then spawns game and exits
	// before first snapshot (launched PID absent from byPID).
	ids, err := ConfirmLaunchObservation(context.Background(), win32.LaunchProcessInfo{
		ProcessID: 100,
		Exited:    false,
	}, ConfirmOptions{
		NotBeforeTicks: 400,
		Timeout:        50 * time.Millisecond,
		RetryInterval:  time.Millisecond,
		Adapter: &fakeProcessAdapter{
			snapshots: [][]domain.ProcessIdentity{
				{
					{PID: 200, ParentPID: 100, CreationTime: 450, ImagePath: `D:\Games\G\game.exe`},
					{PID: 201, ParentPID: 200, CreationTime: 460, ImagePath: `D:\Games\G\worker.exe`},
				},
			},
			owners: []uint32{200},
		},
		Sleep: func(context.Context, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatalf("expected child of wrapper that exited after WaitExitTimeout to confirm, got err=%v", err)
	}
	if len(ids) != 2 || ids[0].PID != 200 || ids[0].CreationTime != 450 || ids[1].PID != 201 || ids[1].CreationTime != 460 {
		t.Fatalf("expected window owner 200 first and confirmed worker 201 retained for monitoring, got %+v", ids)
	}

	// Case B (Trap #4): wrapper PID 100 exited (Exited: true) after spawning child PID 2000 at
	// tick 500, and Windows already reused PID 100 for an unrelated process created at tick 600
	// which later spawned PID 3000 at tick 700. Only PID 2000 belongs to this launch.
	ids, err = ConfirmLaunchObservation(context.Background(), win32.LaunchProcessInfo{
		ProcessID: 100,
		Exited:    true,
	}, ConfirmOptions{
		NotBeforeTicks: 300,
		Timeout:        50 * time.Millisecond,
		RetryInterval:  time.Millisecond,
		Adapter: &fakeProcessAdapter{
			snapshots: [][]domain.ProcessIdentity{
				{
					{PID: 100, ParentPID: 4, CreationTime: 600, ImagePath: `C:\Windows\System32\unrelated.exe`},
					{PID: 2000, ParentPID: 100, CreationTime: 500, ImagePath: `D:\Games\G\real.exe`},
					{PID: 3000, ParentPID: 100, CreationTime: 700, ImagePath: `C:\Other\child.exe`},
				},
			},
		},
		Sleep: func(context.Context, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatalf("expected real earlier child PID 2000 despite PID reuse, got err=%v", err)
	}
	if len(ids) != 1 || ids[0].PID != 2000 || ids[0].CreationTime != 500 {
		t.Fatalf("expected ONLY real child PID 2000 (excluding reused PID 100 & child 3000), got %+v", ids)
	}
}

func TestSaveBackupRejectsGameIDAndManifestSnapshotTraversal(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "userData")
	saveDir := filepath.Join(tmp, "saves")
	outsideSecret := filepath.Join(tmp, "outside-secret")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideSecret, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "slot1.dat"), []byte("legit"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outsideSecret, "secret.txt"), []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. SaveBackupRoot & CreateSaveBackup reject traversal gameIDs.
	for _, badID := range []string{`..\..\outside-secret`, `../evil`, `a/b`, `.`, `..`} {
		if _, err := SaveBackupRoot(userData, badID); err == nil {
			t.Fatalf("expected SaveBackupRoot to reject %q", badID)
		}
		if _, err := CreateSaveBackup(userData, badID, []string{saveDir}, "manual", time.Now()); err == nil {
			t.Fatalf("expected CreateSaveBackup to reject %q", badID)
		}
	}

	// 2. RestoreSaveBackup rejects manifest.json tampering pointing outside found.Directory.
	backup, err := CreateSaveBackup(userData, "safe-game", []string{saveDir}, "manual", time.Date(2026, 10, 1, 1, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	for _, badSnap := range []string{filepath.ToSlash(filepath.Join("..", "..", "..", "outside-secret")), `..\..\..\outside-secret`, ".", "..", ""} {
		tampered := backup
		tampered.Sources = []domain.SaveBackupSource{{Path: saveDir, Snapshot: badSnap}}
		raw, err := json.MarshalIndent(tampered, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(backup.Directory, "manifest.json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, err = RestoreSaveBackup(userData, "safe-game", []string{saveDir}, backup.ID, time.Now())
		var de *domain.DomainError
		if !errors.As(err, &de) || de.Code != domain.ErrPathInvalid {
			t.Fatalf("expected ErrPathInvalid for tampered snapshot %q, got err=%v", badSnap, err)
		}
		got, _ := os.ReadFile(filepath.Join(saveDir, "slot1.dat"))
		if string(got) != "legit" {
			t.Fatalf("existing save must remain intact after rejected restore (%s), got %q", badSnap, string(got))
		}
		if _, statErr := os.Stat(filepath.Join(saveDir, "secret.txt")); !os.IsNotExist(statErr) || strings.Contains(string(got), "secret") {
			t.Fatalf("outside secret leaked into save directory")
		}
	}
}
