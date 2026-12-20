package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestImportServiceAlternatePathsDedupeAndCancelledPartialScan(t *testing.T) {
	c, err := NewContainer(Config{
		UserDataDir:      t.TempDir(),
		Version:          "2.0.0-test",
		SkipStartupAsync: true,
	})
	if err != nil {
		t.Fatalf("NewContainer: %v", err)
	}
	t.Cleanup(func() { c.Shutdown(context.Background()) })

	// 1. Import a merged game with alternateLaunchPaths, then re-import an alternate path -> must dedupe!
	imported, err := c.Import.ImportGames([]PickedLaunchFile{{
		Title:                "千恋万花",
		ExecutablePath:       `D:\Gal\Senren\senren_chs.exe`,
		AlternateLaunchPaths: []string{`D:\Gal\Senren\senren.exe`, `D:\Gal\Senren\senren_chs.exe`},
		InstallPath:          `D:\Gal\Senren`,
		WorkingDirectory:     `D:\Gal\Senren`,
	}})
	if err != nil || len(imported) != 1 {
		t.Fatalf("ImportGames failed: len=%d err=%v", len(imported), err)
	}
	if len(imported[0].AlternateLaunchPaths) != 1 || imported[0].AlternateLaunchPaths[0] != `D:\Gal\Senren\senren.exe` {
		t.Fatalf("expected deduplicated AlternateLaunchPaths, got %+v", imported[0].AlternateLaunchPaths)
	}

	dupRes, err := c.Import.ImportGames([]PickedLaunchFile{{
		Title:            "千恋万花 (日文版)",
		ExecutablePath:   `D:\Gal\Senren\senren.exe`,
		InstallPath:      `D:\Gal\Senren`,
		WorkingDirectory: `D:\Gal\Senren`,
	}})
	if err != nil || len(dupRes) != 1 || dupRes[0].ID != imported[0].ID {
		t.Fatalf("expected alternate executable path to deduplicate against existing game, got %+v err=%v", dupRes, err)
	}

	// 2. Cancelled scan returns partial results cleanly (err == nil, Cancelled == true) over Wails RPC.
	root := filepath.Join(t.TempDir(), "BulkRoot")
	g1 := filepath.Join(root, "01_First")
	g2 := filepath.Join(root, "02_Second")
	if err := os.MkdirAll(g1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(g2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g1, "start.exe"), []byte("not-pe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g2, "start.exe"), []byte("not-pe"), 0o644); err != nil {
		t.Fatal(err)
	}

	origEmitter := c.emitter
	c.emitter = funcEmitter(func(event string, data ...any) {
		origEmitter.Emit(event, data...)
		if event == "import:scanProgress" && len(data) > 0 {
			if p, ok := data[0].(domain.LaunchScanProgress); ok && p.ScannedFiles >= 1 {
				c.Import.CancelLaunchScan()
			}
		}
	})

	scanRes, err := c.Import.ScanLaunchCandidates(root, &domain.LaunchScanOptions{MaxDurationMs: int((30 * time.Second).Milliseconds())})
	if err != nil {
		t.Fatalf("expected cancelled scan to return partial result with nil error for Wails RPC, got err=%v", err)
	}
	if !scanRes.Cancelled {
		t.Fatalf("expected scanRes.Cancelled=true, got %+v", scanRes)
	}
	if len(scanRes.Candidates) == 0 {
		t.Fatalf("expected partial candidates preserved after cancel, got %+v", scanRes)
	}
}

type funcEmitter func(event string, data ...any)

func (f funcEmitter) Emit(event string, data ...any) { f(event, data...) }
