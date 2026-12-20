//go:build windows

package win32

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProcessSnapshotAndIdentityLive(t *testing.T) {
	myPID := uint32(os.Getpid())

	snap, err := ProcessSnapshot()
	if err != nil {
		t.Fatalf("ProcessSnapshot() failed: %v", err)
	}
	if len(snap) == 0 {
		t.Fatal("ProcessSnapshot() returned empty slice")
	}

	var foundSelf bool
	var selfCreation int64
	for _, p := range snap {
		if p.PID == myPID {
			foundSelf = true
			selfCreation = p.CreationTime
			if p.CreationTime <= 0 {
				t.Fatalf("expected positive FILETIME ticks for self, got %d", p.CreationTime)
			}
			if p.ImagePath == "" {
				t.Fatal("expected non-empty ImagePath for self")
			}
			break
		}
	}
	if !foundSelf {
		t.Fatalf("current process PID %d missing from snapshot", myPID)
	}

	obs := ReadProcessIdentity(myPID, selfCreation)
	if obs.State != ProcessAlive {
		t.Fatalf("expected ProcessAlive for self with matching CreationTime, got %+v", obs)
	}

	reused := ReadProcessIdentity(myPID, selfCreation-1000)
	if reused.State != ProcessDead || reused.Reason != "pid-reused" {
		t.Fatalf("expected pid-reused dead verdict on creation time mismatch, got %+v", reused)
	}

	absent := ReadProcessIdentity(0, 0)
	if absent.State != ProcessDead {
		t.Fatalf("expected ProcessDead for PID 0, got %+v", absent)
	}

	rid, err := ProcessIntegrityLevel(myPID)
	if err != nil {
		t.Fatalf("ProcessIntegrityLevel(self) failed: %v", err)
	}
	if rid == 0 {
		t.Fatal("expected non-zero integrity RID")
	}
}

func TestWindowOwnerPIDsLive(t *testing.T) {
	owners, err := WindowOwnerPIDs([]uint32{uint32(os.Getpid())})
	if err != nil {
		t.Fatalf("WindowOwnerPIDs failed: %v", err)
	}
	_ = owners
}

// Regression: each call used to allocate a fresh syscall.NewCallback; Go aborts the whole
// process with "too many callback functions" after ~2,000 allocations.
func TestEnumWindowsCallbackIsReusedLive(t *testing.T) {
	pid := uint32(os.Getpid())
	for i := 0; i < 2100; i++ {
		if _, err := WindowOwnerPIDs([]uint32{pid}); err != nil {
			t.Fatalf("WindowOwnerPIDs call %d failed: %v", i, err)
		}
		if _, _, err := FindLargestVisibleWindow(pid); err != nil {
			t.Fatalf("FindLargestVisibleWindow call %d failed: %v", i, err)
		}
	}
	enumWindowsMu.Lock()
	leaked := len(enumWindowsVisitors)
	enumWindowsMu.Unlock()
	if leaked != 0 {
		t.Fatalf("expected no registered EnumWindows visitors after calls, got %d", leaked)
	}
}

func TestShortcutCOMRoundTripLive(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "中文 目录 (test)")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	targetExe := filepath.Join(dir, "game start.exe")
	if err := os.WriteFile(targetExe, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}

	lnkPath := filepath.Join(dir, "启动游戏.lnk")
	want := ShortcutInfo{
		TargetPath:       targetExe,
		Arguments:        `--locale ja --title "星之梦 & test"`,
		WorkingDirectory: dir,
	}
	if err := CreateShortcut(lnkPath, want); err != nil {
		t.Fatalf("CreateShortcut failed: %v", err)
	}

	got, err := ParseShortcut(lnkPath)
	if err != nil {
		t.Fatalf("ParseShortcut failed: %v", err)
	}
	if !strings.EqualFold(got.TargetPath, want.TargetPath) {
		t.Fatalf("TargetPath mismatch: got %q, want %q", got.TargetPath, want.TargetPath)
	}
	if got.Arguments != want.Arguments {
		t.Fatalf("Arguments mismatch: got %q, want %q", got.Arguments, want.Arguments)
	}
	if !strings.EqualFold(got.WorkingDirectory, want.WorkingDirectory) {
		t.Fatalf("WorkingDirectory mismatch: got %q, want %q", got.WorkingDirectory, want.WorkingDirectory)
	}
}

func TestExtractIconPNGLive(t *testing.T) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	notepad := filepath.Join(sysRoot, "System32", "notepad.exe")
	pngBytes, err := ExtractIconPNG(notepad)
	if err != nil {
		t.Fatalf("ExtractIconPNG(%s) failed: %v", notepad, err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("extracted icon is not valid PNG: %v", err)
	}
	if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		t.Fatalf("unexpected icon dimensions: %v", img.Bounds())
	}

	dataURL, err := ExtractIconDataURL(notepad)
	if err != nil {
		t.Fatalf("ExtractIconDataURL failed: %v", err)
	}
	if !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("unexpected data URL prefix: %s", dataURL[:min(32, len(dataURL))])
	}
}

func TestBatchLaunchAndEscapingLive(t *testing.T) {
	escaped := EscapeCmdArguments(`--url "http://a.test/?x=1&y=(2)|3^4%5"`)
	if strings.Contains(escaped, "&") && !strings.Contains(escaped, "^&") {
		t.Fatalf("expected & to be escaped: %s", escaped)
	}

	dir := filepath.Join(t.TempDir(), "A & (B)")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(dir, "args.txt")
	batPath := filepath.Join(dir, "launch & test.bat")
	batContent := "@echo off\r\nsetlocal DisableDelayedExpansion\r\nset \"RAW=%*\"\r\nsetlocal EnableDelayedExpansion\r\n> \"" + outFile + "\" echo(!RAW!\r\n"
	if err := os.WriteFile(batPath, []byte(batContent), 0o644); err != nil {
		t.Fatal(err)
	}

	info, err := LaunchTarget(LaunchSpec{
		FilePath:         batPath,
		Arguments:        `alpha & beta (100%)`,
		WorkingDirectory: dir,
		HideWindow:       true,
		WaitExitTimeout:  3 * time.Second,
	})
	if err != nil {
		t.Fatalf("LaunchTarget(.bat) failed: %v", err)
	}
	if info.ProcessID == 0 {
		t.Fatal("expected non-zero process ID from batch launch")
	}

	deadline := time.Now().Add(3 * time.Second)
	var raw []byte
	for time.Now().Before(deadline) {
		raw, err = os.ReadFile(outFile)
		if err == nil && len(bytes.TrimSpace(raw)) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("batch output file not created: %v", err)
	}
	if !strings.Contains(string(raw), "alpha & beta (100%)") {
		t.Fatalf("batch received corrupted args: %q", string(raw))
	}
}
