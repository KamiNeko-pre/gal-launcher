//go:build windows

package win32

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modShell32          = windows.NewLazySystemDLL("shell32.dll")
	modGdi32            = windows.NewLazySystemDLL("gdi32.dll")
	procExtractIconExW  = modShell32.NewProc("ExtractIconExW")
	procSHGetFileInfoW  = modShell32.NewProc("SHGetFileInfoW")
	procDestroyIcon     = modUser32.NewProc("DestroyIcon")
	procGetIconInfo     = modUser32.NewProc("GetIconInfo")
	procCreateCompatDC  = modGdi32.NewProc("CreateCompatibleDC")
	procDeleteDC        = modGdi32.NewProc("DeleteDC")
	procDeleteObject    = modGdi32.NewProc("DeleteObject")
	procGetObjectW      = modGdi32.NewProc("GetObjectW")
	procGetDIBits       = modGdi32.NewProc("GetDIBits")
)

const (
	shgfiIcon      uint32 = 0x000000100
	shgfiLargeIcon uint32 = 0x000000000
	dibRGBColors   uint32 = 0
	biRGB          uint32 = 0
)

type shFileInfoW struct {
	HIcon         uintptr
	IIcon         int32
	DwAttributes  uint32
	SzDisplayName [260]uint16
	SzTypeName    [80]uint16
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type bitmapHeader struct {
	BmType       int32
	BmWidth      int32
	BmHeight     int32
	BmWidthBytes int32
	BmPlanes     uint16
	BmBitsPixel  uint16
	BmBits       uintptr
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

// ExtractIconPNG extracts the large icon for filePath using ExtractIconExW / SHGetFileInfoW
// and encodes it as PNG bytes.
func ExtractIconPNG(filePath string) ([]byte, error) {
	cleaned := strings.TrimSpace(filePath)
	if cleaned == "" {
		return nil, errors.New("file path is empty")
	}

	var pngBytes []byte
	err := withCOMApartment(func() error {
		pathPtr, err := windows.UTF16PtrFromString(cleaned)
		if err != nil {
			return fmt.Errorf("encode path: %w", err)
		}

		var hIcon uintptr
		if strings.EqualFold(filepathExt(cleaned), ".exe") {
			var large uintptr
			count, _, _ := procExtractIconExW.Call(
				uintptr(unsafe.Pointer(pathPtr)),
				0,
				uintptr(unsafe.Pointer(&large)),
				0,
				1,
			)
			if count > 0 && large != 0 {
				hIcon = large
			}
		}

		if hIcon == 0 {
			var shfi shFileInfoW
			ok, _, callErr := procSHGetFileInfoW.Call(
				uintptr(unsafe.Pointer(pathPtr)),
				0,
				uintptr(unsafe.Pointer(&shfi)),
				unsafe.Sizeof(shfi),
				uintptr(shgfiIcon|shgfiLargeIcon),
			)
			if ok == 0 || shfi.HIcon == 0 {
				return fmt.Errorf("SHGetFileInfoW failed for %s: %v", cleaned, callErr)
			}
			hIcon = shfi.HIcon
		}
		defer func() { _, _, _ = procDestroyIcon.Call(hIcon) }()

		data, err := hIconToPNG(hIcon)
		if err != nil {
			return err
		}
		pngBytes = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	return pngBytes, nil
}

// ExtractIconDataURL extracts the file icon and formats it as a base64 PNG data URL.
func ExtractIconDataURL(filePath string) (string, error) {
	pngBytes, err := ExtractIconPNG(filePath)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes), nil
}

func filepathExt(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '\\' || p[i] == '/' {
			return ""
		}
		if p[i] == '.' {
			return p[i:]
		}
	}
	return ""
}

func hIconToPNG(hIcon uintptr) ([]byte, error) {
	var ii iconInfo
	ok, _, err := procGetIconInfo.Call(hIcon, uintptr(unsafe.Pointer(&ii)))
	if ok == 0 {
		return nil, fmt.Errorf("GetIconInfo failed: %w", err)
	}
	if ii.HbmColor != 0 {
		defer func() { _, _, _ = procDeleteObject.Call(ii.HbmColor) }()
	}
	if ii.HbmMask != 0 {
		defer func() { _, _, _ = procDeleteObject.Call(ii.HbmMask) }()
	}

	hdc, _, err := procCreateCompatDC.Call(0)
	if hdc == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC failed: %w", err)
	}
	defer func() { _, _, _ = procDeleteDC.Call(hdc) }()

	var width, height int32
	if ii.HbmColor != 0 {
		var bmp bitmapHeader
		res, _, err := procGetObjectW.Call(ii.HbmColor, unsafe.Sizeof(bmp), uintptr(unsafe.Pointer(&bmp)))
		if res == 0 || bmp.BmWidth <= 0 || bmp.BmHeight <= 0 {
			return nil, fmt.Errorf("GetObjectW(color) failed: %v", err)
		}
		width = bmp.BmWidth
		height = bmp.BmHeight
	} else if ii.HbmMask != 0 {
		var bmp bitmapHeader
		res, _, err := procGetObjectW.Call(ii.HbmMask, unsafe.Sizeof(bmp), uintptr(unsafe.Pointer(&bmp)))
		if res == 0 || bmp.BmWidth <= 0 || bmp.BmHeight < 2 {
			return nil, fmt.Errorf("GetObjectW(mask) failed: %v", err)
		}
		width = bmp.BmWidth
		height = bmp.BmHeight / 2
	} else {
		return nil, errors.New("icon has neither color nor mask bitmap")
	}

	pixelCount := int(width) * int(height)
	bgra := make([]byte, pixelCount*4)
	bmi := bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:       width,
		BiHeight:      -height, // top-down
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: biRGB,
	}

	if ii.HbmColor != 0 {
		scanLines, _, err := procGetDIBits.Call(
			hdc,
			ii.HbmColor,
			0,
			uintptr(height),
			uintptr(unsafe.Pointer(&bgra[0])),
			uintptr(unsafe.Pointer(&bmi)),
			uintptr(dibRGBColors),
		)
		if scanLines == 0 {
			return nil, fmt.Errorf("GetDIBits(color) failed: %w", err)
		}
	}

	hasAlpha := false
	for i := 3; i < len(bgra); i += 4 {
		if bgra[i] != 0 {
			hasAlpha = true
			break
		}
	}

	if !hasAlpha && ii.HbmMask != 0 {
		maskHeight := height
		if ii.HbmColor == 0 {
			maskHeight = height * 2
		}
		maskBmi := bitmapInfoHeader{
			BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			BiWidth:       width,
			BiHeight:      -maskHeight,
			BiPlanes:      1,
			BiBitCount:    32,
			BiCompression: biRGB,
		}
		maskBuf := make([]byte, int(width)*int(maskHeight)*4)
		scanLines, _, _ := procGetDIBits.Call(
			hdc,
			ii.HbmMask,
			0,
			uintptr(maskHeight),
			uintptr(unsafe.Pointer(&maskBuf[0])),
			uintptr(unsafe.Pointer(&maskBmi)),
			uintptr(dibRGBColors),
		)
		if scanLines > 0 {
			for i := 0; i < pixelCount; i++ {
				andWhite := maskBuf[i*4] > 0 || maskBuf[i*4+1] > 0 || maskBuf[i*4+2] > 0
				if ii.HbmColor == 0 {
					xorOffset := (pixelCount + i) * 4
					xorLit := maskBuf[xorOffset] > 0
					if andWhite && !xorLit {
						bgra[i*4+3] = 0
					} else {
						bgra[i*4], bgra[i*4+1], bgra[i*4+2], bgra[i*4+3] = maskBuf[xorOffset], maskBuf[xorOffset+1], maskBuf[xorOffset+2], 255
					}
				} else {
					if andWhite {
						bgra[i*4+3] = 0
					} else {
						bgra[i*4+3] = 255
					}
				}
			}
		}
	}

	img := image.NewNRGBA(image.Rect(0, 0, int(width), int(height)))
	for i := 0; i < pixelCount; i++ {
		off := i * 4
		img.Pix[off+0] = bgra[off+2] // R
		img.Pix[off+1] = bgra[off+1] // G
		img.Pix[off+2] = bgra[off+0] // B
		img.Pix[off+3] = bgra[off+3] // A
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("encode icon PNG: %w", err)
	}
	return out.Bytes(), nil
}
