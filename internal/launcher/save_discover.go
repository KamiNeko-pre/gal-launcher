package launcher

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"golang.org/x/text/unicode/norm"

	"gal-launcher-v2/internal/domain"
)

const (
	maxSaveConfigFileBytes = 256 * 1024
	maxSaveRootEntries     = 512
	maxSaveDirInspectItems = 128
)

var (
	bracketedNoiseRe = regexp.MustCompile(`[\[\(【（《][^\]\)】）》]{1,48}[\]\)】）》]`)
	versionSuffixRe  = regexp.MustCompile(`(?i)(?:^|[\s._-])v?\d+(?:\.\d+){1,3}(?:[\s._-]|$)`)
	renpyTimestampRe = regexp.MustCompile(`-\d{6,}$`)
	saveDataNameRe   = regexp.MustCompile(`(?i)(?:^|[_.\-\s])(save|savedata|sys|system|global|gloval|config|flag|slot|qsave|asave|quick|auto|thumb|kidoku|seen|read|env|profile|data\d{1,3}|sav\d{1,3})`)
	genericExeStemRe = regexp.MustCompile(`(?i)^(?:game|start|launch|launcher|play|run|main|setup|app|client|bin|win32|win64|bgi|ethornell|siglusengine|reallive|krkr|kirikiri|nw|cs2|advhd|yuris|eagls|majiro|qlie|pal|softpal|engine|unityplayer)$`)
)

// strongSaveExts are file extensions specifically associated with visual novel / game saves.
var strongSaveExts = map[string]struct{}{
	".sav":      {},
	".save":     {},
	".sav2":     {},
	".savefile": {},
	".savegame": {},
	".ksd":      {}, // Kirikiri / KAG
	".kdt":      {}, // Kirikiri / KAG
	".asd":      {}, // AliceSoft
	".ysv":      {}, // YU-RIS
	".bgi":      {}, // BGI / Ethornell
	".cs2":      {}, // CatSystem2
	".ns2":      {}, // NScripter
	".nsc":      {}, // NScripter
	".lsv":      {}, // LiveMaker
	".rpgsave":  {}, // RPG Maker MV
	".rmmzsave": {}, // RPG Maker MZ
	".lsd":      {}, // RPG Maker 2000/2003
	".rxdata":   {}, // RPG Maker XP
	".rvdata":   {}, // RPG Maker VX
	".rvdata2":  {}, // RPG Maker VX Ace
	".sdata":    {},
	".svd":      {},
	".gsv":      {},
	".qsv":      {},
	".gdat":     {},
	".sdat":     {},
	".slg":      {},
	".slot":     {},
}

// secondarySaveExts are accepted inside explicitly save-named directories when paired with non-doc filenames.
var secondarySaveExts = map[string]struct{}{
	".dat":    {},
	".bin":    {},
	".json":   {},
	".ini":    {},
	".cfg":    {},
	".xml":    {},
	".db":     {},
	".sqlite": {},
	".bmp":    {},
	".png":    {},
	".jpg":    {},
	".jpeg":   {},
}

var exactSaveFileNames = map[string]struct{}{
	"persistent":   {}, // Ren'Py
	"global.sav":   {},
	"gloval.sav":   {}, // NScripter classic typo
	"savedata.dat": {},
	"savedata.bin": {},
	"system.dat":   {},
	"sys.dat":      {},
	"sysdata.dat":  {},
	"save.dat":     {},
	"config.dat":   {},
	"flag.dat":     {},
	"kidoku.dat":   {},
	"read.dat":     {},
}

var saveDirExactNames = map[string]struct{}{
	"save":      {},
	"saves":     {},
	"savedata":  {},
	"savedatas": {},
	"save_data": {},
	"save-data": {},
	"savegame":  {},
	"savegames": {},
	"sav":       {},
	"userdata":  {},
	"user_data": {},
	"profile":   {},
	"profiles":  {},
	"record":    {},
	"records":   {},
}

var systemRootSkipNames = map[string]struct{}{
	"microsoft":               {},
	"windows":                 {},
	"windowsapps":             {},
	"google":                  {},
	"mozilla":                 {},
	"adobe":                   {},
	"nvidia":                  {},
	"intel":                   {},
	"amd":                     {},
	"packages":                {},
	"temp":                    {},
	"cache":                   {},
	"caches":                  {},
	"crashdumps":              {},
	"discord":                 {},
	"steam":                   {},
	"valve":                   {},
	"epic":                    {},
	"epicgameslauncher":       {},
	"wails":                   {},
	"gal-launcher-v2":         {},
	"gal-launcher":            {},
	"npm":                     {},
	"npm-cache":               {},
	"pip":                     {},
	"go-build":                {},
	"code":                    {},
	"vscode":                  {},
	"jetbrains":               {},
	"cursor":                  {},
	"tencent":                 {},
	"wechat":                  {},
	"qq":                      {},
	"1password":               {},
	"programs":                {},
	"d3dscache":               {},
	"elevateddiagnostics":     {},
	"fontcache":               {},
	"iconcache":               {},
	"my music":                {},
	"my pictures":             {},
	"my videos":               {},
	"desktop":                 {},
	"downloads":               {},
	"public":                  {},
	"package cache":           {},
	"common files":            {},
	"windows defender":        {},
	"windows nt":              {},
	"usoShared":               {},
	"usoshared":               {},
	"usoprivate":              {},
	"regid.1991-06.com.microsoft": {},
}

