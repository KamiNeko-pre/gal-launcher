//go:build windows

package win32

import (
	"encoding/base64"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProtectBytes encrypts plaintext bytes with Windows DPAPI for the current user.
// Empty input returns nil without error and never indexes an empty slice.
func ProtectBytes(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, nil
	}
	in := windows.DataBlob{
		Size: uint32(len(plain)),
		Data: &plain[0],
	}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, fmt.Errorf("CryptProtectData: %w", err)
	}
	defer func() {
		if out.Data != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
		}
	}()
	if out.Size == 0 || out.Data == nil {
		return []byte{}, nil
	}
	copied := make([]byte, out.Size)
	copy(copied, unsafe.Slice(out.Data, out.Size))
	return copied, nil
}

// UnprotectBytes decrypts Windows DPAPI-protected bytes for the current user.
// Empty input returns nil without error and never indexes an empty slice.
func UnprotectBytes(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, nil
	}
	in := windows.DataBlob{
		Size: uint32(len(cipher)),
		Data: &cipher[0],
	}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, fmt.Errorf("CryptUnprotectData: %w", err)
	}
	defer func() {
		if out.Data != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
		}
	}()
	if out.Size == 0 || out.Data == nil {
		return []byte{}, nil
	}
	copied := make([]byte, out.Size)
	copy(copied, unsafe.Slice(out.Data, out.Size))
	return copied, nil
}

// ProtectBase64 encrypts a plaintext string with Windows DPAPI and encodes it as standard Base64.
// An empty string returns an empty string without error.
func ProtectBase64(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	protected, err := ProtectBytes([]byte(plain))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(protected), nil
}

// UnprotectBase64 decodes a Base64 string and decrypts it with Windows DPAPI.
// An empty string returns an empty string without error.
func UnprotectBase64(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("decode dpapi base64: %w", err)
	}
	if len(raw) == 0 {
		return "", nil
	}
	plain, err := UnprotectBytes(raw)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
