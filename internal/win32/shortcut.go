//go:build windows

package win32

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

var (
	clsidShellLink  = ole.NewGUID("00021401-0000-0000-C000-000000000046")
	iidIShellLinkW  = ole.NewGUID("000214F9-0000-0000-C000-000000000046")
	iidIPersistFile = ole.NewGUID("0000010B-0000-0000-C000-000000000046")
)

const (
	slgpRawPath    uintptr = 0x4
	stgmRead       uintptr = 0x0
	rpcEChangedMode        = 0x80010106
)

// ShortcutInfo describes the extracted fields of a Windows .lnk shortcut.
type ShortcutInfo struct {
	TargetPath       string `json:"targetPath"`
	Arguments        string `json:"arguments"`
	WorkingDirectory string `json:"workingDirectory"`
}

// withCOMApartment executes fn on a dedicated OS thread with STA COM initialized.
func withCOMApartment(fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	initErr := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)
	initializedByUs := false
	if initErr == nil {
		initializedByUs = true
	} else {
		var oleErr *ole.OleError
		if code, ok := extractOleCode(initErr, &oleErr); ok {
			// S_OK (0) and S_FALSE (1) require matching CoUninitialize;
			// RPC_E_CHANGED_MODE means thread already initialized COM as MTA.
			if code == 0 || code == 1 {
				initializedByUs = true
			} else if code != rpcEChangedMode {
				return fmt.Errorf("CoInitializeEx failed: %w", initErr)
			}
		} else {
			return fmt.Errorf("CoInitializeEx failed: %w", initErr)
		}
	}
	if initializedByUs {
		defer ole.CoUninitialize()
	}
	return fn()
}

func extractOleCode(err error, target **ole.OleError) (uintptr, bool) {
	if err == nil {
		return 0, true
	}
	if oe, ok := err.(*ole.OleError); ok {
		*target = oe
		return oe.Code(), true
	}
	return 0, false
}

// ParseShortcut reads TargetPath, Arguments, and WorkingDirectory from a Windows .lnk file
// using COM IShellLinkW + IPersistFile without executing the target.
func ParseShortcut(lnkPath string) (ShortcutInfo, error) {
	cleaned := strings.TrimSpace(lnkPath)
	if cleaned == "" {
		return ShortcutInfo{}, fmt.Errorf("shortcut path is empty")
	}
	absPath, err := filepath.Abs(cleaned)
	if err != nil {
		return ShortcutInfo{}, fmt.Errorf("resolve shortcut path: %w", err)
	}

	var info ShortcutInfo
	err = withCOMApartment(func() error {
		unk, err := ole.CreateInstance(clsidShellLink, iidIShellLinkW)
		if err != nil {
			return fmt.Errorf("create ShellLink COM instance: %w", err)
		}
		defer unk.Release()

		pfUnk, err := unk.QueryInterface(iidIPersistFile)
		if err != nil {
			return fmt.Errorf("query IPersistFile: %w", err)
		}
		defer pfUnk.Release()

		pathPtr, err := windows.UTF16PtrFromString(absPath)
		if err != nil {
			return fmt.Errorf("encode shortcut path: %w", err)
		}

		// IPersistFile::Load is vtable slot 5 (IUnknown 0..2, GetClassID 3, IsDirty 4, Load 5).
		pfTable := (*[16]uintptr)(unsafe.Pointer(pfUnk.RawVTable))
		hr, _, _ := syscall.SyscallN(pfTable[5], uintptr(unsafe.Pointer(pfUnk)), uintptr(unsafe.Pointer(pathPtr)), stgmRead)
		if int32(hr) < 0 {
			return fmt.Errorf("IPersistFile::Load failed (HRESULT 0x%08x)", uint32(hr))
		}

		slTable := (*[24]uintptr)(unsafe.Pointer(unk.RawVTable))

		// IShellLinkW::GetPath is vtable slot 3.
		targetBuf := make([]uint16, 1024)
		var findData windows.Win32finddata
		hr, _, _ = syscall.SyscallN(
			slTable[3],
			uintptr(unsafe.Pointer(unk)),
			uintptr(unsafe.Pointer(&targetBuf[0])),
			uintptr(len(targetBuf)),
			uintptr(unsafe.Pointer(&findData)),
			0,
		)
		if int32(hr) >= 0 {
			info.TargetPath = strings.TrimSpace(windows.UTF16ToString(targetBuf))
		}
		if info.TargetPath == "" {
			hrRaw, _, _ := syscall.SyscallN(
				slTable[3],
				uintptr(unsafe.Pointer(unk)),
				uintptr(unsafe.Pointer(&targetBuf[0])),
				uintptr(len(targetBuf)),
				0,
				slgpRawPath,
			)
			if int32(hrRaw) >= 0 {
				info.TargetPath = strings.TrimSpace(windows.UTF16ToString(targetBuf))
			}
		}

		// IShellLinkW::GetWorkingDirectory is vtable slot 8.
		cwdBuf := make([]uint16, 1024)
		hr, _, _ = syscall.SyscallN(
			slTable[8],
			uintptr(unsafe.Pointer(unk)),
			uintptr(unsafe.Pointer(&cwdBuf[0])),
			uintptr(len(cwdBuf)),
		)
		if int32(hr) >= 0 {
			info.WorkingDirectory = strings.TrimSpace(windows.UTF16ToString(cwdBuf))
		}

		// IShellLinkW::GetArguments is vtable slot 10.
		argsBuf := make([]uint16, 4096)
		hr, _, _ = syscall.SyscallN(
			slTable[10],
			uintptr(unsafe.Pointer(unk)),
			uintptr(unsafe.Pointer(&argsBuf[0])),
			uintptr(len(argsBuf)),
		)
		if int32(hr) >= 0 {
			info.Arguments = strings.TrimSpace(windows.UTF16ToString(argsBuf))
		}

		return nil
	})
	return info, err
}

