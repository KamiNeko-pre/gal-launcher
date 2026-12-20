package app_test

import (
	"context"
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/domain"
)

func TestContainerMagpieBridgeArchivedStateAndThumbnailProtection(t *testing.T) {
	tmp := t.TempDir()
	c, err := app.NewContainer(app.Config{
		UserDataDir:      filepath.Join(tmp, "ud"),
		Emitter:          &recordingEmitter{},
		Dialogs:          &stubDialogs{},
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	defer c.Shutdown(context.Background())

	if c.MagpieBridge == nil {
		t.Fatal("expected NewContainer to wire default Win32MagpieBridge")
	}

	// Verify Archived + ArchivedAt patch & SQLite persistence.
	coverActive := filepath.Join(tmp, "active_cover.png")
	heroActive := filepath.Join(tmp, "active_hero.png")
	orphanImg := filepath.Join(tmp, "orphan.png")
	writeTestPNG(t, coverActive, 1920, 1080, color.RGBA{R: 200, G: 50, B: 50, A: 255})
	writeTestPNG(t, heroActive, 2400, 1350, color.RGBA{R: 50, G: 200, B: 50, A: 255})
	writeTestPNG(t, orphanImg, 1920, 1080, color.RGBA{R: 50, G: 50, B: 200, A: 255})

	imported, err := c.Import.ImportGames([]app.PickedLaunchFile{
		{
			Title:          "Active Game",
			ExecutablePath: filepath.Join(tmp, "game.exe"),
			CoverPath:      coverActive,
			BackgroundPath: heroActive,
		},
	})
	if err != nil || len(imported) != 1 {
		t.Fatalf("ImportGames failed: %+v err=%v", imported, err)
	}
	g := imported[0]

	archivedTrue := true
	archivedAt := "2026-12-02T10:00:00Z"
	patched, err := c.Library.PatchGame(g.ID, domain.GamePatch{
		Mode:       domain.PatchModeManual,
		Archived:   &archivedTrue,
		ArchivedAt: &archivedAt,
	})
	if err != nil || !patched.Archived || patched.ArchivedAt != archivedAt {
		t.Fatalf("PatchGame archived failed: %+v err=%v", patched, err)
	}
	reloaded, err := c.Repo.GetGame(context.Background(), g.ID)
	if err != nil || !reloaded.Archived || reloaded.ArchivedAt != archivedAt {
		t.Fatalf("reloaded archived mismatch: %+v err=%v", reloaded, err)
	}

	// Generate cached thumbnails for both active game's CoverPath/BackgroundPath and an orphan image.
	reqThumb := httptest.NewRequest(http.MethodGet, "/media/thumb?path="+url.QueryEscape(g.CoverPath), nil)
	recThumb := httptest.NewRecorder()
	c.ServeMediaHTTP(recThumb, reqThumb, nil)
	if recThumb.Code != http.StatusOK {
		t.Fatalf("serve active thumb failed: %d", recThumb.Code)
	}
	reqHero := httptest.NewRequest(http.MethodGet, "/media/hero?path="+url.QueryEscape(g.BackgroundPath), nil)
	recHero := httptest.NewRecorder()
	c.ServeMediaHTTP(recHero, reqHero, nil)
	if recHero.Code != http.StatusOK {
		t.Fatalf("serve active hero failed: %d", recHero.Code)
	}
	orphanRes, err := c.Thumbs.GetOrCreate(orphanImg, 480)
	if err != nil || orphanRes.IsOriginal {
		t.Fatalf("expected orphan thumb generated, got %+v err=%v", orphanRes, err)
	}

	// CleanCache(1) must delete the orphan thumbnail while protecting active game's thumbnails as in-use!
	cleanRes, err := c.CoverSvc.CleanCache(1)
	if err != nil {
		t.Fatalf("CleanCache failed: %v", err)
	}
	if _, statErr := os.Stat(orphanRes.Path); !os.IsNotExist(statErr) {
		t.Fatalf("expected orphan thumbnail to be evicted, still exists: %s", orphanRes.Path)
	}
	activeThumbPaths := c.Thumbs.CachedPathsForSource(g.CoverPath)
	if len(activeThumbPaths) == 0 {
		t.Fatal("expected CachedPathsForSource to return candidate paths")
	}
	foundProtected := false
	for _, r := range cleanRes.SkipReasons {
		if r.Reason == "in-use" {
			foundProtected = true
			if _, statErr := os.Stat(r.Path); statErr != nil {
				t.Fatalf("protected in-use thumbnail missing on disk: %s (%v)", r.Path, statErr)
			}
		}
	}
	if !foundProtected {
		t.Fatalf("expected active game's thumbnails protected as in-use, got cleanRes=%+v", cleanRes)
	}
}
