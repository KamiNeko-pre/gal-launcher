package launcher

import (
	"encoding/binary"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/win32"
)

var (
	reviewNameRe      = regexp.MustCompile(`(?i)(?:(?:^|[-_ .])(uninstall|unins|setup|config|settings|cfg|patch|update|updater|readme|manual|help|editor|viewer|envset|savetool|activate|activation|register|regsetup|sysinfo|supporttool|movieplayer|soundplayer|voiceplayer|fontinstall)(?:[-_ .]|$)|设置|设定|环境设置|配置|补丁|升级|更新|说明|说明书|攻略|帮助)`)
	launchNameRe      = regexp.MustCompile(`(?i)(?:(?:^|[-_ .])(startgame|gamestart|launchgame|playgame|rungame|start|launch|launcher|game|play|run)(?:[-_ .0-9]|$)|启动(?:游戏)?|开始(?:游戏)?|运行(?:游戏)?)`)
	maintenanceNameRe = regexp.MustCompile(`(?i)^(?:uninstall(?:er)?|unins\d*|uninst|.*(?:uninstall|uninstaller|卸载.*)|UnityCrashHandler(?:32|64)?|CrashReport(?:er|Client)?.*|BugReport(?:er)?.*|.*Debugger|OpenSaveFolder|delfile|CefSharp\.BrowserSubprocess|QtWebEngineProcess|createdump|LEProc|LEGUI|LEInstaller|Magpie|7z[ag]?|unrar|ffmpeg|ffprobe|aria2c|curl|wget|UE4?PrereqSetup.*|fontinstall.*|installfont.*|(?:vc_?|vcredist|dotnetfx|dotnet|ndp\d|directx|dxwebsetup|dxsetup|oalinst|physx|xnafx|prereq).*)$`)
	chsNameRe         = regexp.MustCompile(`(?i)(?:chs|cht|(?:^|[-_ .(\[])(?:cn|sc|tc)(?:[-_ .)\]]|$)|汉化|简中|繁中|中文|简体)`)
	genericEngineExeRe = regexp.MustCompile(`(?i)^(?:bgi|ethornell|siglusengine|reallive|krkr|kirikiri|cmvs|nw|cs2|advhd|yuris|eagls|majiro|qlie|pal|softpal|game|start|app|client|engine|loader)$`)
	launchSuffixRe     = regexp.MustCompile(`(?i)(?:[-_ .(\[]?(?:chs|cht|cn|zh|sc|tc|jp|en|x64|x86|win64|win32|64|32)[)\]]?)+$`)
)

// isGenericLaunchStem reports whether an executable stem is a generic engine or
// launcher name (e.g., SiglusEngine, BGI, cmvs, Game, StartGame, 启动游戏)
// rather than a game-specific title.
func isGenericLaunchStem(stem string) bool {
	trimmed := strings.TrimSpace(stem)
	if trimmed == "" {
		return true
	}
	if genericEngineExeRe.MatchString(trimmed) {
		return true
	}
	if loc := launchNameRe.FindStringIndex(trimmed); loc != nil && loc[0] == 0 && loc[1] == len(trimmed) {
		return true
	}
	core := strings.Trim(launchSuffixRe.ReplaceAllString(trimmed, ""), "-_ .()[]")
	if core == "" || core == trimmed {
		return false
	}
	if genericEngineExeRe.MatchString(core) {
		return true
	}
	loc := launchNameRe.FindStringIndex(core)
	return loc != nil && loc[0] == 0 && loc[1] == len(core)
}

// InferTitleFromLaunchPath infers a human-friendly game title for a single launch
// file. When the executable stem is a generic engine/launcher name and its parent
// directory is not a filesystem/drive root, it falls back to the parent folder name;
// otherwise it preserves the executable stem.
func InferTitleFromLaunchPath(filePath string) string {
	stem := strings.TrimSpace(strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath)))
	dir := filepath.Clean(filepath.Dir(filePath))
	parent := strings.TrimSpace(filepath.Base(dir))
	hasValidParent := dir != "" && dir != "." && filepath.Dir(dir) != dir &&
		parent != "" && parent != "." && parent != string(filepath.Separator)

	if hasValidParent && isGenericLaunchStem(stem) {
		return parent
	}
	if stem != "" {
		return stem
	}
	if hasValidParent {
		return parent
	}
	return ""
}

// CandidateClassification holds heuristic launch ranking for a discovered executable.
type CandidateClassification struct {
	Recommended     bool
	NeedsReview     bool
	SelectionReason string
}