// CreateShortcut writes a Windows .lnk shortcut using COM IShellLinkW + IPersistFile.
func CreateShortcut(lnkPath string, info ShortcutInfo) error {
	absPath, err := filepath.Abs(lnkPath)
	if err != nil {
		return fmt.Errorf("resolve shortcut path: %w", err)
	}
	return withCOMApartment(func() error {
		unk, err := ole.CreateInstance(clsidShellLink, iidIShellLinkW)
		if err != nil {
			return fmt.Errorf("create ShellLink COM instance: %w", err)
		}
		defer unk.Release()

		slTable := (*[24]uintptr)(unsafe.Pointer(unk.RawVTable))

		if info.TargetPath != "" {
			p, err := windows.UTF16PtrFromString(info.TargetPath)
			if err != nil {
				return err
			}
			// IShellLinkW::SetPath is vtable slot 20.
			hr, _, _ := syscall.SyscallN(slTable[20], uintptr(unsafe.Pointer(unk)), uintptr(unsafe.Pointer(p)))
			if int32(hr) < 0 {
				return fmt.Errorf("IShellLinkW::SetPath failed (0x%08x)", uint32(hr))
			}
		}
		if info.WorkingDirectory != "" {
			p, err := windows.UTF16PtrFromString(info.WorkingDirectory)
			if err != nil {
				return err
			}
			// IShellLinkW::SetWorkingDirectory is vtable slot 9.
			hr, _, _ := syscall.SyscallN(slTable[9], uintptr(unsafe.Pointer(unk)), uintptr(unsafe.Pointer(p)))
			if int32(hr) < 0 {
				return fmt.Errorf("IShellLinkW::SetWorkingDirectory failed (0x%08x)", uint32(hr))
			}
		}
		if info.Arguments != "" {
			p, err := windows.UTF16PtrFromString(info.Arguments)
			if err != nil {
				return err
			}
			// IShellLinkW::SetArguments is vtable slot 11.
			hr, _, _ := syscall.SyscallN(slTable[11], uintptr(unsafe.Pointer(unk)), uintptr(unsafe.Pointer(p)))
			if int32(hr) < 0 {
				return fmt.Errorf("IShellLinkW::SetArguments failed (0x%08x)", uint32(hr))
			}
		}

		pfUnk, err := unk.QueryInterface(iidIPersistFile)
		if err != nil {
			return fmt.Errorf("query IPersistFile: %w", err)
		}
		defer pfUnk.Release()

		outPtr, err := windows.UTF16PtrFromString(absPath)
		if err != nil {
			return err
		}
		// IPersistFile::Save is vtable slot 6.
		pfTable := (*[16]uintptr)(unsafe.Pointer(pfUnk.RawVTable))
		hr, _, _ := syscall.SyscallN(pfTable[6], uintptr(unsafe.Pointer(pfUnk)), uintptr(unsafe.Pointer(outPtr)), 1)
		if int32(hr) < 0 {
			return fmt.Errorf("IPersistFile::Save failed (0x%08x)", uint32(hr))
		}
		return nil
	})
}
