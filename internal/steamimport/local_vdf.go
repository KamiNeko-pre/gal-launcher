package steamimport

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/launcher"

	"github.com/andygrunwald/vdf"
)

const steamworksCommonRedistAppID = 228980

var ignoredExeNames = map[string]bool{
	"unins000.exe":            true,
	"uninstall.exe":           true,
	"unitycrashhandler.exe":   true,
	"unitycrashhandler64.exe": true,
	"ue4prereqsetup_x64.exe":  true,
	"dxsetup.exe":             true,
	"vcredist_x64.exe":        true,
	"vcredist_x86.exe":        true,
	"crashreporter.exe":       true,
}

type localPlayStats struct {
	HasPlaytime     bool
	PlaytimeMinutes int64
	LastPlayedUnix  int64
}

// ScanLocalSteam parses libraryfolders.vdf, appmanifest_*.acf, and userdata/*/config/localconfig.vdf.
func ScanLocalSteam(steamPath string) (domain.SteamScanResult, error) {
	return ScanLocalSteamAccount(steamPath, "")
}

func ScanLocalSteamAccount(steamPath, accountID string) (domain.SteamScanResult, error) {
	trimmed := strings.TrimSpace(steamPath)
	if trimmed == "" {
		return domain.SteamScanResult{
			Source:   "local",
			Games:    []domain.SteamGameCandidate{},
			Warnings: []string{"未在系统注册表检测到 Steam 安装目录"},
		}, nil
	}
	root := filepath.Clean(trimmed)
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return domain.SteamScanResult{
			SteamPath: root,
			Source:    "local",
			Games:     []domain.SteamGameCandidate{},
			Warnings:  []string{"Steam 目录不存在或不可访问: " + root},
		}, nil
	}

	var warnings []string
	accounts := localAccounts(root)
	selected := ""
	if accountID == "" && len(accounts) == 1 {
		selected = accounts[0].ID
	} else if accountID != "" && accountID != "install-only" {
		for _, a := range accounts {
			if a.ID == accountID {
				selected = a.ID
				break
			}
		}
		if selected == "" {
			return domain.SteamScanResult{}, fmt.Errorf("所选 Steam 账号不在本机，请重新扫描")
		}
	} else if accountID == "" && len(accounts) > 1 {
		return domain.SteamScanResult{SteamPath: root, Source: "local", Accounts: accounts, Games: []domain.SteamGameCandidate{}}, nil
	}
	libs := collectLibraryFolders(root, &warnings)
	playStats := collectLocalConfigStats(root, selected, &warnings)

	seenApp := make(map[int]bool)
	games := make([]domain.SteamGameCandidate, 0)

	for _, libRoot := range libs {
		steamappsDir := filepath.Join(libRoot, "steamapps")
		entries, err := os.ReadDir(steamappsDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			lower := strings.ToLower(entry.Name())
			if !strings.HasPrefix(lower, "appmanifest_") || !strings.HasSuffix(lower, ".acf") {
				continue
			}
			cand, ok, warn := parseAppManifest(filepath.Join(steamappsDir, entry.Name()), steamappsDir, playStats)
			if warn != "" {
				warnings = append(warnings, warn)
			}
			if !ok || cand.AppID <= 0 || cand.AppID == steamworksCommonRedistAppID {
				continue
			}
			if seenApp[cand.AppID] {
				continue
			}
			seenApp[cand.AppID] = true
			games = append(games, cand)
		}
	}

	sort.Slice(games, func(i, j int) bool {
		if games[i].PlaytimeSeconds != games[j].PlaytimeSeconds {
			return games[i].PlaytimeSeconds > games[j].PlaytimeSeconds
		}
		return strings.ToLower(games[i].Name) < strings.ToLower(games[j].Name)
	})

	return domain.SteamScanResult{
		SteamPath:       root,
		Source:          "local",
		Games:           games,
		Accounts:        accounts,
		SelectedAccount: selected,
		Warnings:        warnings,
	}, nil
}

func parseVDFFile(p string) (map[string]any, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return vdf.NewParser(f).Parse()
}

