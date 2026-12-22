package app_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/discover"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

func testPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 80, G: 140, B: 210, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func newCoverMediaTestContainer(t *testing.T) (*app.Container, string) {
	t.Helper()
	base := t.TempDir()
	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(base, "ud"),
		NetClient:        netclient.NewClient(netclient.Config{Version: "test", MaxRetries: 0}),
		SkipStartupAsync: true,
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	t.Cleanup(func() {
		c.Shutdown(context.Background())
	})
	return c, base
}

func TestPatchGameAndApplyCoverRejectBadLocalAndRemoteImages(t *testing.T) {
	validPNG := testPNGBytes(t, 640, 360)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(validPNG)
		case "/html.jpg":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>error</html>"))
		case "/empty.png":
			w.WriteHeader(http.StatusOK)
		case "/missing.png":
			http.NotFound(w, r)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c, base := newCoverMediaTestContainer(t)
	exe := filepath.Join(base, "game.exe")
	_ = os.WriteFile(exe, []byte("MZ"), 0o644)
	imported, err := c.Import.ImportGames([]app.PickedLaunchFile{
		{Title: "TestGame", ExecutablePath: exe, InstallPath: base, WorkingDirectory: base},
	})
	if err != nil || len(imported) != 1 {
		t.Fatalf("ImportGames: %v", err)
	}
	gid := imported[0].ID

	missingPath := filepath.Join(base, "nope.png")
	emptyPath := filepath.Join(base, "empty.png")
	fakePath := filepath.Join(base, "fake.jpg")
	dirPath := filepath.Join(base, "imgdir")
	validPath := filepath.Join(base, "valid.png")
	_ = os.WriteFile(emptyPath, nil, 0o644)
	_ = os.WriteFile(fakePath, []byte("not an image"), 0o644)
	_ = os.MkdirAll(dirPath, 0o755)
	_ = os.WriteFile(validPath, validPNG, 0o644)

	// PatchGame must strictly reject nonexistent, directory, 0-byte, and non-image local paths.
	for _, tc := range []struct {
		name string
		path string
		code domain.ErrorCode
	}{
		{"missing", missingPath, domain.ErrNotFound},
		{"dir", dirPath, domain.ErrPathInvalid},
		{"empty", emptyPath, domain.ErrValidation},
		{"fake", fakePath, domain.ErrValidation},
	} {
		p := tc.path
		if _, err := c.Library.PatchGame(gid, domain.GamePatch{Mode: domain.PatchModeManual, CoverPath: &p}); err == nil {
			t.Fatalf("PatchGame expected error for %s local file", tc.name)
		} else if code, ok := domain.ErrorCodeOf(err); !ok || code != tc.code {
			t.Fatalf("PatchGame %s expected code %s, got %v", tc.name, tc.code, err)
		}
	}

	// PatchGame accepts valid local image and preserves Option A remote URL offline fallback.
	if patched, err := c.Library.PatchGame(gid, domain.GamePatch{Mode: domain.PatchModeManual, CoverPath: &validPath}); err != nil || !c.Archiver.IsManagedPath(patched.CoverPath) {
		t.Fatalf("PatchGame valid local image failed: %+v err=%v", patched, err)
	}
	badRemote := srv.URL + "/missing.png"
	if patched, err := c.Library.PatchGame(gid, domain.GamePatch{Mode: domain.PatchModeManual, BackgroundPath: &badRemote}); err != nil || patched.BackgroundPath != badRemote {
		t.Fatalf("PatchGame Option A remote fallback broken: %+v err=%v", patched, err)
	}

	// ApplyCover strictly rejects bad local AND bad remote URLs.
	for _, tc := range []struct {
		name string
		path string
		code domain.ErrorCode
	}{
		{"missing-local", missingPath, domain.ErrNotFound},
		{"empty-local", emptyPath, domain.ErrValidation},
		{"fake-local", fakePath, domain.ErrValidation},
		{"remote-404", srv.URL + "/missing.png", domain.ErrNotFound},
		{"remote-500", srv.URL + "/boom.png", domain.ErrNetwork},
		{"remote-html", srv.URL + "/html.jpg", domain.ErrValidation},
		{"remote-empty", srv.URL + "/empty.png", domain.ErrValidation},
	} {
		if _, err := c.CoverSvc.ApplyCover(gid, tc.path); err == nil {
			t.Fatalf("ApplyCover expected error for %s", tc.name)
		} else if code, ok := domain.ErrorCodeOf(err); !ok || code != tc.code {
			t.Fatalf("ApplyCover %s expected %s, got %v", tc.name, tc.code, err)
		}
	}

	// Discover wishlist add still succeeds offline when cover fetch fails.
	wish, err := c.MetadataSvc.AddDiscoverItemToWishlist(discover.Item{
		Title:    "OfflineWish",
		Source:   "vndb",
		SourceID: "v99999",
		CoverURL: srv.URL + "/missing.png",
	})
	if err != nil || wish.Status != domain.StatusWantToPlay {
		t.Fatalf("AddDiscoverItemToWishlist should preserve card creation offline, got %+v err=%v", wish, err)
	}
}

