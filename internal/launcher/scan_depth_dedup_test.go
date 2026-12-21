//go:build windows

package launcher

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gal-launcher-v2/internal/win32"
)

func stubShortcutReader(targets map[string]win32.ShortcutInfo) ShortcutReader {
	return func(lnkPath string) (win32.ShortcutInfo, error) {
		if info, ok := targets[pathCompareKey(lnkPath)]; ok {
			return info, nil
		}
		return win32.ShortcutInfo{}, os.ErrNotExist
	}
}

func TestScanPillar3DepthPruningWrappersLnkFoldingAndTieBreak(t *testing.T) {
	root := t.TempDir()
	guiPE := buildMinimalPESubsystemBinary(0x8664, 2)

	write := func(rel string, data []byte) string {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return full
	}

	// 1. Publisher folder with a loose .iso MUST still split sibling games AND surface the loose .iso.
	write(filepath.Join("厂商合集", "BonusDisc.iso"), []byte("iso"))
	write(filepath.Join("厂商合集", "作品甲", "alpha.exe"), guiPE)
	write(filepath.Join("厂商合集", "作品乙", "beta.exe"), guiPE)

	// 2. Single-child archive wrapper with cover.jpg, manual.pdf, and 特典/OST folders MUST still unwrap.
	write(filepath.Join("[汉化组] 包装壳", "cover.jpg"), []byte("jpg"))
	write(filepath.Join("[汉化组] 包装壳", "说明书.pdf"), []byte("pdf"))
	write(filepath.Join("[汉化组] 包装壳", "特典", "cg01.png"), []byte("png"))
	write(filepath.Join("[汉化组] 包装壳", "OST", "track01.flac"), []byte("flac"))
	write(filepath.Join("[汉化组] 包装壳", "夏日口袋", "summer.exe"), guiPE)

	// 3. Same-folder .lnk pointing to sibling .exe (no custom args) MUST be folded away without creating NeedsReview.
	sakuraExe := write(filepath.Join("樱之诗", "sakura.exe"), guiPE)
	sakuraLnk := write(filepath.Join("樱之诗", "启动樱之诗.lnk"), []byte("lnk"))

	// 4. Generic engine binary (BGI.exe) alongside titled exe OR CHS exe alongside generic Game.exe:
	//    non-generic / CHS MUST auto-select cleanly as Recommended.
	write(filepath.Join("苍之彼方", "BGI.exe"), guiPE)
	write(filepath.Join("苍之彼方", "苍之彼方.exe"), guiPE)
	write(filepath.Join("苍之彼方", "LEProc.exe"), guiPE) // helper noise
	write(filepath.Join("苍之彼方", "CefSharp.BrowserSubprocess.exe"), guiPE)

	write(filepath.Join("星辰恋曲", "Game.exe"), guiPE)
	write(filepath.Join("星辰恋曲", "星辰恋曲_CHS.exe"), guiPE)

	// 5. Deep non-game asset subtrees (_CommonRedist, voice, OST) MUST be pruned so they never trigger depth-limit.
	write(filepath.Join("大型作品", "main.exe"), guiPE)
	write(filepath.Join("大型作品", "_CommonRedist", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "setup.exe"), guiPE)
	write(filepath.Join("大型作品", "voice", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "001.ogg"), []byte("ogg"))

	shortcuts := stubShortcutReader(map[string]win32.ShortcutInfo{
		pathCompareKey(sakuraLnk): {TargetPath: sakuraExe},
	})

	res, err := ScanLaunchCandidates(context.Background(), root, ScanOptions{ShortcutReader: shortcuts})
	if err != nil {
		t.Fatalf("ScanLaunchCandidates failed: %v", err)
	}
	if res.LimitReached {
		t.Fatalf("expected pruned non-game asset subtrees not to trigger LimitReached, items=%+v", res.Items)
	}

	byExe := make(map[string]struct {
		title, install string
		rec, review    bool
	})
	for _, c := range res.Candidates {
		byExe[strings.ToLower(filepath.Base(c.ExecutablePath))] = struct {
			title, install string
			rec, review    bool
		}{c.Title, c.InstallPath, c.Recommended, c.NeedsReview}
	}

	// Verify publisher + loose ISO split.
	if a, ok := byExe["alpha.exe"]; !ok || a.title != "作品甲" || !a.rec {
		t.Fatalf("expected 作品甲 split & recommended despite loose ISO, got %+v", a)
	}
	if b, ok := byExe["beta.exe"]; !ok || b.title != "作品乙" || !b.rec {
		t.Fatalf("expected 作品乙 split & recommended despite loose ISO, got %+v", b)
	}
	var foundLooseISO bool
	for _, item := range res.Items {
		for _, iso := range item.ISOPaths {
			if strings.EqualFold(filepath.Base(iso), "BonusDisc.iso") {
				foundLooseISO = true
			}
		}
	}
	if !foundLooseISO {
		t.Fatalf("expected loose BonusDisc.iso preserved in scan items, got %+v", res.Items)
	}

	// Verify single-child wrapper with image/pdf/特典/OST unwrapped to 夏日口袋.
	if s, ok := byExe["summer.exe"]; !ok || s.title != "夏日口袋" || !s.rec || !strings.HasSuffix(s.install, filepath.Join("[汉化组] 包装壳", "夏日口袋")) {
		t.Fatalf("expected single wrapper with sidecars unwrapped to 夏日口袋, got %+v", s)
	}

	// Verify .lnk folded away cleanly.
	if _, hasLnk := byExe["启动樱之诗.lnk"]; hasLnk {
		t.Fatalf("expected redundant sibling .lnk to be folded away, got %+v", res.Candidates)
	}
	if sk, ok := byExe["sakura.exe"]; !ok || !sk.rec || sk.review {
		t.Fatalf("expected sakura.exe cleanly recommended after .lnk folding, got %+v", sk)
	}

	// Verify folder-name / non-generic engine tie-break and helper exclusion.
	if ao, ok := byExe["苍之彼方.exe"]; !ok || !ao.rec || ao.review {
		t.Fatalf("expected 苍之彼方.exe recommended over BGI.exe and helpers, got %+v", ao)
	}
	if le, ok := byExe["leproc.exe"]; ok && le.rec {
		t.Fatalf("LEProc.exe must never be recommended: %+v", le)
	}
	if cef, ok := byExe["cefsharp.browsersubprocess.exe"]; ok && cef.rec {
		t.Fatalf("CefSharp.BrowserSubprocess.exe must never be recommended: %+v", cef)
	}

	// Verify CHS beats generic Game.exe.
	if chs, ok := byExe["星辰恋曲_chs.exe"]; !ok || !chs.rec || chs.review {
		t.Fatalf("expected 星辰恋曲_CHS.exe recommended over Game.exe, got %+v", chs)
	}
	if mainC, ok := byExe["main.exe"]; !ok || !mainC.rec || mainC.review {
		t.Fatalf("expected 大型作品/main.exe cleanly recommended after pruning, got %+v", mainC)
	}
}
