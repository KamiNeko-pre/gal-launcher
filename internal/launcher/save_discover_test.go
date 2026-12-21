package launcher

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"gal-launcher-v2/internal/domain"
)

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func encodeUTF16LEWithBOM(s string) []byte {
	u16 := utf16.Encode([]rune(s))
	buf := make([]byte, 2+len(u16)*2)
	buf[0], buf[1] = 0xFF, 0xFE
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(buf[2+i*2:2+i*2+2], v)
	}
	return buf
}

func TestPortableSavePathExtendedTokensRoundTrip(t *testing.T) {
	root := t.TempDir()
	env := &PortablePathEnv{
		Documents:       filepath.Join(root, "OneDrive", "Documents"),
		AppData:         filepath.Join(root, "AppData", "Roaming"),
		LocalAppData:    filepath.Join(root, "AppData", "Local"),
		LocalLow:        filepath.Join(root, "AppData", "LocalLow"),
		SavedGames:      filepath.Join(root, "Saved Games"),
		PublicDocuments: filepath.Join(root, "Public", "Documents"),
		ProgramData:     filepath.Join(root, "ProgramData"),
	}
	installDir := filepath.Join(root, "Games", "MyVN")

	cases := []struct {
		raw      string
		portable string
	}{
		{filepath.Join(env.LocalLow, "StudioU", "MyVN"), `%LOCALLOW%\StudioU\MyVN`},
		{filepath.Join(env.SavedGames, "KEY", "SummerPockets"), `%SAVED_GAMES%\KEY\SummerPockets`},
		{filepath.Join(env.PublicDocuments, "Softpal", "GameA"), `%PUBLIC_DOCUMENTS%\Softpal\GameA`},
		{filepath.Join(env.ProgramData, "BrandX", "Save"), `%PROGRAMDATA%\BrandX\Save`},
		{filepath.Join(env.Documents, "Yuzusoft", "Senren"), `%DOCUMENTS%\Yuzusoft\Senren`},
	}

	for _, tc := range cases {
		folded := FoldPortableSavePath(tc.raw, installDir, env)
		wantFolded := filepath.FromSlash(strings.ReplaceAll(tc.portable, `\`, "/"))
		if !strings.EqualFold(folded, wantFolded) {
			t.Fatalf("FoldPortableSavePath(%q) = %q, want %q", tc.raw, folded, wantFolded)
		}
		expanded := ExpandPortableSavePath(folded, installDir, env)
		if !strings.EqualFold(expanded, tc.raw) {
			t.Fatalf("ExpandPortableSavePath(%q) = %q, want %q", folded, expanded, tc.raw)
		}
	}
}

func TestDiscoverSavePathCandidatesMultiEngineAndMultiRoot(t *testing.T) {
	tmp := t.TempDir()
	env := &PortablePathEnv{
		Documents:       filepath.Join(tmp, "OneDrive", "Documents"),
		AppData:         filepath.Join(tmp, "AppData", "Roaming"),
		LocalAppData:    filepath.Join(tmp, "AppData", "Local"),
		LocalLow:        filepath.Join(tmp, "AppData", "LocalLow"),
		SavedGames:      filepath.Join(tmp, "Saved Games"),
		PublicDocuments: filepath.Join(tmp, "Public", "Documents"),
		ProgramData:     filepath.Join(tmp, "ProgramData"),
	}
	userData := filepath.Join(tmp, "LauncherUserData")

	// Case 1: Kirikiri game with UTF-16LE .cf savedatapath=$(personal)/Yuzusoft/Senren + savedata_chs inside installDir.
	krkrDir := filepath.Join(tmp, "Games", "[汉化] 千恋万花 v1.2")
	writeTestFile(t, filepath.Join(krkrDir, "data.xp3"), []byte("xp3"))
	writeTestFile(t, filepath.Join(krkrDir, "senren.cf"), encodeUTF16LEWithBOM("savedatapath=$(personal)/Yuzusoft/千恋＊万花\r\n"))
	cfgSaveDir := filepath.Join(env.Documents, "Yuzusoft", "千恋＊万花")
	writeTestFile(t, filepath.Join(cfgSaveDir, "data00.ksd"), []byte("ksd"))
	chsSaveDir := filepath.Join(krkrDir, "savedata_chs")
	writeTestFile(t, filepath.Join(chsSaveDir, "data01.kdt"), []byte("kdt"))
	// Empty dir with matching name must NOT be returned.
	if err := os.MkdirAll(filepath.Join(krkrDir, "savedata"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Launcher's own userData backup dir must never be returned even if title matches.
	writeTestFile(t, filepath.Join(userData, "千恋万花", "save", "slot.sav"), []byte("backup"))

	krkrGame := domain.Game{
		ID:            "g-krkr",
		Title:         "千恋万花",
		OriginalTitle: "千恋＊万花",
		Developer:     "Yuzusoft / ゆずソフト",
		InstallPath:   krkrDir,
	}
	krkrCands := DiscoverSavePathCandidates(krkrGame, krkrDir, userData, env)
	if len(krkrCands) < 2 {
		t.Fatalf("expected >= 2 kirikiri save candidates (config + savedata_chs), got %+v", krkrCands)
	}
	if krkrCands[0].Engine != "Kirikiri" {
		t.Fatalf("expected Engine=Kirikiri, got %+v", krkrCands[0])
	}
	if !strings.EqualFold(krkrCands[0].Path, cfgSaveDir) {
		t.Fatalf("expected config-driven save path %q ranked first, got %+v", cfgSaveDir, krkrCands)
	}
	var foundChs bool
	for _, c := range krkrCands {
		if strings.EqualFold(c.Path, chsSaveDir) {
			foundChs = true
			if !strings.HasPrefix(strings.ToUpper(c.PortablePath), "%GAME_DIR%") {
				t.Fatalf("expected portable %%GAME_DIR%% path for savedata_chs, got %q", c.PortablePath)
			}
		}
		if strings.EqualFold(c.Path, filepath.Join(krkrDir, "savedata")) {
			t.Fatalf("empty savedata folder without save files must not be suggested: %+v", c)
		}
		if strings.HasPrefix(strings.ToLower(c.Path), strings.ToLower(userData)) {
			t.Fatalf("userDataDir must never be suggested: %+v", c)
		}
	}
	if !foundChs {
		t.Fatalf("expected savedata_chs candidate in %+v", krkrCands)
	}

	// Case 2: Unity game saving under LocalLow/<Developer>/<OriginalTitle> + PublicDocuments fallback.
	unityDir := filepath.Join(tmp, "Games", "StarVN")
	writeTestFile(t, filepath.Join(unityDir, "UnityPlayer.dll"), []byte("dll"))
	localLowSave := filepath.Join(env.LocalLow, "StudioStar", "HoshiNoSora")
	writeTestFile(t, filepath.Join(localLowSave, "save01.sav"), []byte("save"))
	pubSave := filepath.Join(env.PublicDocuments, "StudioStar", "HoshiNoSora", "savedata")
	writeTestFile(t, filepath.Join(pubSave, "sys.dat"), []byte("sys"))

	unityGame := domain.Game{
		ID:            "g-unity",
		Title:         "星之空",
		OriginalTitle: "Hoshi no Sora",
		Developer:     "株式会社StudioStar",
		InstallPath:   unityDir,
	}
	unityCands := DiscoverSavePathCandidates(unityGame, unityDir, userData, env)
	var foundLocalLow, foundPublic bool
	for _, c := range unityCands {
		if c.Engine != "Unity" {
			t.Fatalf("expected Engine=Unity, got %+v", c)
		}
		if strings.EqualFold(c.Path, localLowSave) {
			foundLocalLow = true
			if !strings.HasPrefix(strings.ToUpper(c.PortablePath), "%LOCALLOW%") {
				t.Fatalf("expected %%LOCALLOW%% portable path, got %q", c.PortablePath)
			}
		}
		if strings.EqualFold(c.Path, pubSave) {
			foundPublic = true
			if !strings.HasPrefix(strings.ToUpper(c.PortablePath), "%PUBLIC_DOCUMENTS%") {
				t.Fatalf("expected %%PUBLIC_DOCUMENTS%% portable path, got %q", c.PortablePath)
			}
		}
	}
	if !foundLocalLow || !foundPublic {
		t.Fatalf("expected both LocalLow (%v) and PublicDocuments (%v) discovered, got %+v", foundLocalLow, foundPublic, unityCands)
	}

	// Case 3: Ren'Py game saving under %APPDATA%\RenPy\<Title>-<timestamp> with `persistent`.
	renpyDir := filepath.Join(tmp, "Games", "MoonTale")
	writeTestFile(t, filepath.Join(renpyDir, "game", "archive.rpa"), []byte("rpa"))
	renpySave := filepath.Join(env.AppData, "RenPy", "MoonTale-1712345678")
	writeTestFile(t, filepath.Join(renpySave, "persistent"), []byte("renpy"))
	renpyCands := DiscoverSavePathCandidates(domain.Game{ID: "g-renpy", Title: "MoonTale", InstallPath: renpyDir}, renpyDir, userData, env)
	if len(renpyCands) != 1 || !strings.EqualFold(renpyCands[0].Path, renpySave) || renpyCands[0].Engine != "Ren'Py" {
		t.Fatalf("expected Ren'Py persistent save dir discovered, got %+v", renpyCands)
	}
}
