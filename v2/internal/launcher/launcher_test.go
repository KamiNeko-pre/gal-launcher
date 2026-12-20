package launcher

import (
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

type fakeFileInfo struct {
	name  string
	isDir bool
	size  int64
}

func (f fakeFileInfo) Name() string       { return f.name }
func (f fakeFileInfo) Size() int64        { return f.size }
func (f fakeFileInfo) Mode() fs.FileMode  { if f.isDir { return fs.ModeDir | 0o755 }; return 0o644 }
func (f fakeFileInfo) ModTime() time.Time { return time.Unix(1700000000, 0) }
func (f fakeFileInfo) IsDir() bool        { return f.isDir }
func (f fakeFileInfo) Sys() any           { return nil }

type fakeFS struct {
	statFn    func(string) (fs.FileInfo, error)
	readDirFn func(string) ([]fs.DirEntry, error)
}

func (f fakeFS) Stat(p string) (fs.FileInfo, error) {
	if f.statFn != nil {
		return f.statFn(p)
	}
	return nil, fs.ErrNotExist
}
func (f fakeFS) ReadDir(p string) ([]fs.DirEntry, error) {
	if f.readDirFn != nil {
		return f.readDirFn(p)
	}
	return nil, fs.ErrNotExist
}
func (f fakeFS) Open(p string) (*os.File, error) { return nil, fs.ErrNotExist }

type fakeProcessAdapter struct {
	snapshots [][]domain.ProcessIdentity
	errs      []error
	owners    []uint32
	idx       int
}

func (f *fakeProcessAdapter) Snapshot() ([]domain.ProcessIdentity, error) {
	i := f.idx
	if i >= len(f.snapshots) && len(f.snapshots) > 0 {
		i = len(f.snapshots) - 1
	}
	f.idx++
	var err error
	if i < len(f.errs) {
		err = f.errs[i]
	}
	var snap []domain.ProcessIdentity
	if i < len(f.snapshots) {
		snap = f.snapshots[i]
	}
	return snap, err
}

func (f *fakeProcessAdapter) WindowOwnerPIDs(pids []uint32) ([]uint32, error) {
	return f.owners, nil
}

func TestBuildLaunchPlanAndShortcutResolution(t *testing.T) {
	game := domain.Game{
		ID:               "g1",
		ExecutablePath:   `D:\Shortcuts\game.lnk`,
		InstallPath:      `D:\Shortcuts`,
		WorkingDirectory: `D:\Shortcuts`,
		LaunchArguments:  "--windowed",
	}
	sc := win32.ShortcutInfo{
		TargetPath:       `D:\Games\MyTitle\bin\game.exe`,
		Arguments:        "--lang jp",
		WorkingDirectory: `D:\Games\MyTitle`,
	}
	launchGame, monitorGame, err := ResolveShortcutLaunch(game, sc)
	if err != nil {
		t.Fatalf("ResolveShortcutLaunch failed: %v", err)
	}
	if launchGame.ExecutablePath != sc.TargetPath {
		t.Fatalf("expected target executable %s, got %s", sc.TargetPath, launchGame.ExecutablePath)
	}
	if launchGame.WorkingDirectory != sc.WorkingDirectory {
		t.Fatalf("expected shortcut cwd %s, got %s", sc.WorkingDirectory, launchGame.WorkingDirectory)
	}
	if launchGame.LaunchArguments != "--lang jp --windowed" {
		t.Fatalf("unexpected merged args: %q", launchGame.LaunchArguments)
	}
	if monitorGame.InstallPath != `D:\Games\MyTitle\bin` {
		t.Fatalf("unexpected monitor installPath: %q", monitorGame.InstallPath)
	}

	plan, err := BuildLaunchPlan(launchGame, &LocaleLaunchOverride{
		ToolPath: `D:\Tools\LEProc.exe`,
		Args:     []string{launchGame.ExecutablePath},
	})
	if err != nil {
		t.Fatalf("BuildLaunchPlan failed: %v", err)
	}
	if !plan.UseLocaleEmulator || plan.ExecutablePath != `D:\Tools\LEProc.exe` {
		t.Fatalf("unexpected LE launch plan: %+v", plan)
	}
	if !strings.Contains(plan.Arguments, `"D:\Games\MyTitle\bin\game.exe" --lang jp --windowed`) {
		t.Fatalf("unexpected combined LE args: %q", plan.Arguments)
	}

	if _, err := BuildLaunchPlan(domain.Game{ExecutablePath: `D:\game\readme.txt`}, nil); err == nil {
		t.Fatal("expected error for unsupported extension .txt")
	}
}

func TestInspectWorkingDirectoryRecoveryAndPermissions(t *testing.T) {
	fsMock := fakeFS{
		statFn: func(p string) (fs.FileInfo, error) {
			if p == `D:\old` {
				return nil, fs.ErrNotExist
			}
			return fakeFileInfo{isDir: true}, nil
		},
	}
	plan := domain.LaunchPlan{
		ExecutablePath:   `D:\game\play.exe`,
		WorkingDirectory: `D:\old`,
	}
	res, err := InspectWorkingDirectory(plan, "", fsMock)
	if err != nil || res == nil {
		t.Fatalf("expected missing working directory result, got res=%+v err=%v", res, err)
	}
	if res.Reason != domain.LaunchReasonMissingWorkingDirectory || res.SuggestedWorkingDirectory != `D:\game` {
		t.Fatalf("unexpected recovery result: %+v", res)
	}

	permFS := fakeFS{
		statFn: func(p string) (fs.FileInfo, error) {
			return nil, fs.ErrPermission
		},
	}
	if res, err := InspectWorkingDirectory(plan, "", permFS); !errors.Is(err, fs.ErrPermission) || res != nil {
		t.Fatalf("expected ErrPermission without automatic correction, got res=%+v err=%v", res, err)
	}
}

func TestDeriveInstallationStatusAndBatchAsync(t *testing.T) {
	existing := map[string]bool{
		`D:\`:                   true,
		`E:\`:                   true,
		`D:\images\disc.iso`:    true,
		`D:\games\start.lnk`:    true,
		`E:\games\ready.exe`:    true,
	}
	fsMock := fakeFS{
		statFn: func(p string) (fs.FileInfo, error) {
			if existing[p] {
				return fakeFileInfo{isDir: strings.HasSuffix(p, `\`)}, nil
			}
			return nil, fs.ErrNotExist
		},
	}
	deps := StatusDependencies{
		FS: fsMock,
		ReadShortcut: func(p string) (win32.ShortcutInfo, error) {
			return win32.ShortcutInfo{TargetPath: `D:\games\moved-away.exe`}, nil
		},
	}

	if got := DeriveInstallationStatus(domain.Game{ExecutablePath: `D:\games\gone.exe`}, deps); got != "missing-executable" {
		t.Fatalf("expected missing-executable, got %q", got)
	}
	if got := DeriveInstallationStatus(domain.Game{ExecutablePath: `Z:\offline\game.exe`}, deps); got != "location-unavailable" {
		t.Fatalf("expected location-unavailable, got %q", got)
	}
	if got := DeriveInstallationStatus(domain.Game{ISOPath: `D:\images\disc.iso`, ExecutablePath: `Q:\bin\start.exe`}, deps); got != "available" {
		t.Fatalf("expected ISO to check ISOPath and return available, got %q", got)
	}
	if got := DeriveInstallationStatus(domain.Game{ExecutablePath: `D:\games\start.lnk`}, deps); got != "missing-executable" {
		t.Fatalf("expected broken shortcut target to report missing-executable, got %q", got)
	}

	games := []domain.Game{
		{ID: "1", ExecutablePath: `E:\games\ready.exe`},
		{ID: "2", ExecutablePath: `Z:\offline\game.exe`},
		{ID: "3", ExecutablePath: ""},
	}
	batch := InspectBatchAsync(context.Background(), games, 2, deps)
	if len(batch) != 3 || batch[0].Status != "available" || batch[1].Status != "location-unavailable" || batch[2].Status != "" {
		t.Fatalf("unexpected async batch results: %+v", batch)
	}
}

func TestReadLaunchIconMetadataFallbacks(t *testing.T) {
	fsMock := fakeFS{
		statFn: func(p string) (fs.FileInfo, error) {
			return fakeFileInfo{name: filepath.Base(p), size: 512}, nil
		},
	}
	var calls []string
	meta := ReadLaunchIconMetadata(`D:\Games\game.lnk`, fsMock,
		func(p string) (win32.ShortcutInfo, error) {
			return win32.ShortcutInfo{TargetPath: `D:\Games\game.exe`, Arguments: "--fast"}, nil
		},
		func(p string) (string, error) {
			calls = append(calls, p)
			if strings.HasSuffix(p, "game.exe") {
				return "", errors.New("target icon unavailable")
			}
			return "data:image/png;base64,bGluaw==", nil
		},
	)
	if len(calls) != 2 || meta.IconSource != "shortcut-file" || meta.IconFallback {
		t.Fatalf("expected target->shortcut fallback, calls=%v meta=%+v", calls, meta)
	}

	batMeta := ReadLaunchIconMetadata(`D:\Games\start.bat`, fsMock, nil, func(string) (string, error) {
		return "", errors.New("failed")
	})
	if !batMeta.IconFallback || batMeta.IconSource != "fallback" || !strings.HasPrefix(batMeta.IconDataUrl, "data:image/svg+xml,") {
		t.Fatalf("expected SVG fallback for failed bat icon: %+v", batMeta)
	}
}

func TestConfirmLaunchObservationEdgesAndLiveChild(t *testing.T) {
	// 1. Delayed child spawn after wrapper exits, prefers window owner, preserves creation time.
	adapter := &fakeProcessAdapter{
		snapshots: [][]domain.ProcessIdentity{
			{},
			{
				{PID: 20, ParentPID: 10, CreationTime: 200},
				{PID: 21, ParentPID: 20, CreationTime: 250},
			},
		},
		owners: []uint32{21},
	}
	ids, err := ConfirmLaunchObservation(context.Background(), win32.LaunchProcessInfo{ProcessID: 10, Exited: true}, ConfirmOptions{
		NotBeforeTicks: 150,
		Timeout:        time.Second,
		RetryInterval:  time.Millisecond,
		Adapter:        adapter,
		Sleep:          func(context.Context, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatalf("ConfirmLaunchObservation failed: %v", err)
	}
	if len(ids) != 2 || ids[0].PID != 21 || ids[0].CreationTime != 250 || ids[1].PID != 20 {
		t.Fatalf("expected window-owning child PID 21 with CreationTime 250, got %+v", ids)
	}

	// 2. Unreadable process snapshot yields LaunchUnconfirmedError (never silent dead).
	_, err = ConfirmLaunchObservation(context.Background(), win32.LaunchProcessInfo{ProcessID: 10}, ConfirmOptions{
		Timeout:       10 * time.Millisecond,
		RetryInterval: time.Millisecond,
		Adapter:       &fakeProcessAdapter{errs: []error{errors.New("snapshot denied")}},
		Sleep:         func(context.Context, time.Duration) error { return nil },
	})
	if !IsLaunchUnconfirmed(err) {
		t.Fatalf("expected LaunchUnconfirmedError on snapshot failure, got %v", err)
	}

	// 3. Unknown baseline never attributes pre-existing directory process.
	_, err = ConfirmLaunchObservation(context.Background(), win32.LaunchProcessInfo{ProcessID: 10, Exited: true}, ConfirmOptions{
		MonitorRoot: `D:\Games\MyGame`,
		Baseline:    Baseline{State: "unknown"},
		Timeout:     5 * time.Millisecond,
		Adapter: &fakeProcessAdapter{
			snapshots: [][]domain.ProcessIdentity{{{PID: 99, CreationTime: 100, ImagePath: `D:\Games\MyGame\game.exe`}}},
		},
		Sleep: func(context.Context, time.Duration) error { return nil },
	})
	if !IsLaunchUnconfirmed(err) {
		t.Fatalf("expected LaunchUnconfirmedError on unknown baseline, got %v", err)
	}

	// 4. Live smoke test: launch a real short-lived cmd child that sleeps briefly via ping, confirm real PID + CreationTime.
	bat := filepath.Join(t.TempDir(), "child.bat")
	if err := os.WriteFile(bat, []byte("@echo off\r\nping -n 2 127.0.0.1 >nul\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	notBefore := timeToFileTime(time.Now().Add(-2 * time.Second))
	launched, err := win32.LaunchTarget(win32.LaunchSpec{
		FilePath:         bat,
		WorkingDirectory: filepath.Dir(bat),
		HideWindow:       true,
		WaitExitTimeout:  50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("live LaunchTarget failed: %v", err)
	}
	liveIDs, err := ConfirmLaunchObservation(context.Background(), launched, ConfirmOptions{
		MonitorRoot:    filepath.Dir(bat),
		Baseline:       CaptureBaseline(filepath.Dir(bat), Win32ProcessAdapter{}),
		NotBeforeTicks: notBefore,
		Timeout:        3 * time.Second,
		RetryInterval:  100 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("live ConfirmLaunchObservation failed: %v", err)
	}
	if len(liveIDs) == 0 || liveIDs[0].CreationTime <= 0 {
		t.Fatalf("expected real confirmed process identities with CreationTime, got %+v", liveIDs)
	}
	// Cleanly kill/wait for any remaining test child processes so TempDir unlocks immediately.
	t.Cleanup(func() {
		for _, id := range liveIDs {
			if proc, pErr := os.FindProcess(int(id.PID)); pErr == nil {
				_ = proc.Kill()
				_, _ = proc.Wait()
			}
		}
		if launched.ProcessID > 0 {
			if proc, pErr := os.FindProcess(int(launched.ProcessID)); pErr == nil {
				_ = proc.Kill()
				_, _ = proc.Wait()
			}
		}
	})
}

func TestConfirmLaunchObservationOldGameDiagnostics(t *testing.T) {
	// 1. Negative NTSTATUS exit code surfaces both decimal and hex code + compatibility hint.
	ntCode := int32(-1073741515) // 0xC0000135
	_, err := ConfirmLaunchObservation(context.Background(), win32.LaunchProcessInfo{
		ProcessID: 444,
		Exited:    true,
		ExitCode:  &ntCode,
	}, ConfirmOptions{
		Baseline:      Baseline{State: "known"},
		Timeout:       10 * time.Millisecond,
		RetryInterval: time.Millisecond,
		Adapter:       &fakeProcessAdapter{snapshots: [][]domain.ProcessIdentity{{}}},
		Sleep:         func(context.Context, time.Duration) error { return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "0xC0000135") || !strings.Contains(err.Error(), "兼容模式") {
		t.Fatalf("expected hex NTSTATUS and compatibility hint, got %v", err)
	}

	// 2. ShellExecute handoff with ProcessID=0 and !Exited returns LaunchUnconfirmedError (windowless/forwarded).
	_, errUnconf := ConfirmLaunchObservation(context.Background(), win32.LaunchProcessInfo{
		ProcessID: 0,
		Exited:    false,
	}, ConfirmOptions{
		Baseline:      Baseline{State: "known"},
		Timeout:       10 * time.Millisecond,
		RetryInterval: time.Millisecond,
		Adapter:       &fakeProcessAdapter{snapshots: [][]domain.ProcessIdentity{{}}},
		Sleep:         func(context.Context, time.Duration) error { return nil },
	})
	if !IsLaunchUnconfirmed(errUnconf) || !strings.Contains(errUnconf.Error(), "无窗口挂起") {
		t.Fatalf("expected LaunchUnconfirmedError with windowless hint, got %v", errUnconf)
	}
}

func timeToFileTime(t time.Time) int64 {
	const epochDiffTicks = 116444736000000000
	return t.UTC().UnixNano()/100 + epochDiffTicks
}

func writeMinimalGUIPE(t *testing.T, path string, subsystem uint16) {
	t.Helper()
	buf := make([]byte, 256)
	binary.LittleEndian.PutUint16(buf[0:2], 0x5A4D)
	binary.LittleEndian.PutUint32(buf[60:64], 64)
	binary.LittleEndian.PutUint32(buf[64:68], 0x00004550)
	binary.LittleEndian.PutUint16(buf[64+92:64+94], subsystem)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
}
