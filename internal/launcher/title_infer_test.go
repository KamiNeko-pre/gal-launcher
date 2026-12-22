package launcher

import (
	"testing"
)

func TestInferTitleFromLaunchPath(t *testing.T) {
	cases := []struct {
		name string
		path string
		want string
	}{
		// Reported and sibling generic engine/launcher names fall back to parent folder name.
		{"SiglusEngine", `D:\Gal\Summer Pockets\SiglusEngine.exe`, "Summer Pockets"},
		{"SiglusEngine_chs", `D:\Gal\Summer Pockets\SiglusEngine_chs.exe`, "Summer Pockets"},
		{"BGI", `D:\Gal\素晴日\BGI.exe`, "素晴日"},
		{"Game", `D:\Gal\White Album 2\Game.exe`, "White Album 2"},
		{"start", `D:\Gal\SenrenBanka\start.exe`, "SenrenBanka"},
		{"cmvs", `D:\Gal\Amatsutsumi\cmvs.exe`, "Amatsutsumi"},
		{"cmvs64", `D:\Gal\Amatsutsumi\cmvs64.exe`, "Amatsutsumi"},
		{"kirikiri", `D:\Gal\Fate\kirikiri.exe`, "Fate"},
		{"StartGame", `D:\Gal\Sabbat of the Witch\StartGame.exe`, "Sabbat of the Witch"},
		{"启动游戏", `D:\Gal\魔女的夜宴\启动游戏.exe`, "魔女的夜宴"},
		{"Game_CHS", `D:\Gal\千恋万花\Game_CHS.exe`, "千恋万花"},
		// Generic exe directly under drive root must NOT return "\" or "D:\".
		{"DriveRootSiglus", `D:\SiglusEngine.exe`, "SiglusEngine"},
		{"DriveRootGame", `C:\Game.exe`, "Game"},
		// Game-specific exe names MUST be preserved.
		{"TitleExe", `D:\Gal\柚子社合集\千恋万花.exe`, "千恋万花"},
		{"TitleWithStartPrefix", `D:\Gal\Collection\Start_of_Summer.exe`, "Start_of_Summer"},
		{"TitleWithGamePrefix", `D:\Gal\Collection\Game_Of_Life.exe`, "Game_Of_Life"},
		{"LocalizedTitleExe", `D:\Gal\TYPEMOON\魔法使之夜(汉化).exe`, "魔法使之夜(汉化)"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := InferTitleFromLaunchPath(tc.path); got != tc.want {
				t.Fatalf("InferTitleFromLaunchPath(%q) = %q, want %q", tc.path, got, tc.want)
			}
		})
	}
}
