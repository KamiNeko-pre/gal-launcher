package integration

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestToolManagerNestedMagpieConfigAtomicPointerAndUnsafeVersion(t *testing.T) {
	tmp := t.TempDir()
	globalCfg := filepath.Join(tmp, "global-magpie-config.json")
	if err := os.WriteFile(globalCfg, []byte(`{"shortcuts":{"scale":1657}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	nestedZip, nestedHash := buildTestZip(t, map[string]string{
		"Magpie-v0.12.1-x64/Magpie.exe": "nested-magpie-binary",
	})
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write(nestedZip)
	}))
	defer srv.Close()

	toolsRoot := filepath.Join(tmp, "tools")
	mgr := NewToolManager(ToolManagerConfig{
		RootPath:           toolsRoot,
		HTTPClient:         srv.Client(),
		MagpieConfigSource: globalCfg,
		Definitions: map[domain.EnhancementToolID]ToolDefinition{
			domain.ToolMagpie: {
				ID:            domain.ToolMagpie,
				Name:          "Magpie",
				Version:       "0.12.1",
				ArchiveName:   "Magpie-v0.12.1-x64.zip",
				DownloadURL:   srv.URL + "/magpie.zip",
				Executable:    "Magpie.exe",
				RequiredFiles: []string{"Magpie.exe"},
				DirectoryName: "magpie",
				SHA256:        nestedHash,
			},
		},
	})

	st, err := mgr.Install(context.Background(), domain.ToolMagpie, InstallOptions{})
	if err != nil || st.ExecutablePath == nil {
		t.Fatalf("nested Magpie install failed: %+v err=%v", st, err)
	}
	// Config must sit beside the nested Magpie.exe, not at stagingRoot/versionRoot.
	expectedCfg := filepath.Join(filepath.Dir(*st.ExecutablePath), "config", "config.json")
	raw, err := os.ReadFile(expectedCfg)
	if err != nil {
		t.Fatalf("expected portable config beside nested Magpie.exe at %s: %v", expectedCfg, err)
	}
	if !strings.Contains(string(raw), "1657") {
		t.Fatalf("portable config lost user shortcuts: %s", string(raw))
	}
	wrongCfg := filepath.Join(toolsRoot, "magpie", "0.12.1", "config", "config.json")
	if _, statErr := os.Stat(wrongCfg); !os.IsNotExist(statErr) {
		t.Fatalf("portable config must not be written at archive root %s", wrongCfg)
	}

	// Verify current.json exists, is valid JSON, and leaves no stray tmp files.
	entries, err := os.ReadDir(filepath.Join(toolsRoot, "magpie"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("found leftover temporary current.json file %q", e.Name())
		}
	}
	ptrBytes, err := os.ReadFile(filepath.Join(toolsRoot, "magpie", "current.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ptr currentToolPointer
	if err := json.Unmarshal(ptrBytes, &ptr); err != nil || ptr.ExecutablePath != *st.ExecutablePath {
		t.Fatalf("unexpected current.json: %s err=%v", string(ptrBytes), err)
	}

	// Status & second Install must find portable config beside nested exePath and reuse without HTTP.
	stCheck, err := mgr.Status(domain.ToolMagpie)
	if err != nil || stCheck.Status != "available" || !stCheck.Reused {
		t.Fatalf("expected Status to reuse nested Magpie, got %+v err=%v", stCheck, err)
	}
	reused, err := mgr.Install(context.Background(), domain.ToolMagpie, InstallOptions{})
	if err != nil || !reused.Reused || hits != 1 {
		t.Fatalf("expected nested Magpie reuse with hits=1, got reused=%+v hits=%d err=%v", reused, hits, err)
	}

	// Traversal Version / DirectoryName must fail with unsafe-path from ResolveInside.
	for _, badDef := range []ToolDefinition{
		{ID: domain.ToolMagpie, Name: "Magpie", Version: `..\..\escape`, Executable: "Magpie.exe", RequiredFiles: []string{"Magpie.exe"}, DirectoryName: "magpie", SHA256: nestedHash},
		{ID: domain.ToolMagpie, Name: "Magpie", Version: "0.12.1", Executable: "Magpie.exe", RequiredFiles: []string{"Magpie.exe"}, DirectoryName: `..\escape`, SHA256: nestedHash},
		{ID: domain.ToolMagpie, Name: "Magpie", Version: ".", Executable: "Magpie.exe", RequiredFiles: []string{"Magpie.exe"}, DirectoryName: "magpie", SHA256: nestedHash},
	} {
		badMgr := NewToolManager(ToolManagerConfig{
			RootPath:    toolsRoot,
			Definitions: map[domain.EnhancementToolID]ToolDefinition{domain.ToolMagpie: badDef},
		})
		_, err := badMgr.Install(context.Background(), domain.ToolMagpie, InstallOptions{})
		var ie *IntegrationError
		if !errors.As(err, &ie) || ie.Code != "unsafe-path" {
			t.Fatalf("expected unsafe-path for def=%+v, got err=%v", badDef, err)
		}
	}
}

func TestToolManagerMultiMirrorFailoverTimeoutTamperAndAggregateError(t *testing.T) {
	validZip, validHash := buildTestZip(t, map[string]string{
		"Magpie.exe": "good-magpie-binary",
	})
	tamperedZip, _ := buildTestZip(t, map[string]string{
		"Magpie.exe": "tampered-magpie-binary",
	})

	releaseHang := make(chan struct{})
	defer close(releaseHang)

	var hits502, hitsTimeout, hitsTamper, hitsOrigin atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/m1-502":
			hits502.Add(1)
			w.WriteHeader(http.StatusBadGateway)
		case "/m2-hang-header":
			hitsTimeout.Add(1)
			select {
			case <-r.Context().Done():
			case <-releaseHang:
			}
		case "/m3-tampered":
			hitsTamper.Add(1)
			_, _ = w.Write(tamperedZip)
		case "/origin-ok":
			hitsOrigin.Add(1)
			_, _ = w.Write(validZip)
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
			ArchiveName:   "Magpie.zip",
			MirrorURLs:    []string{srv.URL + "/m1-502", srv.URL + "/m2-hang-header", srv.URL + "/m3-tampered"},
			DownloadURL:   srv.URL + "/origin-ok",
			Executable:    "Magpie.exe",
			RequiredFiles: []string{"Magpie.exe"},
			DirectoryName: "magpie",
			SHA256:        validHash,
		},
	}

	mgr := NewToolManager(ToolManagerConfig{
		RootPath:      filepath.Join(t.TempDir(), "tools"),
		HTTPClient:    srv.Client(),
		Definitions:   defs,
		HeaderTimeout: 60 * time.Millisecond,
	})

	var events []domain.EnhancementToolProgress
	st, err := mgr.Install(context.Background(), domain.ToolMagpie, InstallOptions{
		OnProgress: func(p domain.EnhancementToolProgress) { events = append(events, p) },
	})
	if err != nil || st.Status != "available" || st.ExecutablePath == nil {
		t.Fatalf("expected failover install to succeed, got st=%+v err=%v", st, err)
	}
	if hits502.Load() != 1 || hitsTimeout.Load() != 1 || hitsTamper.Load() != 1 || hitsOrigin.Load() != 1 {
		t.Fatalf("expected all 4 mirrors tried in order, hits=(502:%d timeout:%d tamper:%d origin:%d)",
			hits502.Load(), hitsTimeout.Load(), hitsTamper.Load(), hitsOrigin.Load())
	}
	hasSourceLabel := false
	for _, ev := range events {
		if ev.Phase == "downloading" && ev.SourceLabel != "" {
			hasSourceLabel = true
			break
		}
	}
	if !hasSourceLabel {
		t.Fatalf("expected SourceLabel emitted during downloading progress, got %+v", events)
	}

	// All mirrors failing must aggregate every failure reason without swallowing errors.
	failDefs := map[domain.EnhancementToolID]ToolDefinition{
		domain.ToolMagpie: {
			ID:            domain.ToolMagpie,
			Name:          "Magpie",
			Version:       "0.12.1",
			MirrorURLs:    []string{srv.URL + "/m1-502", srv.URL + "/m3-tampered"},
			DownloadURL:   srv.URL + "/m2-hang-header",
			Executable:    "Magpie.exe",
			RequiredFiles: []string{"Magpie.exe"},
			DirectoryName: "magpie",
			SHA256:        validHash,
		},
	}
	failMgr := NewToolManager(ToolManagerConfig{
		RootPath:      filepath.Join(t.TempDir(), "tools-fail"),
		HTTPClient:    srv.Client(),
		Definitions:   failDefs,
		HeaderTimeout: 40 * time.Millisecond,
	})
	_, failErr := failMgr.Install(context.Background(), domain.ToolMagpie, InstallOptions{})
	if failErr == nil || !strings.Contains(failErr.Error(), "HTTP 502") || !strings.Contains(failErr.Error(), "SHA-256") || !strings.Contains(failErr.Error(), "超时") {
		t.Fatalf("expected aggregated source error summary, got %v", failErr)
	}
}

type defenderDroppingFS struct {
	*mapFS
	dropSuffix string
	errno225   bool
}

func (f *defenderDroppingFS) WriteFile(p string, d []byte, mode fs.FileMode) error {
	if f.dropSuffix != "" && strings.HasSuffix(strings.ToLower(filepath.ToSlash(p)), strings.ToLower(f.dropSuffix)) {
		if f.errno225 {
			return syscall.Errno(225)
		}
		// Simulate antivirus deleting/quarantining the file immediately after extraction write.
		return nil
	}
	return f.mapFS.WriteFile(p, d, mode)
}

func TestLunaTranslatorInstallLatestAPIQuarantineAndReuse(t *testing.T) {
	// Verify production ToolDefinitions registers ToolLunaTranslator properly.
	prodDef, ok := ToolDefinitions[domain.ToolLunaTranslator]
	if !ok || prodDef.Executable != "LunaTranslator.exe" || prodDef.ArchiveName != "LunaTranslator_x64.zip" || len(prodDef.MirrorURLs) < 2 {
		t.Fatalf("unexpected ToolDefinitions[ToolLunaTranslator]: %+v (ok=%v)", prodDef, ok)
	}

	lunaZip, lunaHash := buildTestZip(t, map[string]string{
		"LunaTranslator_x64/LunaTranslator.exe":          "MZ-luna",
		"LunaTranslator_x64/LunaTranslator_admin.exe":    "MZ-luna-admin",
		"LunaTranslator_x64/files/LunaSubprocess32.exe":  "MZ-sub32",
		"LunaTranslator_x64/files/LunaSubprocess64.exe":  "MZ-sub64",
	})

	var apiHits, zipHits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/bad":
			apiHits.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/api/luna-version":
			apiHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": "v12.9.0",
				"url":     srv.URL + "/assets/LunaTranslator_x64.zip",
				"sha256":  lunaHash,
			})
		case "/assets/LunaTranslator_x64.zip":
			zipHits.Add(1)
			_, _ = w.Write(lunaZip)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	defs := map[domain.EnhancementToolID]ToolDefinition{
		domain.ToolLunaTranslator: {
			ID:                       domain.ToolLunaTranslator,
			Name:                     "LunaTranslator",
			Version:                  "12.1.4.5",
			ArchiveName:              "LunaTranslator_x64.zip",
			DownloadURL:              srv.URL + "/assets/fallback.zip",
			LatestReleaseAPIURLs:     []string{srv.URL + "/api/bad", srv.URL + "/api/luna-version"},
			SourceURL:                "https://github.com/HIllya51/LunaTranslator",
			License:                  "GPL-3.0",
			Executable:               "LunaTranslator.exe",
			RequiredFiles:            []string{"LunaTranslator.exe", "LunaTranslator_admin.exe", "files/LunaSubprocess32.exe", "files/LunaSubprocess64.exe"},
			DirectoryName:            "luna-translator",
			SHA256:                   strings.Repeat("a", 64),
			AllowAnyInstalledVersion: true,
		},
	}

	root := t.TempDir()
	mgr := NewToolManager(ToolManagerConfig{
		RootPath:    root,
		HTTPClient:  srv.Client(),
		Definitions: defs,
	})
	st, err := mgr.Install(context.Background(), domain.ToolLunaTranslator, InstallOptions{})
	if err != nil || st.Status != "available" || st.Version != "12.9.0" || st.ExecutablePath == nil {
		t.Fatalf("LunaTranslator latest API install failed: st=%+v err=%v", st, err)
	}
	if apiHits.Load() != 2 || zipHits.Load() != 1 {
		t.Fatalf("unexpected hit counts: api=%d zip=%d", apiHits.Load(), zipHits.Load())
	}

	// Status & second Install must reuse v12.9.0 via current.json even though def.Version is 12.1.4.5.
	st2, err := mgr.Status(domain.ToolLunaTranslator)
	if err != nil || st2.Status != "available" || st2.Version != "12.9.0" || !st2.Reused {
		t.Fatalf("expected Status to reuse installed Luna 12.9.0, got %+v err=%v", st2, err)
	}
	reused, err := mgr.Install(context.Background(), domain.ToolLunaTranslator, InstallOptions{})
	if err != nil || !reused.Reused || zipHits.Load() != 1 {
		t.Fatalf("expected second Install to reuse without network, got %+v zipHits=%d err=%v", reused, zipHits.Load(), err)
	}

	// Simulate Windows Defender removing files/LunaSubprocess32.exe during extraction -> clear Chinese guidance.
	quarantineFS := &defenderDroppingFS{mapFS: newMapFS(), dropSuffix: "files/LunaSubprocess32.exe"}
	qMgr := NewToolManager(ToolManagerConfig{
		RootPath:    filepath.Join(root, "quarantine"),
		FS:          quarantineFS,
		HTTPClient:  srv.Client(),
		Definitions: defs,
	})
	_, qErr := qMgr.Install(context.Background(), domain.ToolLunaTranslator, InstallOptions{})
	var ie *IntegrationError
	if !errors.As(qErr, &ie) || ie.Code != "runtime-quarantined-or-missing" || !strings.Contains(ie.Message, "Windows Defender") {
		t.Fatalf("expected runtime-quarantined-or-missing with Defender guidance, got %v", qErr)
	}

	// Simulate syscall errno 225 (ERROR_VIRUS_INFECTED_FILE) during extraction write.
	virusFS := &defenderDroppingFS{mapFS: newMapFS(), dropSuffix: "LunaTranslator.exe", errno225: true}
	vMgr := NewToolManager(ToolManagerConfig{
		RootPath:    filepath.Join(root, "virus225"),
		FS:          virusFS,
		HTTPClient:  srv.Client(),
		Definitions: defs,
	})
	_, vErr := vMgr.Install(context.Background(), domain.ToolLunaTranslator, InstallOptions{})
	if !errors.As(vErr, &ie) || ie.Code != "runtime-quarantined-or-missing" || !strings.Contains(ie.Message, "排除项") {
		t.Fatalf("expected runtime-quarantined-or-missing on errno 225, got %v", vErr)
	}
}