func lookupCI(m map[string]any, key string) (any, bool) {
	if m == nil {
		return nil, false
	}
	if v, ok := m[key]; ok {
		return v, true
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

func lookupMapCI(m map[string]any, keys ...string) (map[string]any, bool) {
	cur := m
	for _, k := range keys {
		v, ok := lookupCI(cur, k)
		if !ok {
			return nil, false
		}
		next, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func lookupStrCI(m map[string]any, key string) string {
	v, ok := lookupCI(m, key)
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func collectLibraryFolders(steamRoot string, warnings *[]string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		cleaned := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(trimmed, `\\`, `\`)))
		key := strings.ToLower(cleaned)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, cleaned)
	}
	add(steamRoot)

	vdfPath := filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf")
	parsed, err := parseVDFFile(vdfPath)
	if err != nil {
		if !os.IsNotExist(err) {
			*warnings = append(*warnings, fmt.Sprintf("读取 libraryfolders.vdf 失败: %v", err))
		}
		return out
	}
	foldersMap, ok := lookupMapCI(parsed, "libraryfolders")
	if !ok {
		return out
	}
	for k, val := range foldersMap {
		if _, err := strconv.Atoi(k); err != nil {
			continue
		}
		switch typed := val.(type) {
		case string:
			add(typed)
		case map[string]any:
			add(lookupStrCI(typed, "path"))
		}
	}
	return out
}

// Only directory names returned by this inventory can be selected. loginusers.vdf
// supplies display names, not authority to read a different account's statistics.
func localAccounts(root string) []domain.SteamLocalAccount {
	entries, _ := os.ReadDir(filepath.Join(root, "userdata"))
	login, _ := parseVDFFile(filepath.Join(root, "config", "loginusers.vdf"))
	users, _ := lookupMapCI(login, "users")
	var out []domain.SteamLocalAccount
	for _, e := range entries {
		id, err := strconv.ParseUint(e.Name(), 10, 32)
		if !e.IsDir() || err != nil || id == 0 || strconv.FormatUint(id, 10) != e.Name() {
			continue
		}
		fullID := strconv.FormatUint(76561197960265728+id, 10)
		u, _ := lookupMapCI(users, fullID)
		label := lookupStrCI(u, "PersonaName")
		if label == "" {
			label = "Steam 账号"
		}
		out = append(out, domain.SteamLocalAccount{ID: e.Name(), Label: label + " · " + fullID})
	}
	return out
}

func collectLocalConfigStats(root, accountID string, warnings *[]string) map[int]localPlayStats {
	stats := make(map[int]localPlayStats)
	if accountID == "" {
		return stats
	}
	parsed, err := parseVDFFile(filepath.Join(root, "userdata", accountID, "config", "localconfig.vdf"))
	if err != nil {
		*warnings = append(*warnings, "无法读取所选 Steam 账号的游玩记录，仅列出安装信息。")
		return stats
	}
	appsMap, ok := lookupMapCI(parsed, "UserLocalConfigStore", "Software", "Valve", "Steam", "Apps")
	if !ok {
		return stats
	}
	for appKey, rawVal := range appsMap {
		appID, err := strconv.Atoi(strings.TrimSpace(appKey))
		if err != nil || appID <= 0 {
			continue
		}
		appMap, ok := rawVal.(map[string]any)
		if !ok {
			continue
		}
		mins, timeErr := strconv.ParseInt(lookupStrCI(appMap, "Playtime"), 10, 64)
		lastUnix, _ := strconv.ParseInt(lookupStrCI(appMap, "LastPlayed"), 10, 64)
		if timeErr != nil || mins < 0 || mins > (1<<63-1)/60 {
			mins = 0
			timeErr = strconv.ErrRange
		}
		stats[appID] = localPlayStats{HasPlaytime: timeErr == nil, PlaytimeMinutes: mins, LastPlayedUnix: lastUnix}
	}
	return stats
}

func parseAppManifest(acfPath, steamappsDir string, stats map[int]localPlayStats) (domain.SteamGameCandidate, bool, string) {
	parsed, err := parseVDFFile(acfPath)
	if err != nil {
		return domain.SteamGameCandidate{}, false, fmt.Sprintf("解析 %s 失败: %v", filepath.Base(acfPath), err)
	}
	state, ok := lookupMapCI(parsed, "AppState")
	if !ok {
		return domain.SteamGameCandidate{}, false, ""
	}
	appID, err := strconv.Atoi(lookupStrCI(state, "appid"))
	if err != nil || appID <= 0 {
		return domain.SteamGameCandidate{}, false, ""
	}
	name := lookupStrCI(state, "name")
	if name == "" {
		name = fmt.Sprintf("Steam App %d", appID)
	}
	installFolder := lookupStrCI(state, "installdir")
	var installDir string
	if filepath.IsLocal(installFolder) && installFolder != "." && filepath.Base(installFolder) == installFolder {
		installDir = filepath.Join(steamappsDir, "common", installFolder)
	}
	exes := executableOptions(installDir)
	var exePath string
	if len(exes) == 1 && !launcher.ClassifyLaunchCandidate(exes[0]).NeedsReview {
		exePath = exes[0]
	}

	st := stats[appID]
	var lastPlayedStr string
	if st.LastPlayedUnix > 0 {
		lastPlayedStr = time.Unix(st.LastPlayedUnix, 0).UTC().Format(time.RFC3339)
	}

	return domain.SteamGameCandidate{
		AppID:             appID,
		Name:              name,
		InstallDir:        installDir,
		ExecutablePath:    exePath,
		ExecutableOptions: exes,
		LaunchURL:         fmt.Sprintf("steam://rungameid/%d", appID),
		HasPlaytime:       st.HasPlaytime,
		PlaytimeMinutes:   st.PlaytimeMinutes,
		PlaytimeSeconds:   st.PlaytimeMinutes * 60,
		LastPlayedAt:      lastPlayedStr,
		HeaderImageURL:    fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%d/header.jpg", appID),
		IsVisualNovel:     looksLikeVisualNovel(name, nil),
		Source:            "local",
	}, true, ""
}

// LocalLaunchTargets resolves this specific AppID, including Web API-only
// records that have since been installed. Never use a shared Steam library root
// or a stale installPath as a process-attribution boundary.
func LocalLaunchTargets(url, installHint string) (string, []string) {
	id, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(url), "steam://rungameid/"))
	if err != nil || id <= 0 {
		return "", nil
	}
	var steamapps []string
	if hint := filepath.Clean(installHint); filepath.IsAbs(hint) && strings.EqualFold(filepath.Base(filepath.Dir(hint)), "common") {
		steamapps = append(steamapps, filepath.Dir(filepath.Dir(hint)))
	}
	if root := DetectSteamPath(); root != "" {
		var warnings []string
		for _, lib := range collectLibraryFolders(root, &warnings) {
			steamapps = append(steamapps, filepath.Join(lib, "steamapps"))
		}
	}
	for _, p := range steamapps {
		if !strings.EqualFold(filepath.Base(p), "steamapps") {
			continue
		}
		c, ok, _ := parseAppManifest(filepath.Join(p, fmt.Sprintf("appmanifest_%d.acf", id)), p, nil)
		if ok && c.AppID == id && c.InstallDir != "" {
			if st, e := os.Stat(c.InstallDir); e == nil && st.IsDir() {
				return c.InstallDir, c.ExecutableOptions
			}
		}
	}
	return "", nil
}

func detectPrimaryExe(installDir string) string {
	options := executableOptions(installDir)
	if len(options) == 1 && !launcher.ClassifyLaunchCandidate(options[0]).NeedsReview {
		return options[0]
	}
	return ""
}

func executableOptions(installDir string) []string {
	if strings.TrimSpace(installDir) == "" {
		return nil
	}
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return nil
	}
	var candidates []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".exe") || ignoredExeNames[lower] {
			continue
		}
		candidates = append(candidates, filepath.Join(installDir, name))
	}
	return candidates
}

func looksLikeVisualNovel(name string, tags []string) bool {
	for _, t := range tags {
		lower := strings.ToLower(strings.TrimSpace(t))
		switch {
		case strings.Contains(lower, "visual novel"),
			strings.Contains(lower, "dating sim"),
			strings.Contains(lower, "视觉小说"),
			strings.Contains(lower, "恋爱模拟"),
			containsASCIIToken(lower, "galgame"):
			return true
		}
	}
	lowerName := strings.ToLower(name)
	if strings.Contains(lowerName, "视觉小说") || strings.Contains(lowerName, "恋爱模拟") {
		return true
	}
	return containsASCIIToken(lowerName, "visual novel") || containsASCIIToken(lowerName, "galgame")
}

func containsASCIIToken(text, phrase string) bool {
	if text == "" || phrase == "" {
		return false
	}
	start := 0
	for {
		idx := strings.Index(text[start:], phrase)
		if idx < 0 {
			return false
		}
		abs := start + idx
		leftOK := abs == 0 || !isASCIILetterOrDigit(text[abs-1])
		rightIdx := abs + len(phrase)
		rightOK := rightIdx == len(text) || !isASCIILetterOrDigit(text[rightIdx])
		if leftOK && rightOK {
			return true
		}
		start = abs + 1
	}
}

func isASCIILetterOrDigit(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}
