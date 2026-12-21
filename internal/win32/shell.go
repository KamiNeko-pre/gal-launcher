//go:build windows

package win32

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procShellExecuteExW = modShell32.NewProc("ShellExecuteExW")
	batchEnvMu          sync.Mutex
)

const (
	seeMaskNoCloseProcess uint32 = 0x00000040
	seeMaskFlagNoUI       uint32 = 0x00000400
	swShowNormal          int32  = 1
	swHide                int32  = 0
	errCancelled          uint32 = 1223
)

type shellExecuteInfoW struct {
	CbSize       uint32
	FMask        uint32
	Hwnd         uintptr
	LpVerb       *uint16
	LpFile       *uint16
	LpParameters *uint16
	LpDirectory  *uint16
	NShow        int32
	HInstApp     uintptr
	LpIDList     uintptr
	LpClass      *uint16
	HKeyClass    uintptr
	DwHotKey     uint32
	HIconOrMon   uintptr
	HProcess     windows.Handle
}

// LaunchSpec describes a Windows process or shell execution request.
type LaunchSpec struct {
	FilePath         string
	Arguments        string
	WorkingDirectory string
	RunAsAdmin       bool
	HideWindow       bool
	ExtraEnv         map[string]string
	WaitExitTimeout  time.Duration
}

// LaunchProcessInfo holds the result of launching a process or shell target.
type LaunchProcessInfo struct {
	ProcessID uint32 `json:"processId"`
	Exited    bool   `json:"exited"`
	ExitCode  *int32 `json:"exitCode,omitempty"`
}

// LaunchError represents a Win32 launch failure including ERROR_CANCELLED (1223) on UAC abort.
type LaunchError struct {
	NativeCode uint32
	Message    string
	Cause      error
}

func (e *LaunchError) Error() string {
	return e.Message
}

func (e *LaunchError) Unwrap() error {
	return e.Cause
}

// IsUACCancelled reports whether err indicates the user declined a UAC elevation prompt (ERROR_CANCELLED 1223).
func IsUACCancelled(err error) bool {
	var le *LaunchError
	if errors.As(err, &le) && le.NativeCode == errCancelled {
		return true
	}
	var errno syscall.Errno
	return errors.As(err, &errno) && uint32(errno) == errCancelled
}

// EscapeCmdArguments escapes cmd.exe metacharacters before environment variable expansion
// so user parameters stay literal data (ported from launch-game.ps1).
func EscapeCmdArguments(value string) string {
	escaped := strings.ReplaceAll(value, "^", "^^")
	for _, token := range []string{"%", "&", "|", "<", ">", "(", ")"} {
		escaped = strings.ReplaceAll(escaped, token, "^"+token)
	}
	return escaped
}

