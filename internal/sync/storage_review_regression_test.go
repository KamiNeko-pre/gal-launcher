package sync

import (
	"gal-launcher-v2/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func TestStorageReviewCannotUploadTooLargeForRestore(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "0")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(2048); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	// Even before the payload reaches this size the manifest counts toward the total.
	_, err = packSaveBackupZip(domain.SaveBackup{ID: "b", Directory: dir, Sources: []domain.SaveBackupSource{{Snapshot: "0", IsFile: true}}}, 2048)
	if code, _ := domain.ErrorCodeOf(err); code != domain.ErrValidation {
		t.Fatalf("upload would make an unrestorable archive: %v", err)
	}
}
