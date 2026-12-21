//go:build windows && amd64

package win32

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestSHFileOpStructLayout(t *testing.T) {
	if got := unsafe.Sizeof(SHFILEOPSTRUCTW{}); got != 56 {
		t.Fatalf("expected SHFILEOPSTRUCTW size 56, got %d", got)
	}
	var op SHFILEOPSTRUCTW
	if off := unsafe.Offsetof(op.PFrom); off != 16 {
		t.Fatalf("expected PFrom offset 16, got %d", off)
	}
	if off := unsafe.Offsetof(op.FFlags); off != 32 {
		t.Fatalf("expected FFlags offset 32, got %d", off)
	}
	if off := unsafe.Offsetof(op.FAnyOperationsAborted); off != 36 {
		t.Fatalf("expected FAnyOperationsAborted offset 36, got %d", off)
	}
	if off := unsafe.Offsetof(op.HNameMappings); off != 40 {
		t.Fatalf("expected HNameMappings offset 40, got %d", off)
	}
}

func TestMoveToRecycleBinValidation(t *testing.T) {
	if err := MoveToRecycleBin(""); err == nil {
		t.Fatalf("expected error for empty path")
	}
	if err := MoveToRecycleBin(`C:\`); err == nil {
		t.Fatalf("expected error for volume root")
	}
	if err := MoveToRecycleBin(filepath.Join(t.TempDir(), "does-not-exist.txt")); err == nil {
		t.Fatalf("expected error for non-existent path")
	}
}

func TestMoveToRecycleBinFileAndDirectory(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(filePath, []byte("recycle-me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MoveToRecycleBin(filePath); err != nil {
		t.Fatalf("MoveToRecycleBin(file) failed: %v", err)
	}
	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Fatalf("expected recycled file to be removed from original path, err=%v", err)
	}

	subDir := filepath.Join(dir, "game-folder")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "data.bin"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MoveToRecycleBin(subDir); err != nil {
		t.Fatalf("MoveToRecycleBin(dir) failed: %v", err)
	}
	if _, err := os.Stat(subDir); !os.IsNotExist(err) {
		t.Fatalf("expected recycled dir to be removed from original path, err=%v", err)
	}
}