// QuoteWindowsArgument quotes an argument according to Windows CommandLineToArgvW rules.
func QuoteWindowsArgument(value string) string {
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if ch == '\\' {
			backslashes++
			continue
		}
		if ch == '"' {
			b.WriteString(strings.Repeat(`\`, backslashes*2+1))
			b.WriteByte('"')
			backslashes = 0
			continue
		}
		if backslashes > 0 {
			b.WriteString(strings.Repeat(`\`, backslashes))
			backslashes = 0
		}
		b.WriteByte(ch)
	}
	if backslashes > 0 {
		b.WriteString(strings.Repeat(`\`, backslashes*2))
	}
	b.WriteByte('"')
	return b.String()
}

// LaunchTarget executes an EXE, BAT, CMD, or LNK target without spawning PowerShell.
// Batch scripts (.bat/.cmd) use cmd.exe /d /s /v:off with environment indirection so paths
// containing &, %, !, spaces, or parentheses are never interpolated into cmd source text.
func LaunchTarget(spec LaunchSpec) (LaunchProcessInfo, error) {
	filePath := strings.TrimSpace(spec.FilePath)
	if filePath == "" {
		return LaunchProcessInfo{}, &LaunchError{Message: "找不到启动文件"}
	}
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".exe", ".bat", ".cmd", ".lnk":
	default:
		return LaunchProcessInfo{}, &LaunchError{Message: "不支持的启动文件类型"}
	}

	waitTimeout := spec.WaitExitTimeout
	if waitTimeout <= 0 {
		waitTimeout = 700 * time.Millisecond
	}

	if ext == ".bat" || ext == ".cmd" {
		return launchBatchTarget(spec, waitTimeout)
	}

	return shellExecuteProcess(LaunchSpec{
		FilePath:         filePath,
		Arguments:        spec.Arguments,
		WorkingDirectory: spec.WorkingDirectory,
		RunAsAdmin:       spec.RunAsAdmin,
		HideWindow:       spec.HideWindow,
		ExtraEnv:         spec.ExtraEnv,
		WaitExitTimeout:  waitTimeout,
	})
}

func launchBatchTarget(spec LaunchSpec, waitTimeout time.Duration) (LaunchProcessInfo, error) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	cmdPath := filepath.Join(sysRoot, "System32", "cmd.exe")
	batchArgs := strings.TrimSpace(spec.Arguments)
	cmdLineArgs := `/d /s /v:off /c ""%GAL_LAUNCH_FILE%""`
	if batchArgs != "" {
		cmdLineArgs = `/d /s /v:off /c ""%GAL_LAUNCH_FILE%" %GAL_LAUNCH_ARGS%"`
	}

	if !spec.RunAsAdmin {
		cmd := exec.Command(cmdPath)
		cmd.Dir = spec.WorkingDirectory
		env := append(os.Environ(), "GAL_LAUNCH_FILE="+spec.FilePath)
		if batchArgs != "" {
			env = append(env, "GAL_LAUNCH_ARGS="+EscapeCmdArguments(batchArgs))
		}
		for k, v := range spec.ExtraEnv {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
		cmd.SysProcAttr = &windows.SysProcAttr{
			CmdLine:    QuoteWindowsArgument(cmdPath) + " " + cmdLineArgs,
			HideWindow: spec.HideWindow,
		}
		if err := cmd.Start(); err != nil {
			return LaunchProcessInfo{}, &LaunchError{Message: fmt.Sprintf("游戏启动失败：%v", err), Cause: err}
		}
		pid := uint32(cmd.Process.Pid)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case waitErr := <-done:
			var code int32
			if waitErr != nil {
				var exitErr *exec.ExitError
				if errors.As(waitErr, &exitErr) {
					code = int32(exitErr.ExitCode())
				} else {
					code = 1
				}
			}
			return LaunchProcessInfo{ProcessID: pid, Exited: true, ExitCode: &code}, nil
		case <-time.After(waitTimeout):
			return LaunchProcessInfo{ProcessID: pid, Exited: false}, nil
		}
	}

	batchEnvMu.Lock()
	defer batchEnvMu.Unlock()
	restoreFile, hadFile := os.LookupEnv("GAL_LAUNCH_FILE")
	restoreArgs, hadArgs := os.LookupEnv("GAL_LAUNCH_ARGS")
	_ = os.Setenv("GAL_LAUNCH_FILE", spec.FilePath)
	if batchArgs != "" {
		_ = os.Setenv("GAL_LAUNCH_ARGS", EscapeCmdArguments(batchArgs))
	} else {
		_ = os.Unsetenv("GAL_LAUNCH_ARGS")
	}
	defer func() {
		if hadFile {
			_ = os.Setenv("GAL_LAUNCH_FILE", restoreFile)
		} else {
			_ = os.Unsetenv("GAL_LAUNCH_FILE")
		}
		if hadArgs {
			_ = os.Setenv("GAL_LAUNCH_ARGS", restoreArgs)
		} else {
			_ = os.Unsetenv("GAL_LAUNCH_ARGS")
		}
	}()

	return shellExecuteProcess(LaunchSpec{
		FilePath:         cmdPath,
		Arguments:        cmdLineArgs,
		WorkingDirectory: spec.WorkingDirectory,
		RunAsAdmin:       true,
		HideWindow:       spec.HideWindow,
		WaitExitTimeout:  waitTimeout,
	})
}

func shellExecuteProcess(spec LaunchSpec) (LaunchProcessInfo, error) {
	if len(spec.ExtraEnv) > 0 && !spec.RunAsAdmin {
		batchEnvMu.Lock()
		defer batchEnvMu.Unlock()
		prev := make(map[string]*string, len(spec.ExtraEnv))
		for k, v := range spec.ExtraEnv {
			if old, ok := os.LookupEnv(k); ok {
				cp := old
				prev[k] = &cp
			} else {
				prev[k] = nil
			}
			_ = os.Setenv(k, v)
		}
		defer func() {
			for k, old := range prev {
				if old == nil {
					_ = os.Unsetenv(k)
				} else {
					_ = os.Setenv(k, *old)
				}
			}
		}()
	}

	filePtr, err := windows.UTF16PtrFromString(spec.FilePath)
	if err != nil {
		return LaunchProcessInfo{}, &LaunchError{Message: fmt.Sprintf("无效启动路径：%v", err), Cause: err}
	}
	var verbPtr *uint16
	if spec.RunAsAdmin {
		verbPtr, err = windows.UTF16PtrFromString("runas")
		if err != nil {
			return LaunchProcessInfo{}, &LaunchError{Message: fmt.Sprintf("无效提权参数：%v", err), Cause: err}
		}
	}
	var argsPtr *uint16
	if strings.TrimSpace(spec.Arguments) != "" {
		argsPtr, err = windows.UTF16PtrFromString(spec.Arguments)
		if err != nil {
			return LaunchProcessInfo{}, &LaunchError{Message: fmt.Sprintf("无效启动参数：%v", err), Cause: err}
		}
	}
	var dirPtr *uint16
	if strings.TrimSpace(spec.WorkingDirectory) != "" {
		dirPtr, err = windows.UTF16PtrFromString(spec.WorkingDirectory)
		if err != nil {
			return LaunchProcessInfo{}, &LaunchError{Message: fmt.Sprintf("无效工作目录：%v", err), Cause: err}
		}
	}

	nShow := swShowNormal
	if spec.HideWindow {
		nShow = swHide
	}
	sei := shellExecuteInfoW{
		CbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		FMask:        seeMaskNoCloseProcess | seeMaskFlagNoUI,
		LpVerb:       verbPtr,
		LpFile:       filePtr,
		LpParameters: argsPtr,
		LpDirectory:  dirPtr,
		NShow:        nShow,
	}

	ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if ok == 0 {
		var errno syscall.Errno
		var code uint32
		if errors.As(callErr, &errno) {
			code = uint32(errno)
		}
		msg := fmt.Sprintf("游戏启动失败：%v", callErr)
		if code == errCancelled {
			msg = "已取消管理员授权，游戏未启动"
		}
		return LaunchProcessInfo{}, &LaunchError{NativeCode: code, Message: msg, Cause: callErr}
	}

	if sei.HProcess == 0 {
		return LaunchProcessInfo{ProcessID: 0, Exited: false}, nil
	}
	defer func() { _ = windows.CloseHandle(sei.HProcess) }()

	pid, err := windows.GetProcessId(sei.HProcess)
	if err != nil {
		return LaunchProcessInfo{}, &LaunchError{Message: fmt.Sprintf("无法获取进程 ID：%v", err), Cause: err}
	}

	waitMs := uint32(spec.WaitExitTimeout.Milliseconds())
	if waitMs == 0 {
		waitMs = 700
	}
	waitRes, _ := windows.WaitForSingleObject(sei.HProcess, waitMs)
	if waitRes == windows.WAIT_OBJECT_0 {
		var rawCode uint32
		var exitCode int32
		if err := windows.GetExitCodeProcess(sei.HProcess, &rawCode); err == nil {
			exitCode = int32(rawCode)
		}
		return LaunchProcessInfo{ProcessID: pid, Exited: true, ExitCode: &exitCode}, nil
	}
	return LaunchProcessInfo{ProcessID: pid, Exited: false}, nil
}

// OpenPath opens a local file, directory, or URL using Windows ShellExecuteExW.
func OpenPath(target string) error {
	cleaned := strings.TrimSpace(target)
	if cleaned == "" {
		return errors.New("path or URL is empty")
	}
	filePtr, err := windows.UTF16PtrFromString(cleaned)
	if err != nil {
		return fmt.Errorf("encode target path: %w", err)
	}
	verbPtr, _ := windows.UTF16PtrFromString("open")
	sei := shellExecuteInfoW{
		CbSize: uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		LpVerb: verbPtr,
		LpFile: filePtr,
		NShow:  swShowNormal,
	}
	ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if ok == 0 {
		return fmt.Errorf("ShellExecuteExW open %q failed: %w", cleaned, callErr)
	}
	return nil
}
