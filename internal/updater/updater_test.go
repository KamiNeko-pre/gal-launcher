package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func buildFakeZipWithPE(t *testing.T, entryName string, payload []byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(entryName)
	if err != nil {
		t.Fatalf("zip create: %v", err)
	}
	if _, err := w.Write(payload); err != nil {
		t.Fatalf("zip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.0.0", "2.0.1", -1},
		{"v2.0.0", "2.0.0", 0},
		{"v2.10.0", "v2.2.0", 1},
		{"2.0.0-beta.1", "2.0.0", -1},
		{"2.0.0-beta.2", "2.0.0-beta.10", -1},
		{"2.1.0", "2.0.9", 1},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestBuildMirrorCandidatesOrderAndValidation(t *testing.T) {
	raw := "https://github.com/KamiNeko-pre/gal-launcher/releases/download/v2.0.1/Gal-Launcher-2.0.1-win-x64.zip"
	cands := BuildMirrorCandidates(raw, "https://my-mirror.example.com", false)
	if len(cands) != len(DefaultMirrorPrefixes)+2 {
		t.Fatalf("expected %d candidates, got %d", len(DefaultMirrorPrefixes)+2, len(cands))
	}
	if cands[0].URL != "https://my-mirror.example.com/"+raw {
		t.Fatalf("expected custom mirror first, got %q", cands[0].URL)
	}
	if cands[len(cands)-1].URL != raw {
		t.Fatalf("expected official GitHub URL last, got %q", cands[len(cands)-1].URL)
	}
	if NormalizeMirrorPrefix("javascript:alert(1)") != "" {
		t.Fatal("expected non-http mirror prefix rejected")
	}
	if err := ValidateOfficialAssetURL("https://evil.example.com/fake.zip", DefaultRepoOwner, DefaultRepoName); err == nil {
		t.Fatal("expected non-GitHub asset URL rejected")
	}
}

func TestCheckForUpdatesFallsBackFromStaticManifestToGitHubAPI(t *testing.T) {
	var manifestHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest-fail":
			manifestHits.Add(1)
			http.Error(w, "mirror unavailable", http.StatusBadGateway)
		case "/api-latest":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(githubReleasePayload{
				TagName:     "v2.0.1",
				Name:        "v2.0.1 - 优化更新",
				Body:        "修复与优化",
				HTMLURL:     "https://github.com/KamiNeko-pre/gal-launcher/releases/tag/v2.0.1",
				PublishedAt: "2026-12-22T00:00:00Z",
				Assets: []githubReleaseAsset{
					{
						Name:               "Gal-Launcher-2.0.1-win-x64.zip",
						Size:               10240000,
						Digest:             "sha256:abcdef0123456789",
						BrowserDownloadURL: "https://github.com/KamiNeko-pre/gal-launcher/releases/download/v2.0.1/Gal-Launcher-2.0.1-win-x64.zip",
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(Config{
		CurrentVersion:       "2.0.0",
		UpdatesDir:           t.TempDir(),
		HTTPClient:           srv.Client(),
		ManifestURLsOverride: []SourceCandidate{{URL: srv.URL + "/manifest-fail", Label: "镜像1"}},
		APIURLsOverride:      []SourceCandidate{{URL: srv.URL + "/api-latest", Label: "GitHub API"}},
	})

	info, err := mgr.CheckForUpdates(context.Background(), "")
	if err != nil {
		t.Fatalf("CheckForUpdates failed: %v", err)
	}
	if manifestHits.Load() != 1 {
		t.Fatalf("expected manifest fallback attempt, got %d", manifestHits.Load())
	}
	if !info.UpdateAvailable || info.LatestVersion != "2.0.1" || info.SHA256 != "abcdef0123456789" {
		t.Fatalf("unexpected release info: %+v", info)
	}
}

func TestDownloadUpdateRejectsTamperedMirrorAndAppliesWithRollbackSafety(t *testing.T) {
	validExeBytes := append([]byte{'M', 'Z', 0x90, 0x00}, bytes.Repeat([]byte("NEW-V201"), 64)...)
	validZip, validHash := buildFakeZipWithPE(t, "Gal-Launcher.exe", validExeBytes)
	tamperedZip, _ := buildFakeZipWithPE(t, "Gal-Launcher.exe", append([]byte{'M', 'Z'}, bytes.Repeat([]byte("EVIL"), 64)...))

	var badMirrorHits, goodMirrorHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad-mirror":
			badMirrorHits.Add(1)
			_, _ = w.Write(tamperedZip)
		case "/good-mirror":
			goodMirrorHits.Add(1)
			_, _ = w.Write(validZip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	appDir := t.TempDir()
	fakeExePath := filepath.Join(appDir, "Gal-Launcher.exe")
	origExeBytes := append([]byte{'M', 'Z', 0x00, 0x00}, []byte("OLD-V200")...)
	if err := os.WriteFile(fakeExePath, origExeBytes, 0o755); err != nil {
		t.Fatalf("write fake exe: %v", err)
	}

	var launchedExe string
	var launchedArgs []string
	var activeGame atomic.Bool
	activeGame.Store(true)

	mgr := NewManager(Config{
		CurrentVersion:            "2.0.0",
		UpdatesDir:                t.TempDir(),
		HTTPClient:                srv.Client(),
		MinArchiveBytes:           32,
		AllowNonGitHubURLsForTest: true,
		ExecutablePathFn:          func() (string, error) { return fakeExePath, nil },
		HasActiveSessionsFn:       func() bool { return activeGame.Load() },
		LaunchProcessFn: func(exePath string, args []string) error {
			launchedExe = exePath
			launchedArgs = args
			return nil
		},
		DownloadURLsOverride: func(_, _ string) []SourceCandidate {
			return []SourceCandidate{
				{URL: srv.URL + "/bad-mirror", Label: "受损镜像"},
				{URL: srv.URL + "/good-mirror", Label: "正常镜像"},
			}
		},
	})

	dl, err := mgr.DownloadUpdate(context.Background(), ReleaseInfo{
		LatestVersion: "2.0.1",
		TagName:       "v2.0.1",
		AssetName:     "Gal-Launcher-2.0.1-win-x64.zip",
		DownloadURL:   srv.URL + "/good-mirror",
		SHA256:        validHash,
	}, "")
	if err != nil {
		t.Fatalf("DownloadUpdate failed: %v", err)
	}
	if badMirrorHits.Load() != 1 || goodMirrorHits.Load() != 1 {
		t.Fatalf("expected fallback from tampered mirror to good mirror, got bad=%d good=%d", badMirrorHits.Load(), goodMirrorHits.Load())
	}
	if dl.SourceLabel != "正常镜像" || !dl.CanAutoReplace {
		t.Fatalf("unexpected download result: %+v", dl)
	}

	// Active game session must block in-place restart.
	if _, err := mgr.ApplyAndRestart(dl.StagedExePath); err == nil {
		t.Fatal("expected ApplyAndRestart to refuse while game session is active")
	}

	// Simulate launch failure -> must roll back original executable cleanly.
	activeGame.Store(false)
	mgr.cfg.LaunchProcessFn = func(string, []string) error {
		return errors.New("simulated launch failure")
	}
	if _, err := mgr.ApplyAndRestart(dl.StagedExePath); err == nil {
		t.Fatal("expected ApplyAndRestart error on launch failure")
	}
	afterRollback, err := os.ReadFile(fakeExePath)
	if err != nil || !bytes.Equal(afterRollback, origExeBytes) {
		t.Fatalf("expected original exe rolled back after launch failure")
	}

	// Now succeed -> executable swapped to new bytes and relaunched with --wait-pid.
	mgr.cfg.LaunchProcessFn = func(exePath string, args []string) error {
		launchedExe = exePath
		launchedArgs = args
		return nil
	}
	applyRes, err := mgr.ApplyAndRestart(dl.StagedExePath)
	if err != nil {
		t.Fatalf("ApplyAndRestart failed: %v", err)
	}
	if !applyRes.Applied || !applyRes.Restarting {
		t.Fatalf("unexpected ApplyResult: %+v", applyRes)
	}
	afterSwap, err := os.ReadFile(fakeExePath)
	if err != nil || !bytes.Equal(afterSwap, validExeBytes) {
		t.Fatalf("expected swapped exe bytes on disk")
	}
	if launchedExe != fakeExePath || len(launchedArgs) != 1 || !strings.HasPrefix(launchedArgs[0], "--wait-pid=") {
		t.Fatalf("unexpected relaunch args: exe=%q args=%v", launchedExe, launchedArgs)
	}
}

func TestApplyAndRestartRollbackFailureReportsBothErrorsAndOldPath(t *testing.T) {
	tmp := t.TempDir()
	fakeExePath := filepath.Join(tmp, "Gal-Launcher.exe")
	origExeBytes := []byte("MZ-OLD-EXE")
	if err := os.WriteFile(fakeExePath, origExeBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	updatesDir := filepath.Join(tmp, "updates")
	if err := os.MkdirAll(updatesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	newExeBytes := []byte("MZ-NEW-EXE")
	stagedExe := filepath.Join(updatesDir, "staged.exe")
	if err := os.WriteFile(stagedExe, newExeBytes, 0o755); err != nil {
		t.Fatal(err)
	}

	oldPath := fakeExePath + ".old"
	mgr := NewManager(Config{
		CurrentVersion:   "2.0.0",
		UpdatesDir:       updatesDir,
		ExecutablePathFn: func() (string, error) { return fakeExePath, nil },
		LaunchProcessFn: func(string, []string) error {
			// Remove .old backup during relaunch so rollback rename genuinely fails.
			_ = os.Remove(oldPath)
			return errors.New("relaunch boom")
		},
	})

	_, err := mgr.ApplyAndRestart(stagedExe)
	if err == nil {
		t.Fatal("expected error when both launch and rollback fail")
	}
	msg := err.Error()
	if !strings.Contains(msg, "relaunch boom") {
		t.Fatalf("expected original launch error preserved, got: %s", msg)
	}
	if !strings.Contains(msg, "恢复原程序失败") {
		t.Fatalf("expected rollback failure disclosed (never fake '已恢复'), got: %s", msg)
	}
	if !strings.Contains(msg, oldPath) || !strings.Contains(msg, fakeExePath) {
		t.Fatalf("expected recovery path guidance (%s -> %s), got: %s", oldPath, fakeExePath, msg)
	}
}