// DiscoverSavePathCandidates discovers likely Galgame / visual novel save directories
// across engine config files, the game install directory, and all standard Windows save roots.
// Only existing non-symlink directories containing verified save-file evidence are returned.
func DiscoverSavePathCandidates(game domain.Game, installDir, userDataDir string, env *PortablePathEnv) []domain.SavePathCandidate {
	resolvedEnv := resolvePortableEnv(env)
	installDir = cleanAbsDir(installDir)
	userDataDir = cleanAbsDir(userDataDir)

	engine := ""
	if installDir != "" {
		engine = detectGalgameEngine(installDir)
	}

	collector := newSaveCandidateCollector(installDir, userDataDir, engine, resolvedEnv)

	// 1. Parse explicit save-path directives from game engine config files (.cf / .ini / .cfg).
	if installDir != "" {
		for _, cfgCand := range parseConfigSavePaths(installDir, resolvedEnv) {
			collector.probe(cfgCand.dir, cfgCand.reason, 0.98, true)
		}
	}

	// 2. Shallow scan inside the game's install directory (depth <= 2) for dedicated save subdirectories.
	if installDir != "" {
		probeInstallDirSaves(collector, installDir)
	}

	// 3. Multi-root Windows save discovery using title, originalTitle, localized titles, aliases, folder name, exe stem, and developer.
	titleTokens := buildGameIdentityTokens(game, installDir)
	devTokens := buildDeveloperTokens(game.Developer)
	if len(titleTokens) > 0 || len(devTokens) > 0 {
		probeSystemSaveRoots(collector, resolvedEnv, engine, titleTokens, devTokens)
	}

	return collector.results()
}

type scoredSaveCandidate struct {
	cand  domain.SavePathCandidate
	score float64
}

type saveCandidateCollector struct {
	installDir  string
	userDataDir string
	engine      string
	env         PortablePathEnv
	byKey       map[string]scoredSaveCandidate
}

func newSaveCandidateCollector(installDir, userDataDir, engine string, env PortablePathEnv) *saveCandidateCollector {
	return &saveCandidateCollector{
		installDir:  installDir,
		userDataDir: userDataDir,
		engine:      engine,
		env:         env,
		byKey:       make(map[string]scoredSaveCandidate),
	}
}

func confidenceBand(score float64) string {
	switch {
	case score >= 0.88:
		return "high"
	case score >= 0.78:
		return "medium"
	default:
		return "low"
	}
}

func (c *saveCandidateCollector) isExcluded(absDir string) bool {
	if absDir == "" {
		return true
	}
	lowerDir := strings.ToLower(absDir)
	// Never recommend the game's entire install directory root (risk of backing up gigabytes of assets).
	if c.installDir != "" && lowerDir == strings.ToLower(c.installDir) {
		return true
	}
	// Never recommend paths inside the launcher's own userDataDir.
	if c.userDataDir != "" {
		lowerUD := strings.ToLower(c.userDataDir)
		sep := strings.ToLower(string(filepath.Separator))
		if lowerDir == lowerUD || strings.HasPrefix(lowerDir, lowerUD+sep) {
			return true
		}
	}
	return false
}

func (c *saveCandidateCollector) probe(rawDir, reason string, confidence float64, explicitSaveName bool) bool {
	absDir := cleanAbsDir(rawDir)
	if c.isExcluded(absDir) {
		return false
	}
	st, err := os.Lstat(absDir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return false
	}
	isSaveNamed := explicitSaveName || isSaveDirName(filepath.Base(absDir))
	fileCount, latestMod, ok := inspectSaveDirectory(absDir, isSaveNamed)
	if !ok {
		return false
	}
	key := strings.ToLower(absDir)
	portable := FoldPortableSavePath(absDir, c.installDir, &c.env)
	if portable == "" {
		portable = absDir
	}
	latestISO := ""
	if !latestMod.IsZero() {
		latestISO = latestMod.UTC().Format(time.RFC3339)
	}
	cand := domain.SavePathCandidate{
		Path:             absDir,
		PortablePath:     portable,
		Engine:           c.engine,
		Reason:           reason,
		FileCount:        fileCount,
		LatestModifiedAt: latestISO,
		Confidence:       confidenceBand(confidence),
	}
	if prev, exists := c.byKey[key]; exists {
		if confidence > prev.score || (confidence == prev.score && cand.FileCount > prev.cand.FileCount) {
			c.byKey[key] = scoredSaveCandidate{cand: cand, score: confidence}
		}
		return true
	}
	c.byKey[key] = scoredSaveCandidate{cand: cand, score: confidence}
	return true
}

