//go:build windows

package win32

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestCloseProcessMainWindowsFallsBackToHiddenTopLevelWindow(t *testing.T) {
	if os.Getenv("GAL_TEST_HIDDEN_WINDOW") == "1" {
		runHiddenWindowHelper()
		return
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestCloseProcessMainWindowsFallsBackToHiddenTopLevelWindow$")
	cmd.Env = append(os.Environ(), "GAL_TEST_HIDDEN_WINDOW=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()

	readyCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		if sc.Scan() {
			readyCh <- sc.Text()
		}
	}()

	select {
	case line := <-readyCh:
		if strings.TrimSpace(line) != "READY" {
			t.Fatalf("unexpected helper output: %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for hidden window helper")
	}

	if err := CloseProcessMainWindows(uint32(cmd.Process.Pid), 5*time.Second); err != nil {
		t.Fatalf("CloseProcessMainWindows failed on hidden top-level window: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("expected helper process to exit cleanly after WM_CLOSE, got %v", err)
	}
}

func runHiddenWindowHelper() {
	user32 := windows.NewLazySystemDLL("user32.dll")
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	registerClassExW := user32.NewProc("RegisterClassExW")
	createWindowExW := user32.NewProc("CreateWindowExW")
	defWindowProcW := user32.NewProc("DefWindowProcW")
	destroyWindow := user32.NewProc("DestroyWindow")
	postQuitMessage := user32.NewProc("PostQuitMessage")
	getMessageW := user32.NewProc("GetMessageW")
	translateMessage := user32.NewProc("TranslateMessage")
	dispatchMessageW := user32.NewProc("DispatchMessageW")
	getModuleHandleW := kernel32.NewProc("GetModuleHandleW")

	const wmDestroy = 0x0002
	const wsOverlappedWindow = 0x00CF0000

	wndProc := windows.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
		switch msg {
		case wmClose:
			_, _, _ = destroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			_, _, _ = postQuitMessage.Call(0)
			return 0
		default:
			r, _, _ := defWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
			return r
		}
	})

	hInst, _, _ := getModuleHandleW.Call(0)
	clsName, _ := windows.UTF16PtrFromString("GalHiddenTrayTestWindow")
	type wndClassExW struct {
		cbSize        uint32
		style         uint32
		lpfnWndProc   uintptr
		cbClsExtra    int32
		cbWndExtra    int32
		hInstance     uintptr
		hIcon         uintptr
		hCursor       uintptr
		hbrBackground uintptr
		lpszMenuName  *uint16
		lpszClassName *uint16
		hIconSm       uintptr
	}
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   wndProc,
		hInstance:     hInst,
		lpszClassName: clsName,
	}
	_, _, _ = registerClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := createWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(clsName)),
		wsOverlappedWindow, // intentionally NOT WS_VISIBLE
		0, 0, 100, 100,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		os.Exit(2)
	}
	_, _ = os.Stdout.WriteString("READY\n")

	type point struct{ x, y int32 }
	type msgStruct struct {
		hwnd    uintptr
		message uint32
		wParam  uintptr
		lParam  uintptr
		time    uint32
		pt      point
	}
	var m msgStruct
	for {
		ret, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = dispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	os.Exit(0)
}

func TestTerminateProcessByNameGuarded(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestCloseProcessMainWindowsFallsBackToHiddenTopLevelWindow$")
	cmd.Env = append(os.Environ(), "GAL_TEST_HIDDEN_WINDOW=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()

	readyCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		if sc.Scan() {
			readyCh <- sc.Text()
		}
	}()
	select {
	case <-readyCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for helper readiness")
	}

	pid := uint32(cmd.Process.Pid)
	// Counterexample: mismatched basename MUST refuse to terminate the process.
	if err := TerminateProcessByName(pid, "Magpie.exe", time.Second); err == nil || !strings.Contains(err.Error(), "executable mismatch") {
		t.Fatalf("expected basename mismatch rejection, got %v", err)
	}
	if obs := ReadProcessIdentity(pid, 0); obs.State != ProcessAlive {
		t.Fatalf("process must stay alive on basename mismatch, got %+v", obs)
	}

	// Matching basename cleanly terminates the process and waits for exit.
	if err := TerminateProcessByName(pid, filepath.Base(exe), 2*time.Second); err != nil {
		t.Fatalf("TerminateProcessByName failed with matching basename: %v", err)
	}
	_ = cmd.Wait()
	if err := TerminateProcessByName(pid, filepath.Base(exe), time.Second); err != nil {
		t.Fatalf("expected nil on already-dead PID, got %v", err)
	}
}