func TestArchiveRemoteCoversReturnsDetailedFailures(t *testing.T) {
	validPNG := testPNGBytes(t, 640, 360)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(validPNG)
		case "/missing.png":
			http.NotFound(w, r)
		case "/html.jpg":
			_, _ = w.Write([]byte("<html>bad</html>"))
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()

	c, base := newCoverMediaTestContainer(t)
	exe := filepath.Join(base, "g.exe")
	_ = os.WriteFile(exe, []byte("MZ"), 0o644)
	imported, err := c.Import.ImportGames([]app.PickedLaunchFile{
		{Title: "FailureGame", ExecutablePath: exe, InstallPath: base, WorkingDirectory: base},
	})
	if err != nil {
		t.Fatal(err)
	}
	gid := imported[0].ID

	covURL := srv.URL + "/missing.png"
	bgURL := srv.URL + "/html.jpg"
	if _, err := c.Repo.PatchGame(context.Background(), gid, domain.GamePatch{
		Mode:           domain.PatchModeSystem,
		CoverPath:      &covURL,
		BackgroundPath: &bgURL,
	}); err != nil {
		t.Fatal(err)
	}

	res, err := c.CoverSvc.ArchiveRemoteCovers()
	if err != nil {
		t.Fatalf("ArchiveRemoteCovers: %v", err)
	}
	if res.Failed != 2 || len(res.Failures) != 2 {
		t.Fatalf("expected 2 detailed failures, got %+v", res)
	}
	seenFields := map[string]bool{}
	for _, f := range res.Failures {
		if f.GameID != gid || f.GameTitle != "FailureGame" || f.URL == "" || f.Reason == "" {
			t.Fatalf("incomplete failure entry: %+v", f)
		}
		seenFields[f.Field] = true
	}
	if !seenFields["cover"] || !seenFields["background"] {
		t.Fatalf("expected both cover and background failure fields, got %+v", res.Failures)
	}
}