func (c *saveCandidateCollector) results() []domain.SavePathCandidate {
	scored := make([]scoredSaveCandidate, 0, len(c.byKey))
	for _, item := range c.byKey {
		scored = append(scored, item)
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].cand.LatestModifiedAt != scored[j].cand.LatestModifiedAt {
			return scored[i].cand.LatestModifiedAt > scored[j].cand.LatestModifiedAt
		}
		if scored[i].cand.FileCount != scored[j].cand.FileCount {
			return scored[i].cand.FileCount > scored[j].cand.FileCount
		}
		return strings.ToLower(scored[i].cand.Path) < strings.ToLower(scored[j].cand.Path)
	})
	out := make([]domain.SavePathCandidate, 0, len(scored))
	for _, item := range scored {
		out = append(out, item.cand)
	}
	return out
}

func cleanAbsDir(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return ""
	}
	cleaned := filepath.Clean(abs)
	// Reject bare filesystem roots like C:\ or /
	if filepath.Dir(cleaned) == cleaned {
		return ""
	}
	return cleaned
}

func isSaveDirName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	if _, ok := saveDirExactNames[lower]; ok {
		return true
	}
	if strings.HasPrefix(lower, "savedata") || strings.HasPrefix(lower, "save_") || strings.HasPrefix(lower, "save-") {
		return true
	}
	if strings.HasSuffix(lower, "_save") || strings.HasSuffix(lower, "_saves") || strings.HasSuffix(lower, "_savedata") {
		return true
	}
	if strings.Contains(lower, "存档") {
		return true
	}
	return false
}

