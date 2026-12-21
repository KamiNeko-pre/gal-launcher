package launcher

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

const (
	// DefaultScanMaxDepth, DefaultScanMaxFiles, DefaultScanMaxGameFolders, and DefaultScanMaxDuration
	// provide generous bounded defaults suitable for deeply nested Galgame / publisher collections.
	DefaultScanMaxDepth       = 12
	DefaultScanMaxFiles       = 12000
	DefaultScanMaxGameFolders = 4000
	DefaultScanMaxDuration    = 180 * time.Second
)

// ScanOptions configures cancellable directory scanning and resource caps.
type ScanOptions struct {
	MaxDepth       *int
	MaxFiles       int
	MaxGameFolders int
	MaxDuration    time.Duration
	FS             FSAdapter
	ShortcutReader ShortcutReader
	OnProgress     func(domain.LaunchScanProgress)
}

// IntPtr returns a pointer to v for optional integer bounds like ScanOptions.MaxDepth.
func IntPtr(v int) *int { return &v }

func (o *ScanOptions) maxDepthValue() int {
	if o.MaxDepth == nil || *o.MaxDepth < 0 {
		return DefaultScanMaxDepth
	}
	return *o.MaxDepth
}

func (o *ScanOptions) normalize() {
	if o.MaxDepth == nil || *o.MaxDepth < 0 {
		d := DefaultScanMaxDepth
		o.MaxDepth = &d
	}
	if o.MaxFiles <= 0 {
		o.MaxFiles = DefaultScanMaxFiles
	}
	if o.MaxGameFolders <= 0 {
		o.MaxGameFolders = DefaultScanMaxGameFolders
	}
	if o.MaxDuration < 0 {
		o.MaxDuration = 0
	} else if o.MaxDuration == 0 {
		o.MaxDuration = DefaultScanMaxDuration
	}
	if o.FS == nil {
		o.FS = OSFS{}
	}
}

type scanRunner struct {
	root               string
	opts               ScanOptions
	scanOptsMeta       *domain.LaunchScanOptions
	deadline           time.Time
	hasDeadline        bool
	scannedFiles       int
	skippedLinks       int
	skippedDirectories int
	limitReached       bool
	timeLimitReached   bool
	fileLimitReached   bool
	gameFolderCount    int
	candidates         []domain.LaunchCandidate
	items              []domain.LaunchScanItem
}

