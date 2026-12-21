//go:build windows

package launcher

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanComplexWrapperUnwrappingAndExclusions(t *testing.T) {
	root := t.TempDir()
	// Minimal valid PE32/PE32+ IMAGE_SUBSYSTEM_WINDOWS_GUI / CUI binaries
	guiPE := buildMinimalPESubsystemBinary(0x8664, 2) // AMD64 + IMAGE_SUBSYSTEM_WINDOWS_GUI
	cliPE := buildMinimalPESubsystemBinary(0x014c, 3) // I386 + IMAGE_SUBSYSTEM_WINDOWS_CUI

	writeFile := func(rel string, data []byte) string {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return full
	}

	// 1. Single-child archive wrapper
	writeFile(filepath.Join("外层打包_v1.2", "千恋万花", "senren.exe"), guiPE)
	// 2. Multi-layer category wrapper stopping before runtime "bin" folder
	writeFile(filepath.Join("多重分类", "厂商A", "系列X", "真作品名", "bin", "真作品名.exe"), guiPE)
	// 3. Collection wrapper where sibling hits depth-limit (must NOT block split) + CamelCase StartGame + junk DXSETUP/vcredist
	writeFile(filepath.Join("柚子社合集", "魔女的夜宴", "StartGame.exe"), guiPE)
	writeFile(filepath.Join("柚子社合集", "魔女的夜宴", "DXSETUP.exe"), guiPE)
	writeFile(filepath.Join("柚子社合集", "魔女的夜宴", "vcredist_x86.exe"), guiPE)
	writeFile(filepath.Join("柚子社合集", "RIDDLE JOKER", "riddle.exe"), guiPE)
	writeFile(filepath.Join("柚子社合集", "RIDDLE JOKER", "savedata", "l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9", "slot.dat"), []byte("save"))
	// 4. Localized executable alongside Reporter/Debugger/Settings
	writeFile(filepath.Join("魔法使之夜", "魔法使之夜(汉化).exe"), guiPE)
	writeFile(filepath.Join("魔法使之夜", "CrashReporter.exe"), guiPE)
	writeFile(filepath.Join("魔法使之夜", "SiglusDebugger.exe"), guiPE)
	writeFile(filepath.Join("魔法使之夜", "游戏设置.exe"), guiPE)
	// 5. Maintenance/console-only directory must never auto-recommend anything
	writeFile(filepath.Join("只有工具没有游戏", "vcredist_x64.exe"), guiPE)
	writeFile(filepath.Join("只有工具没有游戏", "unins000.exe"), guiPE)
	writeFile(filepath.Join("只有工具没有游戏", "cli32.exe"), cliPE)
	// 6. Genuine ambiguous dual EXEs counterexample must stay NeedsReview
	writeFile(filepath.Join("真双版本冲突", "routeA.exe"), guiPE)
	writeFile(filepath.Join("真双版本冲突", "routeB.exe"), guiPE)
	// 7. 10-level deep directory is now discovered on default depth 12,
	// while a 14-level deep directory exceeds default depth 12 and is recovered on depth 20.
	writeFile(filepath.Join("十层深水区", "L1", "L2", "L3", "L4", "L5", "L6", "L7", "L8", "L9", "DeepGame10", "deep10.exe"), guiPE)
	writeFile(filepath.Join("十四层深水区", "L1", "L2", "L3", "L4", "L5", "L6", "L7", "L8", "L9", "L10", "L11", "L12", "L13", "DeepGame14", "deep14.exe"), guiPE)

	res, err := ScanLaunchCandidates(context.Background(), root, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanLaunchCandidates failed: %v", err)
	}
	if !res.LimitReached {
		t.Fatalf("expected LimitReached=true when 14-level folder exceeds default depth %d", DefaultScanMaxDepth)
	}

	findByExe := func(cands []struct {
		Title, Exe, Install string
		Rec, Review         bool
	}, suffix string) *struct {
		Title, Exe, Install string
		Rec, Review         bool
	} {
		for i := range cands {
			if strings.HasSuffix(strings.ToLower(cands[i].Exe), strings.ToLower(suffix)) {
				return &cands[i]
			}
		}
		return nil
	}

	var got []struct {
		Title, Exe, Install string
		Rec, Review         bool
	}
	for _, c := range res.Candidates {
		got = append(got, struct {
			Title, Exe, Install string
			Rec, Review         bool
		}{c.Title, c.ExecutablePath, c.InstallPath, c.Recommended, c.NeedsReview})
	}

	if c := findByExe(got, "senren.exe"); c == nil || c.Title != "千恋万花" || !c.Rec || !strings.HasSuffix(c.Install, filepath.Join("外层打包_v1.2", "千恋万花")) {
		t.Fatalf("expected single-child wrapper unwrap for senren.exe, got %+v", c)
	}
	if c := findByExe(got, "真作品名.exe"); c == nil || c.Title != "真作品名" || !c.Rec || !strings.HasSuffix(c.Install, filepath.Join("多重分类", "厂商A", "系列X", "真作品名")) {
		t.Fatalf("expected multi-layer unwrap stopping before bin, got %+v", c)
	}
	if c := findByExe(got, "StartGame.exe"); c == nil || c.Title != "魔女的夜宴" || !c.Rec || c.Review {
		t.Fatalf("expected StartGame.exe recommended for 魔女的夜宴 despite sibling depth-limit, got %+v", c)
	}
	for _, junk := range []string{"DXSETUP.exe", "vcredist_x86.exe", "CrashReporter.exe", "SiglusDebugger.exe", "游戏设置.exe", "vcredist_x64.exe", "unins000.exe"} {
		if c := findByExe(got, junk); c != nil && c.Rec {
			t.Fatalf("maintenance/utility exe %q must never be recommended: %+v", junk, c)
		}
	}
	if c := findByExe(got, "魔法使之夜(汉化).exe"); c == nil || !c.Rec || c.Review {
		t.Fatalf("expected localized exe recommended over auxiliary tools, got %+v", c)
	}
	if cA, cB := findByExe(got, "routeA.exe"), findByExe(got, "routeB.exe"); cA == nil || cB == nil || cA.Rec || cB.Rec || !cA.Review || !cB.Review {
		t.Fatalf("expected dual game EXEs to remain needsReview, got A=%+v B=%+v", cA, cB)
	}

	if c := findByExe(got, "riddle.exe"); c == nil || c.Title != "RIDDLE JOKER" || !c.Rec || c.Review {
		t.Fatalf("expected RIDDLE JOKER recommended on default scan (savedata pruned), got %+v", c)
	}
	if c := findByExe(got, "deep10.exe"); c == nil || c.Title != "DeepGame10" || !c.Rec || c.Review {
		t.Fatalf("expected 10-level DeepGame10 recommended at default depth 12, got %+v", c)
	}

	d20 := 20
	res20, err := ScanLaunchCandidates(context.Background(), root, ScanOptions{MaxDepth: &d20})
	if err != nil {
		t.Fatalf("ScanLaunchCandidates(depth=20) failed: %v", err)
	}
	if res20.LimitReached {
		t.Fatalf("expected LimitReached=false at depth 20")
	}
	var foundDeep, foundRiddle bool
	for _, c := range res20.Candidates {
		if strings.HasSuffix(strings.ToLower(c.ExecutablePath), "deep14.exe") && c.Title == "DeepGame14" && c.Recommended {
			foundDeep = true
		}
		if strings.HasSuffix(strings.ToLower(c.ExecutablePath), "riddle.exe") && c.Title == "RIDDLE JOKER" && c.Recommended {
			foundRiddle = true
		}
	}
	if !foundDeep || !foundRiddle {
		t.Fatalf("expected both DeepGame14 (%v) and RIDDLE JOKER (%v) recommended at depth 20", foundDeep, foundRiddle)
	}
}

func buildMinimalPESubsystemBinary(machine uint16, subsystem uint16) []byte {
	buf := make([]byte, 0x200)
	// DOS MZ header
	buf[0], buf[1] = 'M', 'Z'
	const peOff = 0x80
	buf[0x3c] = peOff
	// PE\0\0
	buf[peOff], buf[peOff+1] = 'P', 'E'
	// COFF header (20 bytes at peOff+4): Machine at +0, SizeOfOptionalHeader at +16
	buf[peOff+4] = byte(machine)
	buf[peOff+5] = byte(machine >> 8)
	buf[peOff+4+16] = 0x60 // optional header size
	// Optional header starts at peOff+24
	opt := peOff + 24
	if machine == 0x8664 {
		// PE32+ magic 0x020b; Subsystem at opt+68
		buf[opt], buf[opt+1] = 0x0b, 0x02
	} else {
		// PE32 magic 0x010b; Subsystem at opt+68
		buf[opt], buf[opt+1] = 0x0b, 0x01
	}
	buf[opt+68] = byte(subsystem)
	buf[opt+69] = byte(subsystem >> 8)
	return buf
}