// detectGalgameEngine inspects top-level markers in installDir to identify common VN/Galgame engines.
func detectGalgameEngine(installDir string) string {
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return ""
	}
	var (
		hasXP3         bool
		hasKRKR        bool
		hasBGI         bool
		hasArc         bool
		hasSiglus      bool
		hasRealLive    bool
		hasPFS         bool
		hasCS2         bool
		hasINT         bool
		hasYPF         bool
		hasPalDLL      bool
		hasMajiro      bool
		hasAlice       bool
		hasQLIE        bool
		hasRGSS        bool
		hasUnityDLL    bool
		hasUnityData   bool
		hasUnreal      bool
		hasLiveMaker   bool
		hasPackageJSON bool
		hasNW          bool
		hasTyrano      bool
		hasNScripter   bool
		hasAdvHD       bool
		hasEAGLS       bool
		hasGameDir     bool
		hasRenpyDir    bool
		hasWWWDir      bool
		hasDataDir     bool
	)
	for _, entry := range entries {
		name := entry.Name()
		lower := strings.ToLower(name)
		ext := strings.ToLower(filepath.Ext(name))
		if entry.IsDir() {
			switch {
			case lower == "renpy":
				hasRenpyDir = true
			case lower == "game":
				hasGameDir = true
			case lower == "www":
				hasWWWDir = true
			case lower == "data":
				hasDataDir = true
			case lower == "tyrano":
				hasTyrano = true
			case lower == "engine":
				hasUnreal = true
			case strings.HasSuffix(lower, "_data"):
				hasUnityData = true
			}
			continue
		}
		switch ext {
		case ".xp3":
			hasXP3 = true
		case ".arc":
			hasArc = true
		case ".pfs":
			hasPFS = true
		case ".int":
			hasINT = true
		case ".ypf":
			hasYPF = true
		case ".mjo", ".mja", ".mjb":
			hasMajiro = true
		case ".ain", ".ald":
			hasAlice = true
		case ".pack":
			hasQLIE = true
		case ".rgssad", ".rgss2a", ".rgss3a":
			hasRGSS = true
		case ".lpm", ".lsb":
			hasLiveMaker = true
		case ".nsa", ".sar":
			hasNScripter = true
		}
		switch {
		case strings.Contains(lower, "krkr") || strings.Contains(lower, "kirikiri"):
			hasKRKR = true
		case lower == "bgi.exe" || lower == "bgi.gdb" || lower == "sysprg.arc" || strings.Contains(lower, "ethornell"):
			hasBGI = true
		case lower == "siglusengine.exe" || lower == "gameexe.dat" || lower == "scene.pck":
			hasSiglus = true
		case lower == "reallive.exe" || lower == "seen.txt" || lower == "gameexe.ini":
			hasRealLive = true
		case lower == "cs2.exe" || strings.HasPrefix(lower, "catsystem"):
			hasCS2 = true
		case lower == "pal.dll" || strings.Contains(lower, "softpal"):
			hasPalDLL = true
		case lower == "system40.ini" || lower == "sys42ini.json":
			hasAlice = true
		case lower == "unityplayer.dll":
			hasUnityDLL = true
		case strings.Contains(lower, "-win64-shipping.exe") || strings.Contains(lower, "-win32-shipping.exe"):
			hasUnreal = true
		case lower == "package.json":
			hasPackageJSON = true
		case lower == "nw.exe" || lower == "nw.dll":
			hasNW = true
		case lower == "nscript.dat" || lower == "0.txt":
			hasNScripter = true
		case lower == "rio.arc" || lower == "advhd.exe":
			hasAdvHD = true
		case lower == "eagls.exe" || lower == "cgpack.pak":
			hasEAGLS = true
		}
	}
	if hasRenpyDir {
		return "Ren'Py"
	}
	if hasGameDir {
		if sub, err := os.ReadDir(filepath.Join(installDir, "game")); err == nil {
			for _, e := range sub {
				ext := strings.ToLower(filepath.Ext(e.Name()))
				if ext == ".rpa" || ext == ".rpyc" || ext == ".rpy" {
					return "Ren'Py"
				}
			}
		}
	}
	if hasWWWDir {
		if _, err := os.Stat(filepath.Join(installDir, "www", "data", "System.json")); err == nil {
			return "RPG Maker MV/MZ"
		}
	}
	if hasDataDir {
		if _, err := os.Stat(filepath.Join(installDir, "data", "System.json")); err == nil {
			return "RPG Maker MV/MZ"
		}
	}
	switch {
	case hasXP3 || hasKRKR:
		return "Kirikiri"
	case hasBGI:
		return "BGI / Ethornell"
	case hasSiglus:
		return "SiglusEngine"
	case hasRealLive:
		return "RealLive"
	case hasPFS:
		return "Artemis"
	case hasCS2 || hasINT:
		return "CatSystem2"
	case hasYPF:
		return "YU-RIS"
	case hasPalDLL:
		return "Softpal"
	case hasMajiro:
		return "Majiro"
	case hasAlice:
		return "AliceSoft"
	case hasAdvHD:
		return "AdvHD"
	case hasEAGLS:
		return "EAGLS"
	case hasLiveMaker:
		return "LiveMaker"
	case hasNScripter:
		return "NScripter"
	case hasQLIE:
		return "QLIE"
	case hasRGSS:
		return "RPG Maker"
	case hasUnityDLL || hasUnityData:
		return "Unity"
	case hasUnreal:
		return "Unreal"
	case hasTyrano || (hasPackageJSON && hasNW):
		return "Tyrano / NW.js"
	case hasArc:
		return "BGI / Adv"
	default:
		return ""
	}
}

type configSaveCandidate struct {
	dir    string
	reason string
}

