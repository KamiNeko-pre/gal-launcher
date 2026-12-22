package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/launcher"
)

// PickedLaunchFile mirrors frontend PickedLaunchFile DTO.
type PickedLaunchFile struct {
	Title                  string                   `json:"title"`
	OriginalTitle          string                   `json:"originalTitle,omitempty"`
	TitleAliases           []domain.TitleAlias      `json:"titleAliases,omitempty"`
	LocalizedTitles        *domain.LocalizedTitles  `json:"localizedTitles,omitempty"`
	Description            string                   `json:"description,omitempty"`
	DescriptionOriginal    string                   `json:"descriptionOriginal,omitempty"`
	DescriptionZh          string                   `json:"descriptionZh,omitempty"`
	TranslationStatus      domain.TranslationStatus `json:"translationStatus,omitempty"`
	TranslationUpdatedAt   string                   `json:"translationUpdatedAt,omitempty"`
	DescriptionSourceHash  string                   `json:"descriptionSourceHash,omitempty"`
	MetadataSource         string                   `json:"metadataSource,omitempty"`
	MetadataSourceID       string                   `json:"metadataSourceId,omitempty"`
	MetadataConfidence     *float64                 `json:"metadataConfidence,omitempty"`
	Developer              string                   `json:"developer,omitempty"`
	ReleaseDate            string                   `json:"releaseDate,omitempty"`
	CoverPath              string                   `json:"coverPath,omitempty"`
	BackgroundPath         string                   `json:"backgroundPath,omitempty"`
	Tags                   []string                 `json:"tags,omitempty"`
	ExecutablePath         string                   `json:"executablePath"`
	AlternateLaunchPaths   []string                 `json:"alternateLaunchPaths,omitempty"`
	InstallPath            string                   `json:"installPath"`
	WorkingDirectory       string                   `json:"workingDirectory"`
	ISOPath                string                   `json:"isoPath,omitempty"`
	ISOInternalPath        string                   `json:"isoInternalPath,omitempty"`
	ISOVolumeIndex         *int                     `json:"isoVolumeIndex,omitempty"`
	ISOVolumeLabel         string                   `json:"isoVolumeLabel,omitempty"`
	ISOVolumeFileSystem    string                   `json:"isoVolumeFileSystem,omitempty"`
	ISOPurpose             domain.ISOPurpose        `json:"isoPurpose,omitempty"`
	LaunchIconDataUrl      string                   `json:"launchIconDataUrl,omitempty"`
	LaunchFileType         domain.LaunchFileType    `json:"launchFileType,omitempty"`
	LaunchTargetPath       string                   `json:"launchTargetPath,omitempty"`
	LaunchTargetArguments  string                   `json:"launchTargetArguments,omitempty"`
	LaunchTargetWorkingDir string                   `json:"launchTargetWorkingDirectory,omitempty"`
	DedupeByFolder         bool                     `json:"dedupeByFolder,omitempty"`
}

// ImportDroppedResult matches frontend ImportServiceAPI.importDroppedPaths return shape.
type ImportDroppedResult struct {
	Failures   []ImportItemFailure      `json:"failures,omitempty"`
	Games      []domain.Game            `json:"games"`
	ScanResult *domain.LaunchScanResult `json:"scanResult,omitempty"`
}

// ImportService exposes bulk scanning, file/folder picking, icon inspection, and import commands.
type ImportService struct {
	steamMu sync.Mutex
	c       *Container
}

func (s *ImportService) startScanContext() (context.Context, context.CancelFunc, uint64) {
	scanCtx, cancel := context.WithCancel(s.c.Context())
	s.c.scanMu.Lock()
	if s.c.scanCancel != nil {
		s.c.scanCancel()
	}
	s.c.scanSeq++
	seq := s.c.scanSeq
	s.c.scanCancel = cancel
	s.c.scanMu.Unlock()
	return scanCtx, cancel, seq
}

func (s *ImportService) finishScanContext(seq uint64, cancel context.CancelFunc) {
	cancel()
	s.c.scanMu.Lock()
	if s.c.scanSeq == seq {
		s.c.scanCancel = nil
	}
	s.c.scanMu.Unlock()
}

