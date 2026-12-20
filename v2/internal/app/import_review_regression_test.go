package app_test

import (
	"context"
	"encoding/json"
	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func TestSteamReviewMissingMeasurementAndBinding(t *testing.T) {
	c, err := app.NewContainer(app.Config{UserDataDir: t.TempDir(), SkipStartupAsync: true, Emitter: &recordingEmitter{}, Dialogs: &stubDialogs{}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())
	apply := func(body string) domain.SteamImportApplyResult {
		t.Helper()
		var sel []domain.SteamImportSelection
		if err := json.Unmarshal([]byte(body), &sel); err != nil {
			t.Fatal(err)
		}
		r, err := c.Import.ImportSteamGames(sel)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	initial := apply(`[{"appId":10,"name":"Twin","playtimeSeconds":1200}]`).Created[0]
	r := apply(`[{"appId":10,"name":"Twin"}]`)
	if got := r.Updated[0].SteamPlaySeconds; got != 1200 {
		t.Errorf("absent stat erased 1200s: %d", got)
	}
	r = apply(`[{"appId":10,"name":"Twin","playtimeSeconds":0}]`)
	if got := r.Updated[0].SteamPlaySeconds; got != 0 {
		t.Errorf("known zero ignored: %d", got)
	}
	r = apply(`[{"appId":11,"name":"Twin","playtimeSeconds":10}]`)
	if len(r.Created) != 1 || len(r.Updated) != 0 {
		t.Error("distinct AppID merged by title")
	}
	r = apply(`[{"appId":12,"name":"Twin","targetGameId":"` + initial.ID + `"}]`)
	if len(r.Updated) != 0 || r.Skipped != 1 {
		t.Error("stale explicit target allowed")
	}
}
func TestReviewCleanSharedBudget(t *testing.T) {
	c, err := app.NewContainer(app.Config{UserDataDir: t.TempDir(), SkipStartupAsync: true, Emitter: &recordingEmitter{}, Dialogs: &stubDialogs{}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())
	st, err := c.CoverSvc.GetCacheStats()
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"cover-candidates", "thumbnails"} {
		p := filepath.Join(st.Root, dir)
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "synthetic.tmp"), make([]byte, 70), 0644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := c.CoverSvc.CleanCache(100)
	if err != nil {
		t.Fatal(err)
	}
	if r.BeforeBytes != 140 || r.AfterBytes > 100 {
		t.Fatalf("shared budget 100, before=%d after=%d", r.BeforeBytes, r.AfterBytes)
	}
}

func TestReviewAutomaticSharedBudget(t *testing.T) {
	c, err := app.NewContainer(app.Config{UserDataDir: t.TempDir(), SkipStartupAsync: true, Emitter: &recordingEmitter{}, Dialogs: &stubDialogs{}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())
	st, err := c.CoverSvc.SetCacheLimit(100)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(st.Root, "thumbnails")
	if err = os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "unused.jpg"), make([]byte, 70), 0644); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(st.Root, "cover-candidates", "fresh.png")
	if err = c.CoverCache.SaveImageFile(fresh, make([]byte, 70)); err != nil {
		t.Fatal(err)
	}
	st, err = c.CoverSvc.GetCacheStats()
	if err != nil {
		t.Fatal(err)
	}
	if st.TotalBytes != 70 {
		t.Fatalf("shared auto-eviction retained %d bytes, want 70", st.TotalBytes)
	}
	if _, err = os.Stat(fresh); err != nil {
		t.Fatalf("newly written cover missing: %v", err)
	}
}