// ScanLaunchCandidates traverses rootPath for game launch files and ISOs, respecting context
// cancellation (returning completed partial results alongside ErrCancelled), symlinks, and scan caps.
func ScanLaunchCandidates(ctx context.Context, rootPath string, opts ScanOptions) (domain.LaunchScanResult, error) {
	if strings.TrimSpace(rootPath) == "" {
		return domain.LaunchScanResult{}, domain.NewError(domain.ErrValidation, "导入目录不可用")
	}
	unlimitedTime := opts.MaxDuration < 0
	opts.normalize()
	if unlimitedTime {
		opts.MaxDuration = 0
	}

	root, err := filepath.Abs(strings.TrimSpace(rootPath))
	if err != nil {
		return domain.LaunchScanResult{}, domain.WrapError(domain.ErrPathInvalid, "scan-root", "导入目录不可用", rootPath, err)
	}
	var deadline time.Time
	hasDeadline := false
	if opts.MaxDuration > 0 {
		deadline = time.Now().Add(opts.MaxDuration)
		hasDeadline = true
	}

	r := &scanRunner{
		root: root,
		opts: opts,
		scanOptsMeta: &domain.LaunchScanOptions{
			MaxDepth:       opts.maxDepthValue(),
			MaxFiles:       opts.MaxFiles,
			MaxGameFolders: opts.MaxGameFolders,
			MaxDurationMs:  int(opts.MaxDuration.Milliseconds()),
		},
		deadline:    deadline,
		hasDeadline: hasDeadline,
	}

	st, err, timedOut := runScanFSWithContext(ctx, hasDeadline, deadline, func() (fs.FileInfo, error) {
		return opts.FS.Stat(root)
	})
	if err != nil {
		if code, ok := domain.ErrorCodeOf(err); ok && code == domain.ErrCancelled {
			res := r.result()
			res.Cancelled = true
			return res, err
		}
		if timedOut {
			r.timeLimitReached, r.limitReached = true, true
			r.items = append(r.items, r.buildItem(root, nil, []domain.LaunchScanIssue{{
				Path:   root,
				Code:   "time-limit",
				Reason: fmt.Sprintf("已达到扫描时间上限 %d 毫秒，目录状态检查超时", opts.MaxDuration.Milliseconds()),
			}}, nil, true))
			return r.result(), nil
		}
		return domain.LaunchScanResult{}, domain.WrapError(domain.ErrIO, "scan-root", "无法访问目录："+err.Error(), root, err)
	}
	if !st.IsDir() {
		return domain.LaunchScanResult{}, domain.NewError(domain.ErrValidation, "导入目录不可用")
	}

	r.emitProgress()
	if err := ctx.Err(); err != nil {
		res := r.result()
		res.Cancelled = true
		return res, domain.WrapError(domain.ErrCancelled, "scan", "游戏目录扫描已取消", root, err)
	}

	rootEntries, err, timedOut := runScanFSWithContext(ctx, r.hasDeadline, r.deadline, func() ([]fs.DirEntry, error) {
		return opts.FS.ReadDir(root)
	})
	if err != nil {
		if code, ok := domain.ErrorCodeOf(err); ok && code == domain.ErrCancelled {
			res := r.result()
			res.Cancelled = true
			return res, err
		}
		if timedOut {
			r.timeLimitReached, r.limitReached = true, true
			r.items = append(r.items, r.buildItem(root, nil, []domain.LaunchScanIssue{{
				Path:   root,
				Code:   "time-limit",
				Reason: fmt.Sprintf("已达到扫描时间上限 %d 毫秒，目录读取超时", r.opts.MaxDuration.Milliseconds()),
			}}, nil, true))
			r.emitProgress()
			return r.result(), nil
		}
		return r.result(), domain.WrapError(domain.ErrIO, "scan-readdir", "无法读取导入目录", root, err)
	}

	if cancelled := r.scanRootFiles(ctx, rootEntries); cancelled {
		res := r.result()
		res.Cancelled = true
		return res, domain.NewError(domain.ErrCancelled, "游戏目录扫描已取消")
	}
	if cancelled := r.scanSubfolders(ctx, rootEntries); cancelled {
		res := r.result()
		res.Cancelled = true
		return res, domain.NewError(domain.ErrCancelled, "游戏目录扫描已取消")
	}

	if len(r.items) == 0 {
		r.items = append(r.items, r.buildItem(root, nil, nil, nil, true))
	}
	r.emitProgress()
	return r.result(), nil
}

// ScanMultipleRoots scans multiple root directories sequentially and preserves completed partial
// results from earlier roots if ctx is cancelled mid-scan.
func ScanMultipleRoots(ctx context.Context, roots []string, opts ScanOptions) (domain.LaunchScanResult, error) {
	combined := domain.LaunchScanResult{RootPath: strings.Join(roots, "; "), RootPaths: append([]string(nil), roots...), Candidates: []domain.LaunchCandidate{}, Items: []domain.LaunchScanItem{}}
	for _, root := range roots {
		res, err := ScanLaunchCandidates(ctx, root, opts)
		combined.GameFolderCount += res.GameFolderCount
		combined.ScannedFiles += res.ScannedFiles
		combined.SkippedLinks += res.SkippedLinks
		combined.SkippedDirectories += res.SkippedDirectories
		combined.LimitReached = combined.LimitReached || res.LimitReached
		combined.TimeLimitReached = combined.TimeLimitReached || res.TimeLimitReached
		combined.Cancelled = combined.Cancelled || res.Cancelled
		combined.Candidates = DedupeLaunchCandidates(append(combined.Candidates, res.Candidates...))
		combined.Items = append(combined.Items, res.Items...)
		combined.NeedsReviewCount = countReviewFolders(combined.Candidates)
		if err != nil {
			if code, ok := domain.ErrorCodeOf(err); (ok && code == domain.ErrCancelled) || ctx.Err() != nil {
				combined.Cancelled = true
				return combined, err
			}
			combined.SkippedDirectories++
			combined.Items = append(combined.Items, domain.LaunchScanItem{
				Path: root, RelativePath: ".", ScanRootPath: root, IsInput: true, Status: "incomplete",
				CandidatePaths: []string{}, ISOPaths: []string{}, Issues: []domain.LaunchScanIssue{{
					Path: root, Code: "unreadable-root", Reason: err.Error(),
				}},
			})
		}
	}
	return combined, nil
}