// ScanLaunchCandidates traverses rootPath for launchable candidates while emitting progress events.
func (s *ImportService) ScanLaunchCandidates(rootPath string, options *domain.LaunchScanOptions) (domain.LaunchScanResult, error) {
	return s.ScanLaunchRoots([]string{rootPath}, options)
}

// ScanLaunchRoots rescans original dropped directories with one cancellation scope.
func (s *ImportService) ScanLaunchRoots(roots []string, options *domain.LaunchScanOptions) (domain.LaunchScanResult, error) {
	if len(roots) == 0 {
		return domain.LaunchScanResult{}, domain.NewError(domain.ErrValidation, "请选择扫描目录")
	}
	scanCtx, cancel, seq := s.startScanContext()
	defer s.finishScanContext(seq, cancel)

	opts := s.buildScanOptions(options)
	res, err := launcher.ScanMultipleRoots(scanCtx, roots, opts)
	if err != nil {
		if code, ok := domain.ErrorCodeOf(err); ok && code == domain.ErrCancelled {
			// Return partial completed results cleanly over Wails RPC instead of
			// discarding them via a Promise rejection.
			res.Cancelled = true
			return res, nil
		}
		return domain.LaunchScanResult{}, err
	}
	return res, nil
}

func (s *ImportService) buildScanOptions(options *domain.LaunchScanOptions) launcher.ScanOptions {
	opts := launcher.ScanOptions{
		FS:             s.c.fsAdapter(),
		ShortcutReader: s.c.shortcutReader(),
		OnProgress: func(progress domain.LaunchScanProgress) {
			s.c.emitter.Emit("import:scanProgress", progress)
		},
	}
	if options != nil {
		if options.MaxDepth > 0 {
			opts.MaxDepth = launcher.IntPtr(options.MaxDepth)
		}
		if options.MaxFiles > 0 {
			opts.MaxFiles = options.MaxFiles
		}
		if options.MaxGameFolders > 0 {
			opts.MaxGameFolders = options.MaxGameFolders
		}
		if options.MaxDurationMs > 0 {
			opts.MaxDuration = time.Duration(options.MaxDurationMs) * time.Millisecond
		}
	}
	return opts
}

