//go:build windows && amd64

package win32

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procSHFileOperationW = modShell32.NewProc("SHFileOperationW")

const (
	foDelete          uint32 = 0x0003
	fofSilent         uint16 = 0x0004
	fofNoConfirmation uint16 = 0x0010
	fofAllowUndo      uint16 = 0x0040
	fofNoErrorUI      uint16 = 0x0400
)

// SHFILEOPSTRUCTW matches the 56-byte Windows amd64 SHFILEOPSTRUCTW ABI layout.
type SHFILEOPSTRUCTW struct {
	Hwnd                  uintptr // offset 0 (8)
	WFunc                 uint32  // offset 8 (4) — 4B natural alignment padding follows
	PFrom                 *uint16 // offset 16 (8)
	PTo                   *uint16 // offset 24 (8)
	FFlags                uint16  // offset 32 (2) — 2B natural alignment padding follows
	FAnyOperationsAborted int32   // offset 36 (4)
	HNameMappings         uintptr // offset 40 (8)
	LpszProgressTitle     *uint16 // offset 48 (8)
}

var _ [56]byte = [unsafe.Sizeof(SHFILEOPSTRUCTW{})]byte{}

// MoveToRecycleBin sends a file or directory to the Windows Recycle Bin without showing UI prompts.
func MoveToRecycleBin(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return errors.New("recycle path cannot be empty")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return fmt.Errorf("resolve recycle path: %w", err)
	}
	clean := filepath.Clean(abs)
	if filepath.Dir(clean) == clean {
		return fmt.Errorf("refusing to recycle volume root: %s", clean)
	}
	if _, err := os.Lstat(clean); err != nil {
		return fmt.Errorf("stat recycle target %s: %w", clean, err)
	}

	u16, err := windows.UTF16FromString(clean)
	if err != nil {
		return fmt.Errorf("encode recycle path: %w", err)
	}
	// SHFileOperationW requires a double-NUL-terminated string list.
	u16 = append(u16, 0)

	op := SHFILEOPSTRUCTW{
		WFunc:  foDelete,
		PFrom:  &u16[0],
		FFlags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI,
	}
	ret, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
	runtime.KeepAlive(u16)
	runtime.KeepAlive(&op)

	if ret != 0 || op.FAnyOperationsAborted != 0 {
		return fmt.Errorf("SHFileOperationW failed: code=%#x aborted=%d", ret, op.FAnyOperationsAborted)
	}
	return nil
}
