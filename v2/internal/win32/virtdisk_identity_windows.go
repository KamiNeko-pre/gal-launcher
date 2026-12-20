//go:build windows

package win32

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	cdromSetupClass = windows.GUID{Data1: 0x4d36e965, Data2: 0xe325, Data3: 0x11ce, Data4: [8]byte{0xbf, 0xc1, 0x08, 0x00, 0x2b, 0xe1, 0x03, 0x18}}
	cdromInterface  = windows.GUID{Data1: 0x53f56308, Data2: 0xb6bf, Data3: 0x11d0, Data4: [8]byte{0x94, 0xf2, 0x00, 0xa0, 0xc9, 0x1e, 0xfb, 0x8b}}
	// DEVPKEY_Device_LastArrivalDate, from the Windows SDK devpkey.h.
	lastArrivalKey          = windows.DEVPROPKEY{FmtID: windows.DEVPROPGUID{Data1: 0x83da6326, Data2: 0x97a6, Data3: 0x4088, Data4: [8]byte{0x94, 0x53, 0xa1, 0x92, 0x3f, 0x57, 0x3b, 0x29}}, PID: 102}
	readSetupDeviceProperty = windows.NewLazySystemDLL("setupapi.dll").NewProc("SetupDiGetDevicePropertyW")
)

// namedAttachmentToken binds the path to the live optical device *insertion*. A path, drive
// letter, device number or PnP instance ID alone can be reused when the user remounts an ISO.
func namedAttachmentToken(physical string) (string, error) {
	num, err := queryDeviceNumber(physical)
	if err != nil {
		return "", err
	}
	info, err := windows.SetupDiGetClassDevsEx(&cdromSetupClass, "", 0, windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return "", err
	}
	defer info.Close()
	for i := 0; ; i++ {
		dev, err := info.EnumDeviceInfo(i)
		if err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
				break
			}
			return "", err
		}
		id, err := info.DeviceInstanceID(dev)
		if err != nil {
			continue
		}
		interfaces, err := windows.CM_Get_Device_Interface_List(id, &cdromInterface, 0)
		if err != nil {
			continue
		}
		for _, path := range interfaces {
			n, err := queryDeviceNumber(path)
			if err != nil || n.DeviceType != num.DeviceType || n.DeviceNumber != num.DeviceNumber {
				continue
			}
			var arrival uint64
			var typ, size uint32
			ok, _, callErr := readSetupDeviceProperty.Call(uintptr(info), uintptr(unsafe.Pointer(dev)), uintptr(unsafe.Pointer(&lastArrivalKey)), uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&arrival)), unsafe.Sizeof(arrival), uintptr(unsafe.Pointer(&size)), 0)
			if ok == 0 {
				return "", callErr
			}
			if typ != uint32(windows.DEVPROP_TYPE_FILETIME) || size != 8 || arrival == 0 {
				return "", errors.New("optical device has no insertion identity")
			}
			return fmt.Sprintf("%s/%016x", id, arrival), nil
		}
	}
	return "", errors.New("optical device interface not found")
}

// AttachmentIdentity inspects without ever mounting the image. An unattached image has no token.
func (WindowsVirtDisk) AttachmentIdentity(path string) (string, error) {
	h, err := openISOVirtualDisk(path)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	physical, attached, err := queryVirtualDiskPhysicalPath(h)
	if err != nil || !attached {
		return "", err
	}
	return namedAttachmentToken(physical)
}

// DismountCurrentISO never detaches a new mount of the same image after the user remounts it.
func (WindowsVirtDisk) DismountCurrentISO(path, want string) error {
	if want == "" {
		return nil
	}
	h, err := openISOVirtualDisk(path)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	physical, attached, err := queryVirtualDiskPhysicalPath(h)
	if err != nil || !attached {
		return err
	}
	got, err := namedAttachmentToken(physical)
	if err != nil {
		return err
	}
	if got != want {
		return nil
	}
	return detachISOHandle(h)
}