// CancelLaunchScan cancels an active directory scan.
func (s *ImportService) CancelLaunchScan() bool {
	s.c.scanMu.Lock()
	cancel := s.c.scanCancel
	s.c.scanMu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

// PickLaunchFile opens a native file picker for EXE/BAT/CMD/LNK launch targets.
func (s *ImportService) PickLaunchFile(defaultPath string) (*PickedLaunchFile, error) {
	selected, err := s.c.dialogs.OpenFile("选择游戏启动文件", resolveDialogDefaultDir(defaultPath), []DialogFilter{
		{DisplayName: "游戏启动文件 (*.exe, *.bat, *.cmd, *.lnk)", Pattern: "*.exe;*.bat;*.cmd;*.lnk"},
	})
	if err != nil || strings.TrimSpace(selected) == "" {
		return nil, err
	}
	picked := s.buildPickedLaunchFile(selected)
	return &picked, nil
}

// PickIsoFile opens a native file picker for ISO images.
func (s *ImportService) PickIsoFile() (*string, error) {
	selected, err := s.c.dialogs.OpenFile("选择 ISO 镜像文件", "", []DialogFilter{
		{DisplayName: "光盘镜像 (*.iso)", Pattern: "*.iso"},
	})
	if err != nil || strings.TrimSpace(selected) == "" {
		return nil, err
	}
	return &selected, nil
}

// PickFolder opens a native directory picker.
func (s *ImportService) PickFolder() (*string, error) {
	selected, err := s.c.dialogs.OpenDirectory("选择文件夹", "")
	if err != nil || strings.TrimSpace(selected) == "" {
		return nil, err
	}
	return &selected, nil
}

// PickImage opens a native image file picker.
func (s *ImportService) PickImage() (*string, error) {
	selected, err := s.c.dialogs.OpenFile("选择图片文件", "", []DialogFilter{
		{DisplayName: "图片文件 (*.png, *.jpg, *.jpeg, *.webp, *.bmp, *.avif, *.ico, *.gif)", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.bmp;*.avif;*.ico;*.gif"},
	})
	if err != nil || strings.TrimSpace(selected) == "" {
		return nil, err
	}
	return &selected, nil
}

// GetLaunchIconMetadata extracts non-executing Windows icon and .lnk target metadata.
func (s *ImportService) GetLaunchIconMetadata(filePath string) (domain.LaunchIconMetadata, error) {
	return launcher.ReadLaunchIconMetadata(filePath, s.c.fsAdapter(), s.c.shortcutReader(), s.c.iconExtractor()), nil
}

func normalizedExecKey(execPath string) string {
	trimmed := strings.TrimSpace(execPath)
	if trimmed == "" {
		return ""
	}
	return strings.ToLower(filepath.Clean(trimmed))
}

func normalizedFolderDedupKey(installPath string) string {
	trimmed := strings.TrimSpace(installPath)
	if trimmed == "" {
		return ""
	}
	cleaned := filepath.Clean(trimmed)
	if cleaned == "." || filepath.Dir(cleaned) == cleaned {
		return ""
	}
	return strings.ToLower(cleaned)
}

func normalizedISOKey(isoPath, internalPath string) string {
	trimmedISO := strings.TrimSpace(isoPath)
	if trimmedISO == "" {
		return ""
	}
	return strings.ToLower(filepath.Clean(trimmedISO)) + "|" + strings.ToLower(strings.TrimSpace(internalPath))
}

// ImportGames persists picked games into SQLite, archiving any local cover/background images by SHA256.
func (s *ImportService) ImportGames(items []PickedLaunchFile) ([]domain.Game, error) {
	result, err := s.importBatch(items, false)
	return result.Games, err
}

type ImportItemFailure struct {
	Index  int    `json:"index"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type ImportBatchResult struct {
	Games    []domain.Game       `json:"games"`
	Failures []ImportItemFailure `json:"failures"`
}

// ImportGamesDetailed preserves committed rows and continues after individual failures.
func (s *ImportService) ImportGamesDetailed(items []PickedLaunchFile) (ImportBatchResult, error) {
	return s.importBatch(items, true)
}

func (s *ImportService) importBatch(items []PickedLaunchFile, partial bool) (ImportBatchResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return ImportBatchResult{}, bErr
	}
	ctx := s.c.Context()
	existing, err := repo.ListGames(ctx)
	if err != nil {
		return ImportBatchResult{}, err
	}
	byExec := make(map[string]domain.Game, len(existing)*2)
	byInstallDir := make(map[string]domain.Game, len(existing))
	byISO := make(map[string]domain.Game)
	registerExisting := func(g domain.Game) {
		if k := normalizedExecKey(g.ExecutablePath); k != "" {
			byExec[k] = g
		}
		if tk := normalizedExecKey(g.LaunchTargetPath); tk != "" {
			if _, taken := byExec[tk]; !taken {
				byExec[tk] = g
			}
		}
		for _, alt := range g.AlternateLaunchPaths {
			if k := normalizedExecKey(alt); k != "" {
				if _, taken := byExec[k]; !taken {
					byExec[k] = g
				}
			}
		}
		if !g.Archived {
			if ik := normalizedFolderDedupKey(g.InstallPath); ik != "" {
				if _, taken := byInstallDir[ik]; !taken {
					byInstallDir[ik] = g
				}
			}
		}
		if normalizedExecKey(g.ExecutablePath) == "" {
			if k := normalizedISOKey(g.ISOPath, g.ISOInternalPath); k != "" {
				byISO[k] = g
			}
		}
	}
	for _, g := range existing {
		registerExisting(g)
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	out := ImportBatchResult{Games: make([]domain.Game, 0, len(items)), Failures: []ImportItemFailure{}}
	libSvc := &LibraryService{c: s.c}

	importOne := func(item PickedLaunchFile) (domain.Game, error) {
		execKey := normalizedExecKey(item.ExecutablePath)
		if strings.TrimSpace(item.LaunchTargetPath) == "" && strings.EqualFold(filepath.Ext(item.ExecutablePath), ".lnk") {
			if sr := s.c.shortcutReader(); sr != nil {
				if info, err := sr(item.ExecutablePath); err == nil {
					if strings.TrimSpace(info.TargetPath) != "" {
						item.LaunchTargetPath = strings.TrimSpace(info.TargetPath)
					}
					if strings.TrimSpace(item.LaunchTargetArguments) == "" && strings.TrimSpace(info.Arguments) != "" {
						item.LaunchTargetArguments = strings.TrimSpace(info.Arguments)
					}
					if strings.TrimSpace(item.LaunchTargetWorkingDir) == "" && strings.TrimSpace(info.WorkingDirectory) != "" {
						item.LaunchTargetWorkingDir = strings.TrimSpace(info.WorkingDirectory)
					}
				}
			}
		}
		targetKey := normalizedExecKey(item.LaunchTargetPath)
		isoKey := normalizedISOKey(item.ISOPath, item.ISOInternalPath)
		if execKey == "" && isoKey == "" && strings.TrimSpace(item.Title) == "" {
			return domain.Game{}, domain.NewError(domain.ErrValidation, "导入项缺少有效的标题、启动文件或 ISO 镜像路径")
		}
		if execKey != "" {
			if prev, exists := byExec[execKey]; exists {
				return prev, nil
			}
		}
		if targetKey != "" {
			if prev, exists := byExec[targetKey]; exists {
				return prev, nil
			}
		}
		if item.DedupeByFolder {
			if ik := normalizedFolderDedupKey(item.InstallPath); ik != "" {
				if prev, exists := byInstallDir[ik]; exists {
					return prev, nil
				}
			}
		}
		if execKey == "" && isoKey != "" {
			if prev, exists := byISO[isoKey]; exists {
				return prev, nil
			}
		}

		// A retry may retain discoveries from an interrupted scan. Never save a stale path as a new game.
		if partial && (execKey != "" || isoKey != "") {
			path := item.ExecutablePath
			if path == "" {
				path = item.ISOPath
			}
			info, err := s.c.fsAdapter().Stat(path)
			if err != nil {
				return domain.Game{}, domain.WrapError(domain.ErrIO, "import-file", "启动文件无法读取，请确认磁盘已连接且文件未移动："+err.Error(), path, err)
			}
			if !info.Mode().IsRegular() {
				return domain.Game{}, domain.NewError(domain.ErrValidation, "请选择文件而不是目录："+path)
			}
		}
		coverPath, err := libSvc.archiveLocalImageIfPresent(item.CoverPath)
		if err != nil {
			return domain.Game{}, err
		}
		bgPath, err := libSvc.archiveLocalImageIfPresent(item.BackgroundPath)
		if err != nil {
			return domain.Game{}, err
		}

		title := strings.TrimSpace(item.Title)
		if title == "" {
			baseRef := strings.TrimSpace(item.ExecutablePath)
			if baseRef == "" {
				baseRef = strings.TrimSpace(item.ISOPath)
			}
			title = strings.TrimSuffix(filepath.Base(baseRef), filepath.Ext(baseRef))
		}
		tags := item.Tags
		if tags == nil {
			tags = []string{}
		}
		altPaths := normalizeAlternatePaths(item.ExecutablePath, item.AlternateLaunchPaths)
		game := domain.Game{
			ID:                     newUUID(),
			Title:                  title,
			OriginalTitle:          item.OriginalTitle,
			TitleAliases:           item.TitleAliases,
			LocalizedTitles:        item.LocalizedTitles,
			Description:            item.Description,
			DescriptionOriginal:    item.DescriptionOriginal,
			DescriptionZh:          item.DescriptionZh,
			TranslationStatus:      item.TranslationStatus,
			TranslationUpdatedAt:   item.TranslationUpdatedAt,
			DescriptionSourceHash:  item.DescriptionSourceHash,
			MetadataSource:         item.MetadataSource,
			MetadataSourceID:       item.MetadataSourceID,
			MetadataConfidence:     item.MetadataConfidence,
			Developer:              item.Developer,
			ReleaseDate:            item.ReleaseDate,
			InstallPath:            item.InstallPath,
			ExecutablePath:         strings.TrimSpace(item.ExecutablePath),
			AlternateLaunchPaths:   altPaths,
			LaunchIconDataUrl:      item.LaunchIconDataUrl,
			LaunchFileType:         item.LaunchFileType,
			LaunchTargetPath:       item.LaunchTargetPath,
			LaunchTargetArguments:  item.LaunchTargetArguments,
			LaunchTargetWorkingDir: item.LaunchTargetWorkingDir,
			ISOPath:                strings.TrimSpace(item.ISOPath),
			ISOInternalPath:        strings.TrimSpace(item.ISOInternalPath),
			ISOVolumeIndex:         item.ISOVolumeIndex,
			ISOVolumeLabel:         item.ISOVolumeLabel,
			ISOVolumeFileSystem:    item.ISOVolumeFileSystem,
			ISOPurpose:             item.ISOPurpose,
			WorkingDirectory:       item.WorkingDirectory,
			CoverPath:              coverPath,
			BackgroundPath:         bgPath,
			Status:                 domain.StatusNotStarted,
			Tags:                   tags,
			CreatedAt:              nowStr,
			UpdatedAt:              nowStr,
		}
		if err := repo.UpsertGame(ctx, game); err != nil {
			return domain.Game{}, err
		}
		registerExisting(game)
		return game, nil
	}
	for index, item := range items {
		game, err := importOne(item)
		if err != nil {
			if !partial {
				return out, err
			}
			path := item.ExecutablePath
			if path == "" {
				path = item.ISOPath
			}
			out.Failures = append(out.Failures, ImportItemFailure{Index: index, Path: path, Reason: err.Error()})
			continue
		}
		out.Games = append(out.Games, game)
	}
	return out, nil
}

func normalizeAlternatePaths(primary string, alternates []string) []string {
	primaryKey := normalizedExecKey(primary)
	seen := make(map[string]struct{}, len(alternates)+1)
	if primaryKey != "" {
		seen[primaryKey] = struct{}{}
	}
	var out []string
	for _, raw := range alternates {
		trimmed := strings.TrimSpace(raw)
		k := normalizedExecKey(trimmed)
		if k == "" {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

// ImportDroppedPaths classifies native OS file/directory/ISO drops, merging multi-folder
// scans and surfacing dropped .iso files inside ScanResult.Items.
func (s *ImportService) ImportDroppedPaths(paths []string) (ImportDroppedResult, error) {
	var picked []PickedLaunchFile
	var folderRoots []string
	var isoItems []domain.LaunchScanItem
	var skippedIssues []domain.LaunchScanIssue

	for _, raw := range paths {
		cleaned := strings.TrimSpace(raw)
		if cleaned == "" {
			continue
		}
		info, err := os.Stat(cleaned)
		if err != nil {
			skippedIssues = append(skippedIssues, domain.LaunchScanIssue{
				Path:   cleaned,
				Code:   "inaccessible",
				Reason: "路径不存在或无权限访问",
			})
			continue
		}
		if info.IsDir() {
			folderRoots = append(folderRoots, cleaned)
			continue
		}
		if strings.EqualFold(filepath.Ext(cleaned), ".iso") {
			isoItems = append(isoItems, domain.LaunchScanItem{
				Path:           cleaned,
				RelativePath:   filepath.Base(cleaned),
				IsInput:        true,
				Status:         "iso",
				CandidatePaths: []string{},
				ISOPaths:       []string{cleaned},
				Issues:         []domain.LaunchScanIssue{},
			})
			continue
		}
		if _, ok := launcher.IsSupportedLaunchExt(cleaned); ok {
			picked = append(picked, s.buildPickedLaunchFile(cleaned))
		} else {
			skippedIssues = append(skippedIssues, domain.LaunchScanIssue{
				Path:   cleaned,
				Code:   "unsupported-extension",
				Reason: "不支持的文件类型（仅支持游戏目录、.exe/.bat/.cmd/.lnk 或 .iso）",
			})
		}
	}

	var combinedScan *domain.LaunchScanResult
	var scanFailures []ImportItemFailure
	if len(folderRoots) > 0 {
		scanCtx, cancel, seq := s.startScanContext()

		res, sErr := launcher.ScanMultipleRoots(scanCtx, folderRoots, s.buildScanOptions(nil))

		s.finishScanContext(seq, cancel)

		if sErr != nil {
			if len(res.Candidates) == 0 && len(res.Items) == 0 {
				return ImportDroppedResult{}, sErr
			}
			scanFailures = append(scanFailures, ImportItemFailure{
				Index:  -1,
				Path:   strings.Join(folderRoots, "; "),
				Reason: sErr.Error(),
			})
		}
		combinedScan = &res
		// Group non-recommended sibling candidates under the same installPath as alternateLaunchPaths
		// so re-importing any sibling executable in the same game folder recognizes it as already imported.
		alternatesByFolder := make(map[string][]string)
		for _, cand := range res.Candidates {
			fk := normalizedFolderDedupKey(cand.InstallPath)
			if fk == "" {
				continue
			}
			alternatesByFolder[fk] = append(alternatesByFolder[fk], cand.ExecutablePath)
		}
		for _, cand := range res.Candidates {
			if cand.Recommended {
				fk := normalizedFolderDedupKey(cand.InstallPath)
				picked = append(picked, PickedLaunchFile{
					Title:                  cand.Title,
					OriginalTitle:          cand.OriginalTitle,
					ExecutablePath:         cand.ExecutablePath,
					AlternateLaunchPaths:   alternatesByFolder[fk],
					InstallPath:            cand.InstallPath,
					WorkingDirectory:       cand.WorkingDirectory,
					LaunchIconDataUrl:      cand.LaunchIconDataUrl,
					LaunchFileType:         cand.LaunchFileType,
					LaunchTargetPath:       cand.LaunchTargetPath,
					LaunchTargetArguments:  cand.LaunchTargetArguments,
					LaunchTargetWorkingDir: cand.LaunchTargetWorkingDir,
					DedupeByFolder:         true,
				})
			}
		}
	}

	if len(isoItems) > 0 {
		if combinedScan == nil {
			combinedScan = &domain.LaunchScanResult{
				RootPath:   filepath.Dir(isoItems[0].ISOPaths[0]),
				Candidates: []domain.LaunchCandidate{},
				Items:      []domain.LaunchScanItem{},
			}
		}
		combinedScan.Items = append(combinedScan.Items, isoItems...)
	}
	if len(skippedIssues) > 0 {
		if combinedScan == nil {
			combinedScan = &domain.LaunchScanResult{Candidates: []domain.LaunchCandidate{}, Items: []domain.LaunchScanItem{}}
		}
		for _, issue := range skippedIssues {
			status := "skipped"
			if issue.Code == "inaccessible" && filepath.Ext(issue.Path) == "" {
				status = "incomplete"
			}
			combinedScan.Items = append(combinedScan.Items, domain.LaunchScanItem{
				Path: issue.Path, RelativePath: issue.Path, IsInput: true, Status: status,
				CandidatePaths: []string{}, ISOPaths: []string{}, Issues: []domain.LaunchScanIssue{issue},
			})
		}
	}

	if len(picked) == 0 && combinedScan == nil {
		return ImportDroppedResult{}, domain.WrapError(domain.ErrValidation, "import_dropped_empty", "未检测到可导入的游戏文件或目录", "", nil)
	}

	imported, err := s.ImportGamesDetailed(picked)
	if err != nil {
		return ImportDroppedResult{}, err
	}
	failures := imported.Failures
	if len(scanFailures) > 0 {
		failures = append(scanFailures, failures...)
	}
	return ImportDroppedResult{
		Games:      imported.Games,
		Failures:   failures,
		ScanResult: combinedScan,
	}, nil
}

func (s *ImportService) buildPickedLaunchFile(filePath string) PickedLaunchFile {
	iconMeta := launcher.ReadLaunchIconMetadata(filePath, s.c.fsAdapter(), s.c.shortcutReader(), s.c.iconExtractor())
	dir := filepath.Dir(filePath)
	title := launcher.InferTitleFromLaunchPath(filePath)
	out := PickedLaunchFile{
		Title:             title,
		ExecutablePath:    filePath,
		InstallPath:       dir,
		WorkingDirectory:  dir,
		LaunchIconDataUrl: iconMeta.IconDataUrl,
		LaunchFileType:    iconMeta.FileType,
	}
	if iconMeta.TargetPath != nil {
		out.LaunchTargetPath = *iconMeta.TargetPath
	}
	if iconMeta.TargetArguments != nil {
		out.LaunchTargetArguments = *iconMeta.TargetArguments
	}
	if iconMeta.TargetWorkingDirectory != nil {
		out.LaunchTargetWorkingDir = *iconMeta.TargetWorkingDirectory
	}
	return out
}
