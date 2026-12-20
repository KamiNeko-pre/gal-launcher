//go:build windows

package win32

import (
	"bytes"
	"testing"
)

func TestDPAPIBytesRoundTripAndEmpty(t *testing.T) {
	encEmpty, err := ProtectBytes(nil)
	if err != nil {
		t.Fatalf("ProtectBytes(nil) failed: %v", err)
	}
	if len(encEmpty) != 0 {
		t.Fatalf("expected empty output for nil input, got %d bytes", len(encEmpty))
	}

	encSlice, err := ProtectBytes([]byte{})
	if err != nil {
		t.Fatalf("ProtectBytes([]) failed: %v", err)
	}
	if len(encSlice) != 0 {
		t.Fatalf("expected empty output for []byte{} input, got %d bytes", len(encSlice))
	}

	decEmpty, err := UnprotectBytes(nil)
	if err != nil {
		t.Fatalf("UnprotectBytes(nil) failed: %v", err)
	}
	if len(decEmpty) != 0 {
		t.Fatalf("expected empty output for nil cipher, got %d bytes", len(decEmpty))
	}

	plain := []byte("secret-api-key-\x00-utf8-密钥")
	cipher, err := ProtectBytes(plain)
	if err != nil {
		t.Fatalf("ProtectBytes failed: %v", err)
	}
	if bytes.Equal(cipher, plain) {
		t.Fatalf("expected cipher to differ from plaintext")
	}

	got, err := UnprotectBytes(cipher)
	if err != nil {
		t.Fatalf("UnprotectBytes failed: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round-trip mismatch: got %q, want %q", got, plain)
	}
}

func TestDPAPIBase64RoundTripAndErrors(t *testing.T) {
	enc, err := ProtectBase64("")
	if err != nil {
		t.Fatalf("ProtectBase64(\"\") failed: %v", err)
	}
	if enc != "" {
		t.Fatalf("expected empty string, got %q", enc)
	}

	dec, err := UnprotectBase64("")
	if err != nil {
		t.Fatalf("UnprotectBase64(\"\") failed: %v", err)
	}
	if dec != "" {
		t.Fatalf("expected empty string, got %q", dec)
	}

	secret := "app-password-!@#$%^&*()-中文"
	b64, err := ProtectBase64(secret)
	if err != nil {
		t.Fatalf("ProtectBase64 failed: %v", err)
	}
	if b64 == "" || b64 == secret {
		t.Fatalf("unexpected encoded value: %q", b64)
	}

	got, err := UnprotectBase64(b64)
	if err != nil {
		t.Fatalf("UnprotectBase64 failed: %v", err)
	}
	if got != secret {
		t.Fatalf("got %q, want %q", got, secret)
	}

	if _, err := UnprotectBase64("not-valid-base64!!!"); err == nil {
		t.Fatalf("expected error for invalid base64")
	}
	if _, err := UnprotectBase64("AAAA"); err == nil {
		t.Fatalf("expected error for invalid dpapi payload")
	}
}