func (r *scanRunner) scanRootFiles(ctx context.Context, entries []fs.DirEntry) bool {
	var launchFiles, isoPaths []string
	var issues []domain.LaunchScanIssue

	for _, entry := range entries {
		if ctx.Err() != nil {
			return true
		}
		if r.pastDeadline() {
			r.timeLimitReached, r.limitReached = true, true
			issues = append(issues, domain.LaunchScanIssue{
				Path:   r.root,
				Code:   "time-limit",
				Reason: fmt.Sprintf("已达到扫描时间上限 %d 毫秒，导入目录未完整检查", r.opts.MaxDuration.Milliseconds()),
			})
			break
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() {
			continue
		}
		fullPath := filepath.Join(r.root, entry.Name())
		if strings.EqualFold(filepath.Ext(entry.Name()), ".iso") {
			isoPaths = append(isoPaths, fullPath)
			continue
		}
		if _, ok := IsSupportedLaunchExt(entry.Name()); !ok {
			continue
		}
		if r.scannedFiles >= r.opts.MaxFiles {
			r.fileLimitReached, r.limitReached = true, true
			issues = append(issues, domain.LaunchScanIssue{
				Path:   fullPath,
				Code:   "file-limit",
				Reason: fmt.Sprintf("已达到启动文件扫描上限 %d", r.opts.MaxFiles),
			})
			break
		}
		launchFiles = append(launchFiles, fullPath)
		r.scannedFiles++
		r.emitProgress()
	}

	cands := finalizeScanChoices(r.root, r.root, launchFiles, len(issues) > 0, r.opts.FS, r.opts.ShortcutReader)
	r.candidates = append(r.candidates, cands...)
	r.items = append(r.items, r.buildItem(r.root, cands, issues, isoPaths, true))
	r.emitProgress()
	return false
}

func (r *scanRunner) scanSubfolders(ctx context.Context, rootEntries []fs.DirEntry) bool {
	for _, entry := range rootEntries {
		if ctx.Err() != nil {
			return true
		}
		fullPath := filepath.Join(r.root, entry.Name())
		if entry.Type()&fs.ModeSymlink != 0 {
			r.skippedLinks++
			r.items = append(r.items, domain.LaunchScanItem{
				Path:           fullPath,
				RelativePath:   entry.Name(),
				ScanRootPath:   r.root,
				ScanOptions:    r.scanOptsMeta,
				Status:         "skipped",
				CandidatePaths: []string{},
				ISOPaths:       []string{},
				Issues: []domain.LaunchScanIssue{{
					Path:   fullPath,
					Code:   "symbolic-link",
					Reason: "为避免循环和越界，跳过符号链接",
				}},
			})
			r.emitProgress()
			continue
		}
		if !entry.IsDir() {
			continue
		}
		if r.timeLimitReached || r.pastDeadline() {
			r.timeLimitReached, r.limitReached = true, true
			r.items = append(r.items, r.buildItem(fullPath, nil, []domain.LaunchScanIssue{{
				Path:   fullPath,
				Code:   "time-limit",
				Reason: fmt.Sprintf("已达到扫描时间上限 %d 毫秒，尚未检查该目录", r.opts.MaxDuration.Milliseconds()),
			}}, nil, false))
			r.emitProgress()
			continue
		}
		if r.fileLimitReached {
			r.items = append(r.items, r.buildItem(fullPath, nil, []domain.LaunchScanIssue{{
				Path:   fullPath,
				Code:   "file-limit",
				Reason: fmt.Sprintf("已达到启动文件扫描上限 %d，尚未检查该目录", r.opts.MaxFiles),
			}}, nil, false))
			continue
		}
		if r.gameFolderCount >= r.opts.MaxGameFolders {
			r.limitReached = true
			r.items = append(r.items, r.buildItem(fullPath, nil, []domain.LaunchScanIssue{{
				Path:   fullPath,
				Code:   "folder-limit",
				Reason: fmt.Sprintf("已达到目录扫描上限 %d", r.opts.MaxGameFolders),
			}}, nil, false))
			continue
		}

		var execPaths, isoPaths []string
		var issues []domain.LaunchScanIssue
		cancelled := r.walkGameFolder(ctx, fullPath, 0, &execPaths, &isoPaths, &issues)
		if groups := splitWrapperSubfolders(fullPath, execPaths, isoPaths, r.opts.FS); (len(groups) >= 2 || (len(groups) == 1 && !pathsEqual(groups[0].dir, fullPath))) && !cancelled {
			groupIssues := make([][]domain.LaunchScanIssue, len(groups))
			var leftoverIssues []domain.LaunchScanIssue
			for _, iss := range issues {
				assigned := false
				for i, g := range groups {
					if pathWithinDir(iss.Path, g.dir) {
						groupIssues[i] = append(groupIssues[i], iss)
						assigned = true
						break
					}
				}
				if !assigned {
					leftoverIssues = append(leftoverIssues, iss)
				}
			}
			for i, g := range groups {
				if r.gameFolderCount >= r.opts.MaxGameFolders {
					r.limitReached = true
					r.items = append(r.items, r.buildItem(g.dir, nil, []domain.LaunchScanIssue{{
						Path:   g.dir,
						Code:   "folder-limit",
						Reason: fmt.Sprintf("已达到目录扫描上限 %d", r.opts.MaxGameFolders),
					}}, nil, false))
					continue
				}
				r.gameFolderCount++
				hasGroupIssues := len(groupIssues[i]) > 0
				cands := finalizeScanChoices(r.root, g.dir, g.execPaths, hasGroupIssues, r.opts.FS, r.opts.ShortcutReader)
				r.candidates = append(r.candidates, cands...)
				r.items = append(r.items, r.buildItem(g.dir, cands, groupIssues[i], g.isoPaths, false))
			}
			if len(leftoverIssues) > 0 {
				r.items = append(r.items, r.buildItem(fullPath, nil, leftoverIssues, nil, false))
			}
			r.emitProgress()
			continue
		}

		r.gameFolderCount++
		cands := finalizeScanChoices(r.root, fullPath, execPaths, len(issues) > 0 || cancelled, r.opts.FS, r.opts.ShortcutReader)
		r.candidates = append(r.candidates, cands...)
		r.items = append(r.items, r.buildItem(fullPath, cands, issues, isoPaths, false))
		r.emitProgress()
		if cancelled {
			return true
		}
	}
	return false
}

type subfolderGroup struct {
	dir       string
	execPaths []string
	isoPaths  []string
}

// splitWrapperSubfolders detects category/publisher wrapper folders (e.g. "柚子社/千恋万花/senren.exe"
// and "柚子社/魔女的夜宴/sabbat.exe"):
//   - When outerDir itself has no direct executables, split child game folders even if outerDir has loose ISOs
//     (preserving loose ISOs in their own outerDir group so they never collapse sibling games).
//   - When outerDir has direct executables alongside child folders that contain independent game engines,
//     split those independent child games instead of swallowing them into outerDir.
//   - Recursively unwrap single-child release/archive wrappers even when sidecar images/docs/bonus dirs exist.
func splitWrapperSubfolders(outerDir string, execPaths, isoPaths []string, fsAdapter FSAdapter) []subfolderGroup {
	cleanOuter := filepath.Clean(outerDir)
	var directExecs, childExecs []string
	for _, p := range execPaths {
		if strings.EqualFold(filepath.Clean(filepath.Dir(p)), cleanOuter) {
			directExecs = append(directExecs, p)
		} else {
			childExecs = append(childExecs, p)
		}
	}
	var directISOs, childISOs []string
	for _, p := range isoPaths {
		if strings.EqualFold(filepath.Clean(filepath.Dir(p)), cleanOuter) {
			directISOs = append(directISOs, p)
		} else {
			childISOs = append(childISOs, p)
		}
	}

	childOrder := make([]string, 0)
	byChild := make(map[string]*subfolderGroup)
	assign := func(filePath string, isISO bool) bool {
		rel, err := filepath.Rel(cleanOuter, filePath)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return false
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) < 2 {
			return false
		}
		childDir := filepath.Join(cleanOuter, parts[0])
		key := pathCompareKey(childDir)
		g, ok := byChild[key]
		if !ok {
			g = &subfolderGroup{dir: childDir}
			byChild[key] = g
			childOrder = append(childOrder, key)
		}
		if isISO {
			g.isoPaths = append(g.isoPaths, filePath)
		} else {
			g.execPaths = append(g.execPaths, filePath)
		}
		return true
	}

	for _, p := range childExecs {
		assign(p, false)
	}
	for _, p := range childISOs {
		assign(p, true)
	}

	// If outerDir itself has direct executables, only split out child directories that look like
	// genuinely independent games (non-runtime name + own engine markers), keeping runtime subdirs inside outerDir.
	if len(directExecs) > 0 {
		if len(childOrder) == 0 {
			return nil
		}
		var independent []subfolderGroup
		outerExecs := append([]string(nil), directExecs...)
		outerISOs := append([]string(nil), directISOs...)
		for _, key := range childOrder {
			g := byChild[key]
			if !isRuntimeSubdirName(filepath.Base(g.dir)) && !isWrapperSidecarDirName(filepath.Base(g.dir)) && hasIndependentGameMarkers(fsAdapter, g.dir) {
				if nested := splitWrapperSubfolders(g.dir, g.execPaths, g.isoPaths, fsAdapter); len(nested) > 0 {
					independent = append(independent, nested...)
				} else {
					independent = append(independent, *g)
				}
			} else {
				outerExecs = append(outerExecs, g.execPaths...)
				outerISOs = append(outerISOs, g.isoPaths...)
			}
		}
		if len(independent) == 0 {
			return nil
		}
		out := make([]subfolderGroup, 0, len(independent)+1)
		out = append(out, subfolderGroup{dir: cleanOuter, execPaths: outerExecs, isoPaths: outerISOs})
		out = append(out, independent...)
		return out
	}

	if len(childOrder) == 0 {
		return nil
	}
	if len(childOrder) == 1 {
		only := byChild[childOrder[0]]
		if len(directISOs) > 0 {
			if isRuntimeSubdirName(filepath.Base(only.dir)) {
				return nil
			}
			out := []subfolderGroup{{dir: cleanOuter, isoPaths: directISOs}}
			if nested := splitWrapperSubfolders(only.dir, only.execPaths, only.isoPaths, fsAdapter); len(nested) > 0 {
				out = append(out, nested...)
			} else {
				out = append(out, *only)
			}
			return out
		}
		if !isCleanSingleWrapper(fsAdapter, cleanOuter, only.dir) {
			return nil
		}
		if nested := splitWrapperSubfolders(only.dir, only.execPaths, only.isoPaths, fsAdapter); len(nested) > 0 {
			return nested
		}
		return []subfolderGroup{*only}
	}

	out := make([]subfolderGroup, 0, len(childOrder)+1)
	if len(directISOs) > 0 {
		out = append(out, subfolderGroup{dir: cleanOuter, isoPaths: directISOs})
	}
	for _, key := range childOrder {
		g := byChild[key]
		if nested := splitWrapperSubfolders(g.dir, g.execPaths, g.isoPaths, fsAdapter); len(nested) > 0 {
			out = append(out, nested...)
			continue
		}
		out = append(out, *g)
	}
	return out
}