func TestMigrateCacheValidatesWritableAndPreservesOldState(t *testing.T) {
	c, base := newCoverMediaTestContainer(t)
	before, err := c.CoverSvc.GetCacheStats()
	if err != nil {
		t.Fatal(err)
	}

	// Regular file target must fail with ErrPathInvalid and leave old root intact.
	notDir := filepath.Join(base, "regular-file")
	_ = os.WriteFile(notDir, []byte("x"), 0o644)
	if _, err := c.CoverSvc.MigrateCache(notDir); err == nil {
		t.Fatal("expected MigrateCache failure for regular file path")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrPathInvalid {
		t.Fatalf("expected ErrPathInvalid, got %v", err)
	}

	afterFail, err := c.CoverSvc.GetCacheStats()
	if err != nil || afterFail.Root != before.Root {
		t.Fatalf("expected old cache root preserved after failed migrate, before=%q after=%q err=%v", before.Root, afterFail.Root, err)
	}

	// Valid writable dir succeeds.
	newRoot := filepath.Join(base, "new-cache")
	afterOK, err := c.CoverSvc.MigrateCache(newRoot)
	if err != nil || afterOK.Root != newRoot {
		t.Fatalf("expected MigrateCache to switch to %q, got %+v err=%v", newRoot, afterOK, err)
	}
}

func TestCleanCacheAndSetCacheLimitSurfaceDeleteFailures(t *testing.T) {
	c, _ := newCoverMediaTestContainer(t)
	st, err := c.CoverSvc.GetCacheStats()
	if err != nil {
		t.Fatal(err)
	}
	thumbDir := filepath.Join(st.Root, "thumbnails")
	if err := os.MkdirAll(thumbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	lockedFile := filepath.Join(thumbDir, "locked.jpg")
	if err := os.WriteFile(lockedFile, bytes.Repeat([]byte("A"), 2048), 0o644); err != nil {
		t.Fatal(err)
	}

	// On Windows, holding an open file handle via os.Open prevents os.Remove deterministically.
	f, err := os.Open(lockedFile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	cleanRes, cleanErr := c.CoverSvc.CleanCache(100)
	if cleanErr == nil {
		t.Skip("OS allowed removing open file (non-Windows semantics)")
	}
	if !strings.Contains(cleanErr.Error(), "cache_cleanup_incomplete") {
		t.Fatalf("expected cache_cleanup_incomplete error, got %v", cleanErr)
	}
	if len(cleanRes.SkipReasons) == 0 || cleanRes.SkipReasons[0].Reason != "delete-failed" {
		t.Fatalf("expected delete-failed skipReason, got %+v", cleanRes)
	}

	if _, err := c.CoverSvc.SetCacheLimit(100); err == nil {
		t.Fatal("SetCacheLimit must propagate CleanCache delete failure instead of swallowing it")
	}
}

func TestBookshelfBatchValidationAndNoSilentSuccess(t *testing.T) {
	c, base := newCoverMediaTestContainer(t)
	exe := filepath.Join(base, "b.exe")
	_ = os.WriteFile(exe, []byte("MZ"), 0o644)
	imported, err := c.Import.ImportGames([]app.PickedLaunchFile{
		{Title: "ShelfGame", ExecutablePath: exe, InstallPath: base, WorkingDirectory: base},
	})
	if err != nil {
		t.Fatal(err)
	}
	gid := imported[0].ID

	shelf, err := c.Library.CreateBookshelf("Favorites")
	if err != nil {
		t.Fatal(err)
	}

	// Nonexistent bookshelf must return ErrNotFound on Assign, Remove, Rename, Delete.
	if _, err := c.Library.AssignBookshelves([]string{gid}, []string{"missing-shelf"}); err == nil {
		t.Fatal("AssignBookshelves should fail for nonexistent bookshelf")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := c.Library.RemoveGamesFromBookshelf([]string{gid}, "missing-shelf"); err == nil {
		t.Fatal("RemoveGamesFromBookshelf should fail for nonexistent bookshelf")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := c.Library.RenameBookshelf("missing-shelf", "NewName"); err == nil {
		t.Fatal("RenameBookshelf should fail for nonexistent bookshelf")
	}
	if err := c.Library.DeleteBookshelf("missing-shelf"); err == nil {
		t.Fatal("DeleteBookshelf should fail for nonexistent bookshelf")
	}

	// Atomic pre-check: valid game + nonexistent game must fail WITHOUT modifying valid game.
	if _, err := c.Library.AssignBookshelves([]string{gid, "missing-game"}, []string{shelf.ID}); err == nil {
		t.Fatal("AssignBookshelves should fail when any gameId does not exist")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	reloaded, err := c.Repo.GetGame(context.Background(), gid)
	if err != nil || len(reloaded.BookshelfIDs) != 0 {
		t.Fatalf("valid game must remain unchanged when batch fails pre-check, got %+v err=%v", reloaded.BookshelfIDs, err)
	}

	// Valid batch assign and remove succeed.
	if updated, err := c.Library.AssignBookshelves([]string{gid}, []string{shelf.ID}); err != nil || len(updated) != 1 || len(updated[0].BookshelfIDs) != 1 {
		t.Fatalf("AssignBookshelves valid failed: %+v err=%v", updated, err)
	}
	if updated, err := c.Library.RemoveGamesFromBookshelf([]string{gid}, shelf.ID); err != nil || len(updated) != 1 || len(updated[0].BookshelfIDs) != 0 {
		t.Fatalf("RemoveGamesFromBookshelf valid failed: %+v err=%v", updated, err)
	}
}
