//go:build windows

package win32

import (
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"gal-launcher-v2/internal/domain"
	"golang.org/x/sys/windows"
)

var (
	modVirtDisk                    = windows.NewLazySystemDLL("virtdisk.dll")
	procOpenVirtualDisk            = modVirtDisk.NewProc("OpenVirtualDisk")
	procAttachVirtualDisk          = modVirtDisk.NewProc("AttachVirtualDisk")
	procDetachVirtualDisk          = modVirtDisk.NewProc("DetachVirtualDisk")
	procGetVirtualDiskPhysicalPath = modVirtDisk.NewProc("GetVirtualDiskPhysicalPath")
)

const (
	virtualStorageTypeDeviceISO uint32 = 1

	virtualDiskAccessAttachRO uint32 = 0x00010000
	virtualDiskAccessDetach   uint32 = 0x00040000
	virtualDiskAccessGetInfo  uint32 = 0x00080000
	virtualDiskAccessRead     uint32 = virtualDiskAccessAttachRO | virtualDiskAccessDetach | virtualDiskAccessGetInfo

	openVirtualDiskVersion1        uint32 = 1
	openVirtualDiskFlagNone        uint32 = 0
	attachVirtualDiskFlagRO        uint32 = 0x00000001
	attachVirtualDiskFlagPermanent uint32 = 0x00000004
	detachVirtualDiskFlagNone      uint32 = 0

	// DefaultMaxISOEntries preserves legacy iso-mount.ps1 listing cap (500 entries)
	// before setting ListingTruncated = true.
	DefaultMaxISOEntries = 500
)

var vendorMicrosoftGUID = windows.GUID{
	Data1: 0xec984aec,
	Data2: 0xa0f9,
	Data3: 0x47e9,
	Data4: [8]byte{0x90, 0x1f, 0x71, 0x41, 0x5a, 0x66, 0x34, 0x5b},
}

type virtualStorageType struct {
	DeviceID uint32
	VendorID windows.GUID
}

type openVirtualDiskParametersV1 struct {
	Version uint32
	RWDepth uint32
}

// VirtualDiskAttachment captures the result of attaching an ISO via Windows VirtDisk APIs.
type VirtualDiskAttachment struct {
	ImagePath        string
	PhysicalPath     string
	AttachedBefore   bool
	MountedByUs      bool
	Volumes          []domain.ISOVolume
	Entries          []domain.ISOEntry
	ListingTruncated bool
	Warnings         []string
}

// VirtDiskBackend abstracts ISO attach/detach operations for deterministic testing.
type VirtDiskBackend interface {
	MountISO(imagePath string) (VirtualDiskAttachment, error)
	DismountISO(imagePath string) error
}

// WindowsVirtDisk implements VirtDiskBackend using native virtdisk.dll and scoped volume matching.
type WindowsVirtDisk struct {
	// MaxEntries bounds ISO directory listing size; 0 uses DefaultMaxISOEntries (500).
	MaxEntries int
}