func hasIndependentGameMarkers(fsAdapter FSAdapter, dir string) bool {
	if fsAdapter == nil {
		return false
	}
	entries, err := fsAdapter.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, ent := range entries {
		name := ent.Name()
		lower := strings.ToLower(name)
		if ent.IsDir() {
			if lower == "renpy" || strings.HasSuffix(lower, "_data") {
				return true
			}
			continue
		}
		switch strings.ToLower(filepath.Ext(lower)) {
		case ".xp3", ".pfs", ".ypf", ".int", ".ain", ".ald", ".rgssad", ".rgss2a", ".rgss3a", ".lpm", ".nsa", ".sar":
			return true
		}
		switch lower {
		case "unityplayer.dll", "gameexe.dat", "scene.pck", "bgi.gdb", "sysprg.arc", "rio.arc", "nscript.dat", "pal.dll":
			return true
		}
	}
	return false
}

func isWrapperSidecarDirName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	switch lower {
	case "ost", "soundtrack", "cg", "cgs", "bonus", "extra", "extras", "wallpaper", "wallpapers",
		"artbook", "booklet", "manual", "manuals", "save", "saves", "savedata", "save_data",
		"backup", "backups", "patch", "patches", "patch_backup", "redist", "_commonredist",
		"commonredist", "directx", "vcredist", "dotnet", "localeemulator", "locale emulator",
		"特典", "攻略", "补丁", "汉化补丁", "原声", "壁纸", "存档", "全cg", "全cg存档", "全cg包", "备份", "工具":
		return true
	}
	return strings.HasPrefix(lower, "savedata") || strings.Contains(lower, "特典") || strings.Contains(lower, "全cg")
}

