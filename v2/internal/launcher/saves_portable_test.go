package launcher

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPortablePathFoldingAndRebindRestore(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "userData")
	oldInstall := filepath.Join(tmp, "C_Drive", "Games", "MyGal")
	newInstall := filepath.Join(tmp, "D_Drive", "Reinstalled", "MyGal")
	oldSaveDir := filepath.Join(oldInstall, "savedata")
	newSaveDir := filepath.Join(newInstall, "savedata")

	env := &PortablePathEnv{
		Documents:    filepath.Join(tmp, "Users", "Test", "Documents"),
		AppData:      filepath.Join(tmp, "Users", "Test", "AppData", "Roaming"),
		LocalAppData: filepath.Join(tmp, "Users", "Test", "AppData", "Local"),
	}

	if err := os.MkdirAll(oldSaveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldSaveDir, "save01.dat"), []byte("chapter-5"), 0o644); err != nil {
		t.Fatal(err)
	}

	t1 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	backup, err := CreateSaveBackupWithOptions(userData, "game-rebind", []string{oldSaveDir}, SaveBackupOptions{
		Reason:      "archive",
		InstallPath: oldInstall,
		Pinned:      true,
		Note:        "全线通关终版存档",
		Env:         env,
	}, t1)
	if err != nil {
		t.Fatalf("CreateSaveBackupWithOptions failed: %v", err)
	}
	if !backup.Pinned || backup.Note != "全线通关终版存档" {
		t.Fatalf("expected pinned/note preserved, got %+v", backup)
	}
	if len(backup.Sources) != 1 || backup.Sources[0].PortablePath != `%GAME_DIR%\savedata` {
		t.Fatalf("expected folded portable path %%GAME_DIR%%\\savedata, got %+v", backup.Sources)
	}

	// Verify Documents/AppData/LocalAppData folding too.
	appDataSave := filepath.Join(env.AppData, "Yuzusoft", "Senren")
	if got := FoldPortableSavePath(appDataSave, oldInstall, env); got != `%APPDATA%\Yuzusoft\Senren` {
		t.Fatalf("unexpected APPDATA fold: %q", got)
	}
	if got := ExpandPortableSavePath(`%DOCUMENTS%\Key\Save`, newInstall, env); got != filepath.Join(env.Documents, "Key", "Save") {
		t.Fatalf("unexpected DOCUMENTS expand: %q", got)
	}

	// Restore onto a brand-new drive where newSaveDir does NOT exist yet!
	t2 := t1.Add(time.Hour)
	_, preRestore, err := RestoreSaveBackupWithOptions(userData, "game-rebind", []string{newSaveDir}, backup.ID, RestoreSaveOptions{
		InstallPath: newInstall,
		Env:         env,
	}, t2)
	if err != nil {
		t.Fatalf("RestoreSaveBackupWithOptions into missing dir failed: %v", err)
	}
	if preRestore.ID != "" {
		t.Fatalf("expected empty preRestore when target dir did not exist yet, got %+v", preRestore)
	}
	gotData, err := os.ReadFile(filepath.Join(newSaveDir, "save01.dat"))
	if err != nil || string(gotData) != "chapter-5" {
		t.Fatalf("expected restored save01.dat=chapter-5, got %q err=%v", string(gotData), err)
	}

	// Modify newSaveDir and restore again -> MUST create before-restore snapshot!
	if err := os.WriteFile(filepath.Join(newSaveDir, "save01.dat"), []byte("chapter-6"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, pre2, err := RestoreSaveBackupWithOptions(userData, "game-rebind", []string{newSaveDir}, backup.ID, RestoreSaveOptions{
		InstallPath: newInstall,
		Env:         env,
	}, t2.Add(time.Minute))
	if err != nil {
		t.Fatalf("second restore failed: %v", err)
	}
	if pre2.ID == "" || pre2.Reason != "before-restore" {
		t.Fatalf("expected mandatory before-restore backup, got %+v", pre2)
	}
}

func TestPinDeleteAndPruneSaveBackupsNeverDeletesPinned(t *testing.T) {
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "userData")
	saveDir := filepath.Join(tmp, "saves")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "s.dat"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	base := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	b1, err := CreateSaveBackupWithOptions(userData, "g1", []string{saveDir}, SaveBackupOptions{Reason: "auto-exit"}, base)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := CreateSaveBackupWithOptions(userData, "g1", []string{saveDir}, SaveBackupOptions{Reason: "auto-exit"}, base.Add(1*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	b3, err := CreateSaveBackupWithOptions(userData, "g1", []string{saveDir}, SaveBackupOptions{Reason: "auto-exit"}, base.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	pinned, err := PinSaveBackup(userData, "g1", b1.ID, true, "留档")
	if err != nil || !pinned.Pinned || pinned.Note != "留档" {
		t.Fatalf("PinSaveBackup failed: %+v err=%v", pinned, err)
	}

	// Keep max 1 unpinned -> b2 should be deleted, b1 (pinned) and b3 (newest unpinned) must survive!
	deleted, err := PruneSaveBackups(userData, "g1", 1)
	if err != nil {
		t.Fatalf("PruneSaveBackups failed: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 deleted, got %d", deleted)
	}

	list, err := ListSaveBackups(userData, "g1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 remaining backups (b1 pinned + b3), got %d", len(list))
	}
	ids := map[string]bool{}
	for _, b := range list {
		ids[b.ID] = true
	}
	if !ids[b1.ID] || !ids[b3.ID] || ids[b2.ID] {
		t.Fatalf("unexpected remaining backup set: %+v", ids)
	}

	if err := DeleteSaveBackup(userData, "g1", b3.ID); err != nil {
		t.Fatalf("DeleteSaveBackup failed: %v", err)
	}
	list2, _ := ListSaveBackups(userData, "g1")
	if len(list2) != 1 || list2[0].ID != b1.ID {
		t.Fatalf("expected only pinned b1 remaining, got %+v", list2)
	}
}