// ClassifyLaunchCandidate classifies a file name into recommended/review/neutral categories.
func ClassifyLaunchCandidate(executablePath string) CandidateClassification {
	ext := filepath.Ext(executablePath)
	base := strings.TrimSuffix(filepath.Base(executablePath), ext)
	needsReview := reviewNameRe.MatchString(base) || maintenanceNameRe.MatchString(base)
	hasLaunchName := launchNameRe.MatchString(base)
	reason := "未检测到明确的游戏启动项命名，需要确认"
	if needsReview {
		reason = "文件名符合安装、设置或维护程序特征，需要确认"
	} else if hasLaunchName {
		reason = "文件名符合常见游戏启动项命名"
	}
	return CandidateClassification{
		Recommended:     hasLaunchName && !needsReview,
		NeedsReview:     needsReview,
		SelectionReason: reason,
	}
}

func pathCompareKey(p string) string {
	return strings.ToLower(strings.TrimRight(filepath.Clean(p), `\/`))
}

// DedupeLaunchCandidates removes case-insensitive duplicate executable paths while preserving order.
func DedupeLaunchCandidates(candidates []domain.LaunchCandidate) []domain.LaunchCandidate {
	seen := make(map[string]struct{}, len(candidates))
	out := make([]domain.LaunchCandidate, 0, len(candidates))
	for _, c := range candidates {
		key := pathCompareKey(c.ExecutablePath)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, c)
	}
	return out
}

func isChsExecutable(executablePath string) bool {
	base := strings.TrimSuffix(filepath.Base(executablePath), filepath.Ext(executablePath))
	return chsNameRe.MatchString(base)
}

// needsExecutableReview checks PE headers for Windows GUI subsystem (2).
// Console tools or unreadable/invalid PE headers remain selectable for manual review.
func needsExecutableReview(executablePath string, fsAdapter FSAdapter) bool {
	if !strings.EqualFold(filepath.Ext(executablePath), ".exe") {
		return false
	}
	f, err := fsAdapter.Open(executablePath)
	if err != nil {
		return true
	}
	defer func() { _ = f.Close() }()

	dos := make([]byte, 64)
	if _, err := io.ReadFull(f, dos); err != nil {
		return true
	}
	if binary.LittleEndian.Uint16(dos[0:2]) != 0x5A4D {
		return true
	}
	peOffset := int64(binary.LittleEndian.Uint32(dos[60:64]))
	if peOffset < 64 {
		return true
	}
	pe := make([]byte, 94)
	if _, err := f.ReadAt(pe, peOffset); err != nil {
		return true
	}
	if binary.LittleEndian.Uint32(pe[0:4]) != 0x00004550 {
		return true
	}
	subsystem := binary.LittleEndian.Uint16(pe[92:94])
	return subsystem != 2
}

type rankedCandidate struct {
	candidate domain.LaunchCandidate
	depth     int
	peReview  bool
}