// parseConfigSavePaths reads small plain-text engine config files (.cf / .ini / .cfg) in installDir
// to locate explicit savedatapath / savedir / #REGNAME directives.
func parseConfigSavePaths(installDir string, env PortablePathEnv) []configSaveCandidate {
	var out []configSaveCandidate
	seen := make(map[string]struct{})
	add := func(dir, reason string) {
		abs := cleanAbsDir(dir)
		if abs == "" {
			return
		}
		key := strings.ToLower(abs)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		out = append(out, configSaveCandidate{dir: abs, reason: reason})
	}

	probeDirs := []string{installDir}
	for _, sub := range []string{"system", "data", "savedata"} {
		candidate := filepath.Join(installDir, sub)
		if st, err := os.Lstat(candidate); err == nil && st.IsDir() && st.Mode()&os.ModeSymlink == 0 {
			probeDirs = append(probeDirs, candidate)
		}
	}

	for _, dir := range probeDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".cf" && ext != ".ini" && ext != ".cfg" {
				continue
			}
			info, err := e.Info()
			if err != nil || info.Size() <= 0 || info.Size() > maxSaveConfigFileBytes {
				continue
			}
			fullPath := filepath.Join(dir, e.Name())
			raw, err := os.ReadFile(fullPath)
			if err != nil {
				continue
			}
			text := decodeConfigText(raw)
			for _, line := range strings.Split(text, "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "//") {
					continue
				}
				// RealLive / Siglus Gameexe.ini: #REGNAME="Company\Title"
				if strings.HasPrefix(strings.ToUpper(trimmed), "#REGNAME") {
					if idx := strings.Index(trimmed, "="); idx >= 0 {
						val := cleanConfigValue(trimmed[idx+1:])
						if val != "" {
							rel := filepath.FromSlash(strings.ReplaceAll(val, `\`, "/"))
							if filepath.IsLocal(rel) {
								if env.Documents != "" {
									add(filepath.Join(env.Documents, rel), "引擎配置 #REGNAME ("+e.Name()+")")
									add(filepath.Join(env.Documents, rel, "savedata"), "引擎配置 #REGNAME ("+e.Name()+")")
								}
								if env.SavedGames != "" {
									add(filepath.Join(env.SavedGames, rel), "引擎配置 #REGNAME ("+e.Name()+")")
									add(filepath.Join(env.SavedGames, rel, "savedata"), "引擎配置 #REGNAME ("+e.Name()+")")
								}
							}
						}
					}
					continue
				}
				eq := strings.Index(trimmed, "=")
				if eq <= 0 {
					continue
				}
				key := strings.ToLower(strings.TrimSpace(trimmed[:eq]))
				switch key {
				case "savedatapath", "savedir", "savepath", "savefolder", "savedata", "save_dir", "save_path", "datapath":
					val := cleanConfigValue(trimmed[eq+1:])
					if val == "" {
						continue
					}
					resolved := expandEngineConfigPath(val, installDir, env)
					if resolved != "" {
						add(resolved, "引擎配置文件 ("+e.Name()+")")
					}
				}
			}
		}
	}
	return out
}

func decodeConfigText(raw []byte) string {
	// UTF-16LE with BOM (very common in Kirikiri .cf files on Windows).
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		body := raw[2:]
		n := len(body) / 2
		u16 := make([]uint16, n)
		for i := 0; i < n; i++ {
			u16[i] = binary.LittleEndian.Uint16(body[i*2 : i*2+2])
		}
		return string(utf16.Decode(u16))
	}
	// UTF-16BE with BOM.
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		body := raw[2:]
		n := len(body) / 2
		u16 := make([]uint16, n)
		for i := 0; i < n; i++ {
			u16[i] = binary.BigEndian.Uint16(body[i*2 : i*2+2])
		}
		return string(utf16.Decode(u16))
	}
	// Strip UTF-8 BOM if present.
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	return string(raw)
}

func cleanConfigValue(raw string) string {
	val := strings.TrimSpace(raw)
	if idx := strings.Index(val, ";"); idx >= 0 && !strings.HasPrefix(val, `"`) {
		val = strings.TrimSpace(val[:idx])
	}
	val = strings.Trim(val, `"'`)
	return strings.TrimSpace(val)
}

func expandEngineConfigPath(raw, installDir string, env PortablePathEnv) string {
	if raw == "" {
		return ""
	}
	replacements := []struct {
		token string
		value string
	}{
		{"$(personal)", env.Documents},
		{"$(mydocuments)", env.Documents},
		{"$(documents)", env.Documents},
		{"%documents%", env.Documents},
		{"$(appdata)", env.AppData},
		{"%appdata%", env.AppData},
		{"$(localappdata)", env.LocalAppData},
		{"%localappdata%", env.LocalAppData},
		{"$(locallow)", env.LocalLow},
		{"$(savedgames)", env.SavedGames},
		{"$(publicdocuments)", env.PublicDocuments},
		{"$(commondocuments)", env.PublicDocuments},
		{"$(programdata)", env.ProgramData},
		{"$(exepath)", installDir},
		{"$(datapath)", installDir},
		{"$(gamepath)", installDir},
		{"$(appdir)", installDir},
	}
	expanded := raw
	lower := strings.ToLower(expanded)
	for _, r := range replacements {
		if strings.Contains(lower, r.token) {
			if strings.TrimSpace(r.value) == "" {
				return ""
			}
			idx := strings.Index(lower, r.token)
			expanded = expanded[:idx] + r.value + expanded[idx+len(r.token):]
			lower = strings.ToLower(expanded)
		}
	}
	// Reject unresolved template variables.
	if strings.Contains(expanded, "$(") || strings.Contains(expanded, "%") {
		return ""
	}
	expanded = filepath.FromSlash(strings.ReplaceAll(expanded, `\`, "/"))
	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(installDir, expanded)
	}
	return filepath.Clean(expanded)
}

func probeInstallDirSaves(collector *saveCandidateCollector, installDir string) {
	// Well-known relative paths inside installDir.
	knownRel := []string{
		"save", "saves", "savedata", "save_data", "savedatas", "savegame", "savegames", "sav",
		"userdata", "UserData", "UserData/save", "profile", "profiles", "record", "records",
		"www/save", "game/saves", "data/save", "data/savedata", "data/saves",
		"Saved/SaveGames", "system/savedata", "system/save",
	}
	for _, rel := range knownRel {
		collector.probe(filepath.Join(installDir, filepath.FromSlash(rel)), "游戏安装目录内存档文件夹", 0.94, true)
	}

	// Also scan depth 1 and depth 2 subdirectories matching save-like naming (e.g. savedata_chs, savedata_jp, Foo/Saved/SaveGames).
	topEntries, err := os.ReadDir(installDir)
	if err != nil {
		return
	}
	for _, e := range topEntries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		subPath := filepath.Join(installDir, name)
		if isSaveDirName(name) {
			collector.probe(subPath, "游戏安装目录内存档文件夹", 0.94, true)
			continue
		}
		// Depth 2 check (skip obviously huge asset dirs).
		if shouldSkipSaveSubtree(name) {
			continue
		}
		subEntries, err := os.ReadDir(subPath)
		if err != nil {
			continue
		}
		for _, se := range subEntries {
			if !se.IsDir() {
				continue
			}
			if isSaveDirName(se.Name()) {
				collector.probe(filepath.Join(subPath, se.Name()), "游戏安装目录子文件夹", 0.92, true)
			} else if strings.EqualFold(se.Name(), "Saved") {
				collector.probe(filepath.Join(subPath, se.Name(), "SaveGames"), "Unreal 存档目录", 0.92, true)
			}
		}
	}
}

func shouldSkipSaveSubtree(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "voice", "bgm", "se", "audio", "sound", "movie", "movies", "video", "cg", "img", "images",
		"ost", "soundtrack", "wallpapers", "node_modules", ".git", "_commonredist", "redist",
		"directx", "vcredist", "monobleedingedge", "swiftshader", "locales":
		return true
	default:
		return false
	}
}

type systemSaveRoot struct {
	dir     string
	label   string
	isRenPy bool
}

func probeSystemSaveRoots(collector *saveCandidateCollector, env PortablePathEnv, engine string, titleTokens, devTokens []string) {
	roots := make([]systemSaveRoot, 0, 9)
	seenRoot := make(map[string]struct{})
	addRoot := func(dir, label string, isRenPy bool) {
		abs := cleanAbsDir(dir)
		if abs == "" {
			return
		}
		key := strings.ToLower(abs)
		if _, dup := seenRoot[key]; dup {
			return
		}
		seenRoot[key] = struct{}{}
		roots = append(roots, systemSaveRoot{dir: abs, label: label, isRenPy: isRenPy})
	}

	if env.Documents != "" {
		addRoot(env.Documents, "我的文档", false)
		addRoot(filepath.Join(env.Documents, "My Games"), "我的文档\\My Games", false)
	}
	if env.SavedGames != "" {
		addRoot(env.SavedGames, "保存的游戏", false)
	}
	if env.AppData != "" {
		addRoot(env.AppData, "AppData\\Roaming", false)
		if engine == "Ren'Py" || engine == "" {
			addRoot(filepath.Join(env.AppData, "RenPy"), "AppData\\Roaming\\RenPy", true)
		}
	}
	if env.LocalAppData != "" {
		addRoot(env.LocalAppData, "AppData\\Local", false)
	}
	if env.LocalLow != "" {
		addRoot(env.LocalLow, "AppData\\LocalLow", false)
	}
	if env.PublicDocuments != "" {
		addRoot(env.PublicDocuments, "公用文档", false)
	}
	if env.ProgramData != "" {
		addRoot(env.ProgramData, "ProgramData", false)
	}

	for _, root := range roots {
		entries := readDirBounded(root.dir, maxSaveRootEntries)
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			entryName := entry.Name()
			if _, skip := systemRootSkipNames[strings.ToLower(entryName)]; skip {
				continue
			}
			entryPath := filepath.Join(root.dir, entryName)
			normalizedName := normalizeMatchToken(entryName)
			if root.isRenPy {
				normalizedName = normalizeMatchToken(renpyTimestampRe.ReplaceAllString(entryName, ""))
			}
			if normalizedName == "" {
				continue
			}

			// Case A: Directory matches game title directly.
			if matchKind := matchIdentityTokens(normalizedName, titleTokens); matchKind != matchNone {
				baseConf := 0.82
				reason := root.label + "（匹配标题）"
				if matchKind == matchExact {
					baseConf = 0.86
				} else {
					baseConf = 0.74
					reason = root.label + "（模糊匹配标题）"
				}
				probeCandidateDirAndSaveSubdirs(collector, entryPath, reason, baseConf)
			}

			// Case B: Directory matches developer / publisher name -> inspect child title folders.
			if len(devTokens) > 0 && matchIdentityTokens(normalizedName, devTokens) != matchNone {
				devChildren := readDirBounded(entryPath, maxSaveRootEntries)
				for _, child := range devChildren {
					if !child.IsDir() {
						continue
					}
					childPath := filepath.Join(entryPath, child.Name())
					childNorm := normalizeMatchToken(child.Name())
					if childNorm == "" {
						continue
					}
					if m := matchIdentityTokens(childNorm, titleTokens); m != matchNone {
						baseConf := 0.88
						if m == matchExact {
							baseConf = 0.92
						}
						probeCandidateDirAndSaveSubdirs(collector, childPath, root.label+"（匹配会社与作品）", baseConf)
					}
				}
			}
		}
	}
}

func probeCandidateDirAndSaveSubdirs(collector *saveCandidateCollector, dir, reason string, baseConf float64) {
	// Prefer explicit save subdirs inside a matched game directory when they exist and contain saves.
	foundSubdir := false
	entries := readDirBounded(dir, 64)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		if isSaveDirName(e.Name()) {
			if collector.probe(sub, reason, minFloat(0.95, baseConf+0.03), true) {
				foundSubdir = true
			}
		} else if strings.EqualFold(e.Name(), "Saved") {
			if collector.probe(filepath.Join(sub, "SaveGames"), reason, minFloat(0.95, baseConf+0.03), true) {
				foundSubdir = true
			}
		}
	}
	// Also probe the matched directory itself (many Kirikiri/BGI/Unity/Ren'Py games store saves directly under <Root>/<Title>).
	if !foundSubdir {
		collector.probe(dir, reason, baseConf, false)
	} else {
		// If direct files also exist alongside a save subdir, only keep the subdir unless the root has strong save files.
		if count, _, ok := inspectSaveDirectoryDirect(dir, false); ok && count > 0 {
			collector.probe(dir, reason, baseConf-0.04, false)
		}
	}
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func readDirBounded(dir string, limit int) []os.DirEntry {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	entries, _ := f.ReadDir(limit)
	return entries
}

// inspectSaveDirectory validates that dir contains genuine save-file evidence.
// Checks direct files and one level of slot subdirectories if explicitSaveName is true.
func inspectSaveDirectory(dir string, isSaveNamed bool) (int, time.Time, bool) {
	count, latest, ok := inspectSaveDirectoryDirect(dir, isSaveNamed)
	if ok {
		return count, latest, true
	}
	if !isSaveNamed {
		return 0, time.Time{}, false
	}
	// One-level slot subdir support (e.g. savedata/000/data.sav or savedata/slot1/*.dat).
	entries := readDirBounded(dir, 32)
	totalCount := 0
	var maxMod time.Time
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		subCount, subLatest, subOK := inspectSaveDirectoryDirect(filepath.Join(dir, e.Name()), true)
		if subOK {
			totalCount += subCount
			if subLatest.After(maxMod) {
				maxMod = subLatest
			}
		}
	}
	return totalCount, maxMod, totalCount > 0
}

func inspectSaveDirectoryDirect(dir string, isSaveNamed bool) (int, time.Time, bool) {
	entries := readDirBounded(dir, maxSaveDirInspectItems)
	if len(entries) == 0 {
		return 0, time.Time{}, false
	}
	strongHits := 0
	secondaryHits := 0
	var latestMod time.Time
	recordMod := func(e os.DirEntry) {
		if info, err := e.Info(); err == nil && info.ModTime().After(latestMod) {
			latestMod = info.ModTime()
		}
	}

	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		name := e.Name()
		lower := strings.ToLower(name)
		if isIgnoredNonSaveFile(lower) {
			continue
		}
		ext := strings.ToLower(filepath.Ext(lower))

		if _, ok := strongSaveExts[ext]; ok {
			strongHits++
			recordMod(e)
			continue
		}
		if _, ok := exactSaveFileNames[lower]; ok {
			strongHits++
			recordMod(e)
			continue
		}
		if ext == ".dat" && (isSaveNamed || saveDataNameRe.MatchString(lower)) {
			strongHits++
			recordMod(e)
			continue
		}
		if isSaveNamed {
			if _, ok := secondarySaveExts[ext]; ok {
				secondaryHits++
				recordMod(e)
				continue
			}
			// Extensionless numbered save files (e.g. "save01", "slot00", "0001") inside a save dir.
			if ext == "" && saveDataNameRe.MatchString(lower) {
				strongHits++
				recordMod(e)
			}
		}
	}

	if strongHits > 0 {
		return strongHits + secondaryHits, latestMod, true
	}
	if isSaveNamed && secondaryHits > 0 {
		return secondaryHits, latestMod, true
	}
	return 0, time.Time{}, false
}

func isIgnoredNonSaveFile(lower string) bool {
	switch lower {
	case "desktop.ini", "thumbs.db", ".ds_store", "readme.txt", "readme.md", "license.txt", "changelog.txt", "placeholder.txt", ".gitkeep":
		return true
	}
	ext := strings.ToLower(filepath.Ext(lower))
	switch ext {
	case ".exe", ".dll", ".bat", ".cmd", ".lnk", ".url", ".iso", ".mdf", ".mds", ".zip", ".rar", ".7z", ".pdf", ".chm", ".html", ".htm":
		return true
	}
	return false
}

type tokenMatchKind int

const (
	matchNone tokenMatchKind = iota
	matchFuzzy
	matchExact
)

func matchIdentityTokens(normalizedDir string, tokens []string) tokenMatchKind {
	if normalizedDir == "" || len(tokens) == 0 {
		return matchNone
	}
	best := matchNone
	dirRunes := len([]rune(normalizedDir))
	for _, tk := range tokens {
		if tk == "" {
			continue
		}
		if normalizedDir == tk {
			return matchExact
		}
		tkRunes := len([]rune(tk))
		minLen := 4
		if hasCJK(tk) {
			minLen = 3
		}
		if tkRunes < minLen || dirRunes < minLen {
			continue
		}
		if strings.Contains(normalizedDir, tk) && float64(tkRunes)/float64(dirRunes) >= 0.55 {
			best = matchFuzzy
		} else if strings.Contains(tk, normalizedDir) && float64(dirRunes)/float64(tkRunes) >= 0.65 {
			best = matchFuzzy
		}
	}
	return best
}

func buildGameIdentityTokens(game domain.Game, installDir string) []string {
	var raw []string
	raw = append(raw, game.Title, game.OriginalTitle)
	if game.LocalizedTitles != nil {
		raw = append(raw, game.LocalizedTitles.Zh, game.LocalizedTitles.Ja, game.LocalizedTitles.En)
	}
	for _, alias := range game.TitleAliases {
		if strings.TrimSpace(alias.Title) != "" {
			raw = append(raw, alias.Title)
		}
	}
	if installDir != "" {
		raw = append(raw, filepath.Base(installDir))
	}
	if game.ExecutablePath != "" {
		stem := strings.TrimSuffix(filepath.Base(game.ExecutablePath), filepath.Ext(game.ExecutablePath))
		if stem != "" && !genericExeStemRe.MatchString(stem) {
			raw = append(raw, stem)
		}
	}

	seen := make(map[string]struct{}, len(raw)*2)
	out := make([]string, 0, len(raw)*2)
	add := func(s string) {
		tk := normalizeMatchToken(s)
		if tk == "" {
			return
		}
		minLen := 3
		if hasCJK(tk) {
			minLen = 2
		}
		if len([]rune(tk)) < minLen {
			return
		}
		if _, dup := seen[tk]; dup {
			return
		}
		seen[tk] = struct{}{}
		out = append(out, tk)
	}

	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		add(trimmed)
		// Strip release-group brackets and version numbers like "[汉化组] 作品名 v1.02".
		cleaned := bracketedNoiseRe.ReplaceAllString(trimmed, " ")
		cleaned = versionSuffixRe.ReplaceAllString(cleaned, " ")
		cleaned = strings.TrimSpace(cleaned)
		if cleaned != "" && cleaned != trimmed {
			add(cleaned)
		}
	}
	return out
}

func buildDeveloperTokens(developer string) []string {
	trimmed := strings.TrimSpace(developer)
	if trimmed == "" {
		return nil
	}
	parts := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == '/' || r == ',' || r == '、' || r == '・' || r == '|'
	})
	seen := make(map[string]struct{})
	out := make([]string, 0, len(parts)*2)
	add := func(s string) {
		tk := normalizeMatchToken(s)
		if tk == "" {
			return
		}
		minLen := 3
		if hasCJK(tk) {
			minLen = 2
		}
		if len([]rune(tk)) < minLen {
			return
		}
		if _, dup := seen[tk]; dup {
			return
		}
		seen[tk] = struct{}{}
		out = append(out, tk)
	}
	add(trimmed)
	for _, p := range parts {
		add(p)
		stripped := strings.NewReplacer(
			"株式会社", "",
			"有限会社", "",
			"合同会社", "",
			"Co., Ltd.", "",
			"Inc.", "",
			"LLC", "",
		).Replace(p)
		add(stripped)
	}
	return out
}

func normalizeMatchToken(s string) string {
	nfkc := norm.NFKC.String(strings.TrimSpace(s))
	var b strings.Builder
	b.Grow(len(nfkc))
	for _, r := range strings.ToLower(nfkc) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) {
			return true
		}
	}
	return false
}