func shouldPruneNonGameDir(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	switch lower {
	case "_commonredist", "commonredist", "redist", "directx", "dotnet", "vcredist",
		"localeemulator", "locale emulator",
		"savedata", "save", "saves", "save_data", "save-data", "savedatas", "savegame", "savegames",
		"backup", "backups", "patch_backup",
		"node_modules", ".git", ".svn", ".hg", "__pycache__",
		"monobleedingedge", "swiftshader", "locales",
		"ost", "soundtrack", "wallpapers", "wallpaper", "artbook", "booklet",
		"voice", "voices", "bgm", "se", "audio", "sound", "sounds",
		"movie", "movies", "video", "videos", "cg", "cgs", "img", "images", "pic", "pics", "picture", "pictures",
		"特典", "攻略", "原声", "壁纸", "存档", "全cg", "全cg存档", "备份":
		return true
	}
	return strings.HasPrefix(lower, "savedata_") || strings.HasPrefix(lower, "savedata-") || strings.HasPrefix(lower, "save_")
}

func isRuntimeSubdirName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return true
	}
	switch lower {
	case "bin", "win32", "win64", "x86", "x64", "x86_64", "amd64",
		"game", "app", "program", "data", "system", "sys", "engine",
		"release", "build", "dist", "client", "executable", "exe", "launcher",
		"chs", "cht", "cn", "en", "jp", "ja", "sc", "tc", "kr", "ko",
		"disc", "disk", "cd", "dvd":
		return true
	}
	if strings.HasPrefix(lower, "disc") || strings.HasPrefix(lower, "disk") ||
		strings.HasPrefix(lower, "cd") || strings.HasPrefix(lower, "dvd") ||
		strings.HasPrefix(lower, "part") || strings.HasPrefix(lower, "vol") {
		rest := strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(lower, "disc"), "disk"), "part"), "vol"), "dvd"), "cd"), "-_ ")
		if rest != "" {
			allDigits := true
			for _, r := range rest {
				if r < '0' || r > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				return true
			}
		}
	}
	return false
}