func chooseGameCandidates(root, gameFolder string, executablePaths []string, fsAdapter FSAdapter, shortcutReader ShortcutReader) []domain.LaunchCandidate {
	if len(executablePaths) == 0 {
		return nil
	}
	sorted := append([]string(nil), executablePaths...)
	sort.Slice(sorted, func(i, j int) bool {
		return pathCompareKey(sorted[i]) < pathCompareKey(sorted[j])
	})

	// Fold redundant .lnk shortcuts pointing to a sibling executable already in this folder (with no distinct custom args).
	nonLinkKeys := make(map[string]struct{}, len(sorted))
	for _, p := range sorted {
		if !strings.EqualFold(filepath.Ext(p), ".lnk") {
			nonLinkKeys[pathCompareKey(p)] = struct{}{}
		}
	}
	lnkMeta := make(map[string]win32.ShortcutInfo)
	filtered := make([]string, 0, len(sorted))
	for _, p := range sorted {
		if strings.EqualFold(filepath.Ext(p), ".lnk") && shortcutReader != nil {
			if info, err := shortcutReader(p); err == nil && strings.TrimSpace(info.TargetPath) != "" {
				targetKey := pathCompareKey(info.TargetPath)
				if _, dup := nonLinkKeys[targetKey]; dup && strings.TrimSpace(info.Arguments) == "" {
					continue
				}
				lnkMeta[pathCompareKey(p)] = info
			}
		}
		filtered = append(filtered, p)
	}
	sorted = filtered

	ranked := make([]rankedCandidate, 0, len(sorted))
	for _, exe := range sorted {
		cls := ClassifyLaunchCandidate(exe)
		peReview := fsAdapter != nil && needsExecutableReview(exe, fsAdapter)
		relRoot, _ := filepath.Rel(root, exe)
		relFolder, _ := filepath.Rel(gameFolder, exe)
		depth := len(strings.Split(relFolder, string(filepath.Separator)))
		title := filepath.Base(gameFolder)
		if title == "" || title == "." {
			title = strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
		}
		cand := domain.LaunchCandidate{
			Title:            title,
			ExecutablePath:   exe,
			RelativePath:     relRoot,
			InstallPath:      gameFolder,
			WorkingDirectory: filepath.Dir(exe),
			Recommended:      cls.Recommended && !peReview,
			NeedsReview:      cls.NeedsReview || peReview,
			SelectionReason:  cls.SelectionReason,
		}
		if info, ok := lnkMeta[pathCompareKey(exe)]; ok {
			cand.LaunchTargetPath = strings.TrimSpace(info.TargetPath)
			cand.LaunchTargetArguments = strings.TrimSpace(info.Arguments)
			cand.LaunchTargetWorkingDir = strings.TrimSpace(info.WorkingDirectory)
		}
		ranked = append(ranked, rankedCandidate{
			depth:     depth,
			peReview:  peReview,
			candidate: cand,
		})
	}

	var named, chs, launchable []rankedCandidate
	for _, r := range ranked {
		if r.candidate.NeedsReview || r.peReview {
			continue
		}
		launchable = append(launchable, r)
		if r.candidate.Recommended {
			named = append(named, r)
		}
		if isChsExecutable(r.candidate.ExecutablePath) {
			chs = append(chs, r)
		}
	}
	// Prefer explicit launcher names, then localized CHS builds, then fall back to
	// ordinary valid GUI executables (e.g., "千恋万花.exe" or "senren.exe") when
	// unambiguous at the shallowest directory depth.
	pool := launchable
	chosenFromGeneric := true
	switch {
	case len(chs) > 0:
		// Localized Chinese builds take priority over generic engine/launcher names (e.g. Game.exe vs Game_CHS.exe).
		pool = chs
		chosenFromGeneric = false
	case len(named) > 0:
		pool = named
		chosenFromGeneric = false
	}
	var chosenPath string
	if len(pool) > 0 {
		minDepth := pool[0].depth
		for _, p := range pool[1:] {
			if p.depth < minDepth {
				minDepth = p.depth
			}
		}
		var atDepth []rankedCandidate
		var chsAtDepth []rankedCandidate
		for _, p := range pool {
			if p.depth == minDepth {
				atDepth = append(atDepth, p)
				if isChsExecutable(p.candidate.ExecutablePath) {
					chsAtDepth = append(chsAtDepth, p)
				}
			}
		}
		switch {
		case len(chsAtDepth) == 1:
			chosenPath = chsAtDepth[0].candidate.ExecutablePath
		case len(atDepth) == 1:
			chosenPath = atDepth[0].candidate.ExecutablePath
		case len(atDepth) > 1:
			chosenPath = breakShallowPrimaryTie(gameFolder, atDepth)
		}
	}

	out := make([]domain.LaunchCandidate, 0, len(ranked))
	for _, r := range ranked {
		c := r.candidate
		isChosen := chosenPath != "" && c.ExecutablePath == chosenPath
		c.Recommended = isChosen
		c.NeedsReview = !isChosen
		switch {
		case isChosen && chosenFromGeneric:
			c.SelectionReason = "目录内唯一有效游戏启动程序；结合目录层级作为优先项"
		case isChosen:
			c.SelectionReason = c.SelectionReason + "；结合目录层级作为优先项"
		case r.peReview:
			c.SelectionReason = "无法确认可执行文件结构，需要手动确认"
		case !r.candidate.NeedsReview && len(ranked) > 1:
			c.SelectionReason = "同一目录发现多个启动项，需要确认默认项"
		}
		out = append(out, c)
	}
	return out
}

