//go:build windows

package win32

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"gal-launcher-v2/internal/domain"
	"golang.org/x/sys/windows"
)

var (
	procFindFirstVolumeW              = modKernel32.NewProc("FindFirstVolumeW")
	procFindNextVolumeW               = modKernel32.NewProc("FindNextVolumeW")
	procFindVolumeClose               = modKernel32.NewProc("FindVolumeClose")
	procGetVolumePathNamesForVolNameW = modKernel32.NewProc("GetVolumePathNamesForVolumeNameW")
	procGetVolumeInformationW         = modKernel32.NewProc("GetVolumeInformationW")
)

const ioctlStorageGetDeviceNumber uint32 = 0x002D1080

type storageDeviceNumber struct {
	DeviceType      uint32
	DeviceNumber    uint32
	PartitionNumber uint32
}

func queryDeviceNumber(devicePath string) (storageDeviceNumber, error) {
	trimmed := strings.TrimRight(devicePath, `\`)
	ptr, err := windows.UTF16PtrFromString(trimmed)
	if err != nil {
		return storageDeviceNumber{}, err
	}
	h, err := windows.CreateFile(
		ptr,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_EXISTING,
		0,
		0,
	)
	if err != nil {
		return storageDeviceNumber{}, err
	}
	defer func() { _ = windows.CloseHandle(h) }()

	var devNum storageDeviceNumber
	var returned uint32
	if err := windows.DeviceIoControl(
		h,
		ioctlStorageGetDeviceNumber,
		nil,
		0,
		(*byte)(unsafe.Pointer(&devNum)),
		uint32(unsafe.Sizeof(devNum)),
		&returned,
		nil,
	); err != nil {
		return storageDeviceNumber{}, err
	}
	return devNum, nil
}

func resolveScopedVirtualDiskVolumes(physicalPath string) ([]domain.ISOVolume, error) {
	targetDev, err := queryDeviceNumber(physicalPath)
	if err != nil {
		return nil, fmt.Errorf("query virtual disk device number (%s): %w", physicalPath, err)
	}

	volBuf := make([]uint16, 512)
	findHandle, _, callErr := procFindFirstVolumeW.Call(uintptr(unsafe.Pointer(&volBuf[0])), uintptr(len(volBuf)))
	if findHandle == uintptr(windows.InvalidHandle) {
		return nil, fmt.Errorf("FindFirstVolumeW failed: %w", callErr)
	}
	defer func() { _, _, _ = procFindVolumeClose.Call(findHandle) }()

	var volumes []domain.ISOVolume
	for {
		volGUID := windows.UTF16ToString(volBuf)
		volPtr, _ := windows.UTF16PtrFromString(volGUID)
		// Skip non-CDROM volumes immediately so unrelated fixed/network volumes are never touched.
		if windows.GetDriveType(volPtr) == windows.DRIVE_CDROM {
			if devNum, devErr := queryDeviceNumber(volGUID); devErr == nil &&
				devNum.DeviceType == targetDev.DeviceType &&
				devNum.DeviceNumber == targetDev.DeviceNumber {
				volumes = append(volumes, inspectMatchedVolume(len(volumes), volGUID))
			}
		}

		nextOK, _, nextErr := procFindNextVolumeW.Call(findHandle, uintptr(unsafe.Pointer(&volBuf[0])), uintptr(len(volBuf)))
		if nextOK == 0 {
			if errors.Is(nextErr, windows.ERROR_NO_MORE_FILES) {
				break
			}
			break
		}
	}
	return volumes, nil
}

func inspectMatchedVolume(index int, volGUID string) domain.ISOVolume {
	volPtr, _ := windows.UTF16PtrFromString(volGUID)
	pathsBuf := make([]uint16, 1024)
	var needed uint32
	ok, _, _ := procGetVolumePathNamesForVolNameW.Call(
		uintptr(unsafe.Pointer(volPtr)),
		uintptr(unsafe.Pointer(&pathsBuf[0])),
		uintptr(len(pathsBuf)),
		uintptr(unsafe.Pointer(&needed)),
	)

	var mountPath string
	var driveLetter *string
	if ok != 0 {
		mountPath = firstMultiSzString(pathsBuf)
		if len(mountPath) >= 2 && mountPath[1] == ':' {
			letter := strings.ToUpper(mountPath[:1])
			driveLetter = &letter
		}
	}
	if mountPath == "" {
		mountPath = volGUID
	}

	var rootPtr *string
	if mountPath != "" {
		cp := mountPath
		rootPtr = &cp
	}

	labelBuf := make([]uint16, 260)
	fsBuf := make([]uint16, 128)
	var serial, maxComp, flags uint32
	infoPtr, _ := windows.UTF16PtrFromString(mountPath)
	_, _, _ = procGetVolumeInformationW.Call(
		uintptr(unsafe.Pointer(infoPtr)),
		uintptr(unsafe.Pointer(&labelBuf[0])),
		uintptr(len(labelBuf)),
		uintptr(unsafe.Pointer(&serial)),
		uintptr(unsafe.Pointer(&maxComp)),
		uintptr(unsafe.Pointer(&flags)),
		uintptr(unsafe.Pointer(&fsBuf[0])),
		uintptr(len(fsBuf)),
	)

	return domain.ISOVolume{
		Index:       index,
		DriveLetter: driveLetter,
		Label:       windows.UTF16ToString(labelBuf),
		FileSystem:  windows.UTF16ToString(fsBuf),
		RootPath:    rootPtr,
	}
}

func firstMultiSzString(buf []uint16) string {
	for i, ch := range buf {
		if ch == 0 {
			return windows.UTF16ToString(buf[:i])
		}
	}
	return windows.UTF16ToString(buf)
}

func listScopedISOEntries(volumes []domain.ISOVolume, maxEntries int) ([]domain.ISOEntry, bool, []string) {
	var entries []domain.ISOEntry
	var warnings []string
	truncated := false

	for _, vol := range volumes {
		if vol.RootPath == nil || *vol.RootPath == "" {
			continue
		}
		if len(entries) >= maxEntries {
			truncated = true
			break
		}
		root := *vol.RootPath
		rootPrefix := strings.TrimRight(root, `\/`) + `\`
		stack := []string{root}

		for len(stack) > 0 && len(entries) < maxEntries {
			dir := stack[len(stack)-1]
			stack = stack[:len(stack)-1]

			dirEntries, err := os.ReadDir(dir)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("Could not list volume %d: %v", vol.Index, err))
				break
			}
			for _, de := range dirEntries {
				if len(entries) >= maxEntries {
					truncated = true
					break
				}
				fullPath := filepath.Join(dir, de.Name())
				rel := fullPath
				if len(fullPath) > len(rootPrefix) && strings.EqualFold(fullPath[:len(rootPrefix)], rootPrefix) {
					rel = fullPath[len(rootPrefix):]
				}
				rel = filepath.ToSlash(rel)
				isDir := de.IsDir()
				ext := ""
				if !isDir {
					ext = filepath.Ext(de.Name())
				}
				entries = append(entries, domain.ISOEntry{
					VolumeIndex:  vol.Index,
					Name:         de.Name(),
					RelativePath: rel,
					IsDirectory:  isDir,
					Extension:    ext,
				})
				if isDir && (de.Type()&fs.ModeSymlink) == 0 {
					stack = append(stack, fullPath)
				}
			}
		}
		if len(stack) > 0 {
			truncated = true
		}
	}
	return entries, truncated, warnings
}