func isCleanSingleWrapper(fsAdapter FSAdapter, outerDir, onlyChildDir string) bool {
	if isRuntimeSubdirName(filepath.Base(onlyChildDir)) {
		return false
	}
	if fsAdapter == nil {
		return true
	}
	entries, err := fsAdapter.ReadDir(outerDir)
	if err != nil {
		return false
	}
	childName := filepath.Base(onlyChildDir)
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() {
			if strings.EqualFold(name, childName) || isWrapperSidecarDirName(name) {
				continue
			}
			return false
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".txt", ".md", ".url", ".nfo", ".html", ".htm", ".rtf",
			".pdf", ".doc", ".docx",
			".jpg", ".jpeg", ".png", ".webp", ".bmp", ".gif",
			".zip", ".rar", ".7z", ".torrent", ".sfv", ".md5", ".sha1", ".sha256":
			// Release notes, cover images, bonus archives, or sidecar links inside a wrapper don't make it a game root.
		default:
			return false
		}
	}
	return true
}

func pathsEqual(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func pathWithinDir(target, dir string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(target))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func (r *scanRunner) walkGameFolder(
	ctx context.Context,
	dir string,
	depth int,
	execPaths *[]string,
	isoPaths *[]string,
	issues *[]domain.LaunchScanIssue,
) bool {
	if ctx.Err() != nil {
		return true
	}
	if r.timeLimitReached || r.pastDeadline() {
		r.timeLimitReached, r.limitReached = true, true
		*issues = append(*issues, domain.LaunchScanIssue{
			Path:   dir,
			Code:   "time-limit",
			Reason: fmt.Sprintf("已达到扫描时间上限 %d 毫秒，该目录未完整检查", r.opts.MaxDuration.Milliseconds()),
		})
		return false
	}

	entries, err, timedOut := runScanFSWithContext(ctx, r.hasDeadline, r.deadline, func() ([]fs.DirEntry, error) {
		return r.opts.FS.ReadDir(dir)
	})
	if err != nil {
		if code, ok := domain.ErrorCodeOf(err); ok && code == domain.ErrCancelled {
			return true
		}
		if timedOut {
			r.timeLimitReached, r.limitReached = true, true
			*issues = append(*issues, domain.LaunchScanIssue{
				Path:   dir,
				Code:   "time-limit",
				Reason: fmt.Sprintf("已达到扫描时间上限 %d 毫秒，目录读取超时", r.opts.MaxDuration.Milliseconds()),
			})
			return false
		}
		r.skippedDirectories++
		*issues = append(*issues, domain.LaunchScanIssue{
			Path:   dir,
			Code:   "unreadable-directory",
			Reason: fmt.Sprintf("无法读取该目录：%v", err),
		})
		return false
	}

	for _, entry := range entries {
		if ctx.Err() != nil {
			return true
		}
		fullPath := filepath.Join(dir, entry.Name())
		if entry.Type()&fs.ModeSymlink != 0 {
			r.skippedLinks++
			*issues = append(*issues, domain.LaunchScanIssue{
				Path:   fullPath,
				Code:   "symbolic-link",
				Reason: "为避免循环和越界，跳过符号链接",
			})
			continue
		}
		if entry.IsDir() {
			if shouldPruneNonGameDir(entry.Name()) {
				continue
			}
			if depth >= r.opts.maxDepthValue() {
				r.limitReached = true
				*issues = append(*issues, domain.LaunchScanIssue{
					Path:   fullPath,
					Code:   "depth-limit",
					Reason: fmt.Sprintf("已达到目录扫描深度上限 %d", r.opts.maxDepthValue()),
				})
				continue
			}
			if r.walkGameFolder(ctx, fullPath, depth+1, execPaths, isoPaths, issues) {
				return true
			}
			if r.timeLimitReached || r.fileLimitReached {
				return false
			}
			continue
		}
		if !entry.Type().IsRegular() {
			continue
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".iso") {
			*isoPaths = append(*isoPaths, fullPath)
			continue
		}
		if _, ok := IsSupportedLaunchExt(entry.Name()); !ok {
			continue
		}
		if r.scannedFiles >= r.opts.MaxFiles {
			r.limitReached, r.fileLimitReached = true, true
			*issues = append(*issues, domain.LaunchScanIssue{
				Path:   fullPath,
				Code:   "file-limit",
				Reason: fmt.Sprintf("已达到启动文件扫描上限 %d", r.opts.MaxFiles),
			})
			return false
		}
		r.scannedFiles++
		*execPaths = append(*execPaths, fullPath)
		r.emitProgress()
	}
	return false
}

func (r *scanRunner) pastDeadline() bool {
	return r.hasDeadline && !time.Now().Before(r.deadline)
}

func runScanFSWithContext[T any](
	ctx context.Context,
	hasDeadline bool,
	deadline time.Time,
	fn func() (T, error),
) (T, error, bool) {
	waitCtx := ctx
	var cancel context.CancelFunc
	if hasDeadline {
		waitCtx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	type result struct {
		val T
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := fn()
		ch <- result{val: v, err: err}
	}()

	select {
	case <-waitCtx.Done():
		var zero T
		if ctx.Err() != nil {
			return zero, domain.WrapError(domain.ErrCancelled, "scan", "游戏目录扫描已取消", "", ctx.Err()), false
		}
		return zero, waitCtx.Err(), true
	case res := <-ch:
		return res.val, res.err, false
	}
}