// breakShallowPrimaryTie resolves deterministic single-game multi-executable ties
// (folder-name match, .exe over .bat/.cmd/.lnk, titled exe over generic engine binary)
// while leaving genuinely ambiguous sibling executables (e.g. routeA.exe vs routeB.exe) unresolved.
func breakShallowPrimaryTie(gameFolder string, atDepth []rankedCandidate) string {
	folderNorm := normalizeMatchToken(filepath.Base(gameFolder))
	if folderNorm != "" {
		var folderMatched []rankedCandidate
		for _, item := range atDepth {
			stem := strings.TrimSuffix(filepath.Base(item.candidate.ExecutablePath), filepath.Ext(item.candidate.ExecutablePath))
			stemNorm := normalizeMatchToken(stem)
			if stemNorm != "" && (stemNorm == folderNorm || (len([]rune(stemNorm)) >= 3 && strings.Contains(folderNorm, stemNorm)) || (len([]rune(folderNorm)) >= 3 && strings.Contains(stemNorm, folderNorm))) {
				folderMatched = append(folderMatched, item)
			}
		}
		if len(folderMatched) == 1 {
			return folderMatched[0].candidate.ExecutablePath
		}
	}

	// Prefer native .exe over wrapper scripts (.bat/.cmd) or shortcuts (.lnk) at the same depth.
	var exes []rankedCandidate
	for _, item := range atDepth {
		if strings.EqualFold(filepath.Ext(item.candidate.ExecutablePath), ".exe") {
			exes = append(exes, item)
		}
	}
	narrow := atDepth
	if len(exes) == 1 {
		return exes[0].candidate.ExecutablePath
	}
	if len(exes) > 1 {
		narrow = exes
	}

	// Prefer a non-generic titled executable over raw generic engine binaries (e.g. BGI.exe, SiglusEngine.exe, nw.exe).
	var nonGeneric []rankedCandidate
	for _, item := range narrow {
		stem := strings.TrimSuffix(filepath.Base(item.candidate.ExecutablePath), filepath.Ext(item.candidate.ExecutablePath))
		if !genericEngineExeRe.MatchString(stem) {
			nonGeneric = append(nonGeneric, item)
		}
	}
	if len(nonGeneric) == 1 && len(nonGeneric) < len(narrow) {
		return nonGeneric[0].candidate.ExecutablePath
	}
	return ""
}

func finalizeScanChoices(root, gameFolder string, executablePaths []string, incomplete bool, fsAdapter FSAdapter, shortcutReader ShortcutReader) []domain.LaunchCandidate {
	chosen := chooseGameCandidates(root, gameFolder, executablePaths, fsAdapter, shortcutReader)
	if !incomplete {
		return chosen
	}
	for i := range chosen {
		chosen[i].Recommended = false
		chosen[i].NeedsReview = true
		chosen[i].SelectionReason = "扫描未完成，候选结果不完整，请手动确认"
	}
	return chosen
}

func countReviewFolders(candidates []domain.LaunchCandidate) int {
	folders := make(map[string]struct{})
	for _, c := range candidates {
		if c.NeedsReview {
			if k := pathCompareKey(c.InstallPath); k != "" {
				folders[k] = struct{}{}
			}
		}
	}
	return len(folders)
}

func (r *scanRunner) buildItem(
	dir string,
	cands []domain.LaunchCandidate,
	issues []domain.LaunchScanIssue,
	isoPaths []string,
	isInput bool,
) domain.LaunchScanItem {
	rel, _ := filepath.Rel(r.root, dir)
	if rel == "" {
		rel = "."
	}
	status := "ready"
	switch {
	case len(issues) > 0:
		status = "incomplete"
	case len(cands) == 0 && len(isoPaths) > 0:
		status = "iso"
	case len(cands) == 0:
		status = "no-launch-file"
	default:
		for _, c := range cands {
			if c.NeedsReview {
				status = "needs-review"
				break
			}
		}
	}

	candPaths := make([]string, 0, len(cands))
	for _, c := range cands {
		candPaths = append(candPaths, c.ExecutablePath)
	}
	if isoPaths == nil {
		isoPaths = []string{}
	}
	if issues == nil {
		issues = []domain.LaunchScanIssue{}
	}
	return domain.LaunchScanItem{
		Path:           dir,
		RelativePath:   rel,
		ScanRootPath:   r.root,
		ScanOptions:    r.scanOptsMeta,
		IsInput:        isInput,
		Status:         status,
		CandidatePaths: candPaths,
		ISOPaths:       isoPaths,
		Issues:         issues,
	}
}

func (r *scanRunner) emitProgress() {
	if r.opts.OnProgress == nil {
		return
	}
	r.opts.OnProgress(domain.LaunchScanProgress{
		GameFolderCount:    r.gameFolderCount,
		ScannedFiles:       r.scannedFiles,
		CandidateCount:     len(r.candidates),
		NeedsReviewCount:   countReviewFolders(r.candidates),
		SkippedDirectories: r.skippedDirectories,
		SkippedLinks:       r.skippedLinks,
		LimitReached:       r.limitReached,
		TimeLimitReached:   r.timeLimitReached,
	})
}

func (r *scanRunner) result() domain.LaunchScanResult {
	deduped := DedupeLaunchCandidates(r.candidates)
	return domain.LaunchScanResult{
		RootPath:           r.root,
		GameFolderCount:    r.gameFolderCount,
		ScannedFiles:       r.scannedFiles,
		SkippedLinks:       r.skippedLinks,
		SkippedDirectories: r.skippedDirectories,
		LimitReached:       r.limitReached,
		TimeLimitReached:   r.timeLimitReached,
		NeedsReviewCount:   countReviewFolders(deduped),
		Candidates:         deduped,
		Items:              r.items,
	}
}