// MountISO attaches an ISO read-only via Windows VirtDisk and enumerates only volumes
// backed by that virtual disk's exact device number (never unrelated system volumes).
func (w WindowsVirtDisk) MountISO(imagePath string) (VirtualDiskAttachment, error) {
	handle, err := openISOVirtualDisk(imagePath)
	if err != nil {
		return VirtualDiskAttachment{}, err
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	physPath, attachedBefore, err := queryVirtualDiskPhysicalPath(handle)
	if err != nil {
		return VirtualDiskAttachment{}, err
	}

	mountedByUs := false
	if !attachedBefore {
		ret, _, _ := procAttachVirtualDisk.Call(
			uintptr(handle),
			0,
			uintptr(attachVirtualDiskFlagRO|attachVirtualDiskFlagPermanent),
			0,
			0,
			0,
		)
		if ret != 0 {
			return VirtualDiskAttachment{}, fmt.Errorf("AttachVirtualDisk failed: %w", syscall.Errno(ret))
		}
		mountedByUs = true
	}

	if physPath == "" {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			p, ok, qErr := queryVirtualDiskPhysicalPath(handle)
			if qErr == nil && ok && p != "" {
				physPath = p
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if physPath == "" {
		return VirtualDiskAttachment{}, errors.New("Windows attached virtual disk but did not expose a physical device path")
	}

	var volumes []domain.ISOVolume
	var warnings []string
	volDeadline := time.Now().Add(4 * time.Second)
	for {
		vols, vErr := resolveScopedVirtualDiskVolumes(physPath)
		if vErr != nil {
			warnings = append(warnings, fmt.Sprintf("Could not inspect image volumes: %v", vErr))
			break
		}
		if len(vols) > 0 || !mountedByUs || time.Now().After(volDeadline) {
			volumes = vols
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	limit := w.MaxEntries
	if limit <= 0 {
		limit = DefaultMaxISOEntries
	}
	entries, truncated, listWarnings := listScopedISOEntries(volumes, limit)
	warnings = append(warnings, listWarnings...)
	if truncated {
		warnings = append(warnings, fmt.Sprintf("The ISO listing was limited to the first %d entries.", limit))
	}

	return VirtualDiskAttachment{
		ImagePath:        imagePath,
		PhysicalPath:     physPath,
		AttachedBefore:   attachedBefore,
		MountedByUs:      mountedByUs,
		Volumes:          volumes,
		Entries:          entries,
		ListingTruncated: truncated,
		Warnings:         warnings,
	}, nil
}

// DismountISO detaches a mounted ISO via DetachVirtualDisk.
func (WindowsVirtDisk) DismountISO(imagePath string) error {
	handle, err := openISOVirtualDisk(imagePath)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	_, attached, err := queryVirtualDiskPhysicalPath(handle)
	if err != nil {
		return err
	}
	if !attached {
		return nil
	}

	return detachISOHandle(handle)
}

func detachISOHandle(handle windows.Handle) error {
	ret, _, _ := procDetachVirtualDisk.Call(
		uintptr(handle),
		uintptr(detachVirtualDiskFlagNone),
		0,
	)
	if ret != 0 {
		return fmt.Errorf("DetachVirtualDisk failed: %w", syscall.Errno(ret))
	}
	return nil
}

func openISOVirtualDisk(imagePath string) (windows.Handle, error) {
	pathPtr, err := windows.UTF16PtrFromString(imagePath)
	if err != nil {
		return 0, fmt.Errorf("encode ISO path: %w", err)
	}
	storageType := virtualStorageType{
		DeviceID: virtualStorageTypeDeviceISO,
		VendorID: vendorMicrosoftGUID,
	}
	params := openVirtualDiskParametersV1{
		Version: openVirtualDiskVersion1,
	}
	var handle windows.Handle
	ret, _, _ := procOpenVirtualDisk.Call(
		uintptr(unsafe.Pointer(&storageType)),
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(virtualDiskAccessRead),
		uintptr(openVirtualDiskFlagNone),
		uintptr(unsafe.Pointer(&params)),
		uintptr(unsafe.Pointer(&handle)),
	)
	if ret != 0 {
		return 0, fmt.Errorf("OpenVirtualDisk failed: %w", syscall.Errno(ret))
	}
	return handle, nil
}

func queryVirtualDiskPhysicalPath(handle windows.Handle) (string, bool, error) {
	buf := make([]uint16, 512)
	sizeBytes := uint32(len(buf) * 2)
	ret, _, _ := procGetVirtualDiskPhysicalPath.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(&sizeBytes)),
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if ret == 0 {
		return windows.UTF16ToString(buf), true, nil
	}
	errno := syscall.Errno(ret)
	if errno == windows.ERROR_DEV_NOT_EXIST || errno == windows.ERROR_FILE_NOT_FOUND || errno == windows.ERROR_NOT_READY {
		return "", false, nil
	}
	return "", false, fmt.Errorf("GetVirtualDiskPhysicalPath failed: %w", errno)
}
