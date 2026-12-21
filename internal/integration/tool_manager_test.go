package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gal-launcher-v2/internal/domain"
)

func buildTestZip(t *testing.T, files map[string]string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestToolManagerZipSlipAndChecksumGuards(t *testing.T) {
	if _, err := NormalizeArchiveEntries([]string{"../outside.exe", "Magpie.exe"}); err == nil || err.(*IntegrationError).Code != "archive-path-traversal" {
		t.Fatalf("expected archive-path-traversal for ../outside.exe, got %v", err)
	}
	if _, err := NormalizeArchiveEntries([]string{"../outside/", "Magpie.exe"}); err == nil || err.(*IntegrationError).Code != "archive-path-traversal" {
		t.Fatalf("expected archive-path-traversal for dir traversal, got %v", err)
	}
	if IsSafeArchiveEntry(`C:\Windows\System32\evil.exe`) || IsSafeArchiveEntry("/etc/passwd") {
		t.Fatal("absolute or drive-prefixed entries must be rejected")
	}

	// Bad checksum must fail without writing version directory.
	badZip, _ := buildTestZip(t, map[string]string{"Magpie.exe": "tampered"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(badZip)
	}))
	defer srv.Close()

	defs := map[domain.EnhancementToolID]ToolDefinition{
		domain.ToolMagpie: {
			ID:            domain.ToolMagpie,
			Name:          "Magpie",
			Version:       "0.12.1",
			ArchiveName:   "Magpie.zip",
			DownloadURL:   srv.URL + "/Magpie.zip",
			Executable:    "Magpie.exe",
			RequiredFiles: []string{"Magpie.exe"},
			DirectoryName: "magpie",
			SHA256:        strings.Repeat("0", 64),
		},
	}
	root := t.TempDir()
	mgr := NewToolManager(ToolManagerConfig{RootPath: root, HTTPClient: srv.Client(), Definitions: defs})
	if _, err := mgr.Install(context.Background(), domain.ToolMagpie, InstallOptions{}); err == nil || err.(*IntegrationError).Code != "checksum-mismatch" {
		t.Fatalf("expected checksum-mismatch, got %v", err)
	}
	if st, err := mgr.Status(domain.ToolMagpie); err != nil || st.Status != "not-installed" {
		t.Fatalf("expected not-installed after checksum failure, got %+v err=%v", st, err)
	}
}

func TestToolManagerOfflineInstallReuseAndLocalePrep(t *testing.T) {
	tmp := t.TempDir()
	globalMagpieCfg := filepath.Join(tmp, "global-magpie.json")
	_ = os.WriteFile(globalMagpieCfg, []byte(`{"shortcuts":{"scale":1657},"scalingModes":[{"name":"A4K"}]}`), 0o644)

	magpieZip, magpieHash := buildTestZip(t, map[string]string{
		"Magpie.exe": "magpie-binary",
	})
	leZip, leHash := buildTestZip(t, map[string]string{
		"LEProc.exe":         "leproc",
		"LEInstaller.exe":    "leinstaller",
		"LoaderDll.dll":      "loader",
		"LocaleEmulator.dll": "le",
	})

	httpHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpHits++
		switch r.URL.Path {
		case "/magpie.zip":
			_, _ = w.Write(magpieZip)
		case "/le.zip":
			_, _ = w.Write(leZip)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	defs := map[domain.EnhancementToolID]ToolDefinition{
		domain.ToolMagpie: {
			ID:            domain.ToolMagpie,
			Name:          "Magpie",
			Version:       "0.12.1",
			ArchiveName:   "magpie.zip",
			DownloadURL:   srv.URL + "/magpie.zip",
			Executable:    "Magpie.exe",
			RequiredFiles: []string{"Magpie.exe"},
			DirectoryName: "magpie",
			SHA256:        magpieHash,
		},
		domain.ToolLocaleEmulator: {
			ID:            domain.ToolLocaleEmulator,
			Name:          "Locale Emulator",
			Version:       "2.5.0.1",
			ArchiveName:   "le.zip",
			DownloadURL:   srv.URL + "/le.zip",
			Executable:    "LEProc.exe",
			RequiredFiles: []string{"LEProc.exe", "LEInstaller.exe", "LoaderDll.dll", "LocaleEmulator.dll"},
			DirectoryName: "locale-emulator",
			SHA256:        leHash,
		},
	}

	toolsRoot := filepath.Join(tmp, "tools")
	mgr := NewToolManager(ToolManagerConfig{
		RootPath:           toolsRoot,
		HTTPClient:         srv.Client(),
		MagpieConfigSource: globalMagpieCfg,
		Definitions:        defs,
		PrepareLocaleRuntime: func(_ context.Context, toolDir string) error {
			return os.WriteFile(filepath.Join(toolDir, "LECommonLibrary.dll"), []byte("extracted-runtime"), 0o644)
		},
	})

	// 1. Install Magpie from offline httptest server and verify portable config preservation.
	var phases []string
	mStatus, err := mgr.Install(context.Background(), domain.ToolMagpie, InstallOptions{
		OnProgress: func(p domain.EnhancementToolProgress) { phases = append(phases, p.Phase) },
	})
	if err != nil || mStatus.Status != "available" || mStatus.Reused || mStatus.ExecutablePath == nil {
		t.Fatalf("Magpie install failed: %+v err=%v", mStatus, err)
	}
	portableCfgRaw, err := os.ReadFile(filepath.Join(filepath.Dir(*mStatus.ExecutablePath), "config", "config.json"))
	if err != nil {
		t.Fatalf("portable Magpie config missing: %v", err)
	}
	var cfgMap map[string]any
	_ = json.Unmarshal(portableCfgRaw, &cfgMap)
	if cfgMap["shortcuts"] == nil {
		t.Fatalf("expected user shortcuts copied into portable Magpie config: %s", string(portableCfgRaw))
	}

	// 2. Second install reuses existing installation with zero HTTP hits.
	hitsBefore := httpHits
	reused, err := mgr.Install(context.Background(), domain.ToolMagpie, InstallOptions{})
	if err != nil || !reused.Reused || httpHits != hitsBefore {
		t.Fatalf("expected Magpie reuse without HTTP request: reused=%+v hitsBefore=%d hitsNow=%d err=%v", reused, hitsBefore, httpHits, err)
	}

	// 3. Install Locale Emulator + runtime preparation + SelectExisting.
	leStatus, err := mgr.Install(context.Background(), domain.ToolLocaleEmulator, InstallOptions{})
	if err != nil || leStatus.Status != "available" || leStatus.ExecutablePath == nil {
		t.Fatalf("LE install failed: %+v err=%v", leStatus, err)
	}
	sel, err := mgr.SelectExisting(domain.ToolLocaleEmulator, *leStatus.ExecutablePath)
	if err != nil || sel.Status != "available" {
		t.Fatalf("SelectExisting LE failed: %+v err=%v", sel, err)
	}
	if len(phases) == 0 || phases[len(phases)-1] != "available" {
		t.Fatalf("expected available terminal progress phase, got %v", phases)
	}
}
