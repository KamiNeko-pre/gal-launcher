package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/launcher"
	"gal-launcher-v2/internal/storage"
	syncpkg "gal-launcher-v2/internal/sync"
	"gal-launcher-v2/internal/win32"

	"github.com/studio-b12/gowebdav"
)

// ArchiveGameRequest configures archiving a game, locking its final save, and optionally recycling local files.
type ArchiveGameRequest struct {
	GameID                string `json:"gameId"`
	PinSave               bool   `json:"pinSave"`
	SaveNote              string `json:"saveNote,omitempty"`
	MoveFilesToRecycleBin bool   `json:"moveFilesToRecycleBin"`
}

// ArchiveGameResult returns the updated archived game and any created save backup / recycle outcome.
type ArchiveGameResult struct {
	Game              domain.Game        `json:"game"`
	Backup            *domain.SaveBackup `json:"backup,omitempty"`
	MovedToRecycleBin bool               `json:"movedToRecycleBin"`
	RecycleWarning    string             `json:"recycleWarning,omitempty"`
}

// UnarchiveGameResult returns the rebound active game and optional restored/pre-restore backups.
type UnarchiveGameResult struct {
	Game             domain.Game        `json:"game"`
	RestoredBackup   *domain.SaveBackup `json:"restoredBackup,omitempty"`
	PreRestoreBackup *domain.SaveBackup `json:"preRestoreBackup,omitempty"`
}

// ArchiveGame snapshots/pins the game's final save (when savePaths exist), optionally sends
// the game's install directory to the Windows Recycle Bin, and marks the game archived
// while preserving all playtime and metadata.
func (s *BackupService) ArchiveGame(req ArchiveGameRequest) (ArchiveGameResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return ArchiveGameResult{}, bErr
	}
	ctx := s.c.Context()
	game, err := s.reserveForSaveRestore(repo, req.GameID)
	if err != nil {
		return ArchiveGameResult{}, err
	}
	defer s.c.Sessions.ReleaseReservation(req.GameID)
	if game.Archived {
		return ArchiveGameResult{}, domain.NewError(domain.ErrValidation, "该作品已处于封存状态")
	}

	var result ArchiveGameResult
	installDir := effectiveInstallPathForGame(game)
	if req.PinSave && len(game.SavePaths) == 0 {
		return ArchiveGameResult{}, domain.NewError(domain.ErrValidation, "尚未配置存档位置，无法锁定终版存档。请先编辑存档路径，或取消锁定、仅封存作品。")
	}
	if len(game.SavePaths) > 0 {
		hasExisting := hasAnyExistingSavePath(game.SavePaths, installDir)
		if hasExisting || req.PinSave || req.MoveFilesToRecycleBin {
			b, bErr := launcher.CreateSaveBackupWithOptions(s.c.userDataDir, game.ID, game.SavePaths, launcher.SaveBackupOptions{
				Reason:      "archive",
				InstallPath: installDir,
				Pinned:      req.PinSave,
				Note:        req.SaveNote,
			}, time.Now())
			if bErr != nil {
				return ArchiveGameResult{}, bErr
			}
			result.Backup = &b
		}
	}

	// Authorize and validate the target before changing either the database or the disk.
	targetDir := strings.TrimSpace(game.InstallPath)
	recycleAfterCommit := false
	if req.MoveFilesToRecycleBin {
		if targetDir == "" {
			result.RecycleWarning = "未配置安装目录，未移动文件。"
		} else if safeErr := validateSafeRecycleTarget(targetDir, s.c.userDataDir); safeErr != nil {
			return ArchiveGameResult{}, safeErr
		} else if allGames, listErr := repo.ListGames(ctx); listErr != nil {
			return ArchiveGameResult{}, listErr
		} else if shared := findSharedInstallDirGames(allGames, game.ID, targetDir); len(shared) > 0 {
			result.RecycleWarning = "安装目录与未封存作品「" + strings.Join(shared, "、") + "」共享，已保留文件。"
		} else if _, statErr := os.Lstat(targetDir); os.IsNotExist(statErr) {
			result.RecycleWarning = "安装目录已不存在，未移动文件。"
		} else if statErr != nil {
			return ArchiveGameResult{}, domain.WrapError(domain.ErrIO, "archive-stat", "未能读取安装目录，未封存。请确认磁盘已连接并检查文件夹权限。", targetDir, statErr)
		} else {
			recycleAfterCommit = true
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	archivedTrue := true
	emptyStr := ""
	updated, err := repo.PatchGame(ctx, game.ID, domain.GamePatch{
		Mode:                domain.PatchModeSystem,
		Archived:            &archivedTrue,
		ArchivedInstallPath: &targetDir,
		ArchivedAt:          &nowStr,
		ExecutablePath:      &emptyStr,
		InstallPath:         &emptyStr,
	})
	if err != nil {
		if result.Backup != nil {
			return ArchiveGameResult{}, domain.WrapError(domain.ErrIO, "archive-write", "游戏库未保存封存状态，本体未移入回收站。已创建的快照仍在："+result.Backup.Directory+"。请检查启动器数据目录的磁盘空间及写入权限。", s.c.userDataDir, err)
		}
		return ArchiveGameResult{}, domain.WrapError(domain.ErrIO, "archive-write", "游戏库未保存封存状态，本体未移入回收站。请检查启动器数据目录的磁盘空间及写入权限。", s.c.userDataDir, err)
	}
	if recycleAfterCommit {
		if err := s.c.recyclePath(targetDir); err != nil {
			result.RecycleWarning = "作品已封存，但无法确认本体是否全部进入回收站。请检查原目录和 Windows 回收站；要继续游玩可在这里重新绑定启动文件。原目录：" + targetDir + "。原因：" + err.Error()
		} else {
			result.MovedToRecycleBin = true
		}
	}
	result.Game = updated
	return result, nil
}

// UnarchiveAndRebindGame restores an archived game's executable/install paths and optionally restores a backup.
func (s *BackupService) UnarchiveAndRebindGame(gameId, executablePath, installPath, restoreBackupId string) (UnarchiveGameResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return UnarchiveGameResult{}, bErr
	}
	ctx := s.c.Context()
	game, err := s.reserveForSaveRestore(repo, gameId)
	if err != nil {
		return UnarchiveGameResult{}, err
	}
	defer s.c.Sessions.ReleaseReservation(gameId)

	exe := strings.TrimSpace(executablePath)
	if exe == "" {
		return UnarchiveGameResult{}, domain.NewError(domain.ErrValidation, "请指定新的游戏启动文件")
	}
	if !strings.HasPrefix(strings.ToLower(exe), "steam://") {
		if _, statErr := s.c.fsAdapter().Stat(exe); statErr != nil {
			return UnarchiveGameResult{}, domain.NewError(domain.ErrValidation, "指定的启动文件不存在: "+exe)
		}
	}
	inst := strings.TrimSpace(installPath)
	if inst == "" && !strings.HasPrefix(strings.ToLower(exe), "steam://") {
		inst = filepath.Dir(exe)
	}

	previousInstall := game.ArchivedInstallPath
	if previousInstall == "" {
		previousInstall = game.WorkingDirectory // older archives kept the original working directory
	}
	reboundSavePaths := rebindConfiguredSavePaths(game.SavePaths, previousInstall, inst)
	var restoredPtr, preRestorePtr *domain.SaveBackup

	if strings.TrimSpace(restoreBackupId) != "" {
		backups, lErr := launcher.ListSaveBackups(s.c.userDataDir, game.ID)
		if lErr != nil {
			return UnarchiveGameResult{}, lErr
		}
		var targetBackup *domain.SaveBackup
		for i := range backups {
			if backups[i].ID == restoreBackupId {
				targetBackup = &backups[i]
				break
			}
		}
		if targetBackup == nil {
			return UnarchiveGameResult{}, domain.NewError(domain.ErrNotFound, "未找到所选存档备份")
		}
		restored, preRestore, rErr := launcher.RestoreSaveBackupWithOptions(
			s.c.userDataDir,
			game.ID,
			reboundSavePaths,
			restoreBackupId,
			launcher.RestoreSaveOptions{InstallPath: inst},
			time.Now(),
		)
		if rErr != nil {
			return UnarchiveGameResult{}, rErr
		}
		restoredPtr = &restored
		if preRestore.ID != "" {
			preRestorePtr = &preRestore
		}
	}

	archivedFalse := false
	emptyStr := ""
	patch := domain.GamePatch{
		Mode:                domain.PatchModeSystem,
		Archived:            &archivedFalse,
		ArchivedInstallPath: &emptyStr,
		ArchivedAt:          &emptyStr,
		ExecutablePath:      &exe,
		InstallPath:         &inst,
	}
	if inst != "" {
		patch.WorkingDirectory = &inst
	}
	if len(reboundSavePaths) > 0 {
		patch.SavePaths = &reboundSavePaths
	}

	updated, err := repo.PatchGame(ctx, game.ID, patch)
	if err != nil && restoredPtr != nil {
		return UnarchiveGameResult{}, domain.WrapError(domain.ErrIO, "rebind-after-restore", "存档已恢复，但游戏路径未保存。请勿重复还原；关闭占用数据库的程序，选择「暂不恢复存档，仅重绑路径」后重试。", exe, err)
	}
	if err != nil {
		return UnarchiveGameResult{}, err
	}

	return UnarchiveGameResult{
		Game:             updated,
		RestoredBackup:   restoredPtr,
		PreRestoreBackup: preRestorePtr,
	}, nil
}

// PinSaveBackup toggles the Pinned state and edits the Note of a save backup.
func (s *BackupService) PinSaveBackup(gameId, backupId string, pinned bool, note string) (domain.SaveBackup, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.SaveBackup{}, bErr
	}
	if _, err := repo.GetGame(s.c.Context(), gameId); err != nil {
		return domain.SaveBackup{}, err
	}
	return launcher.PinSaveBackup(s.c.userDataDir, gameId, backupId, pinned, note)
}

// DeleteSaveBackup removes a save backup snapshot for gameId.
func (s *BackupService) DeleteSaveBackup(gameId, backupId string) error {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return bErr
	}
	if _, err := repo.GetGame(s.c.Context(), gameId); err != nil {
		return err
	}
	return launcher.DeleteSaveBackup(s.c.userDataDir, gameId, backupId)
}

// GetCloudSyncSettings loads cloud save sync preferences without exposing plaintext passwords.
func (s *BackupService) GetCloudSyncSettings() (domain.CloudSyncSettings, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.CloudSyncSettings{}, bErr
	}
	stored, err := repo.GetStoredCloudSyncSettings(s.c.Context())
	if err != nil {
		return domain.CloudSyncSettings{}, err
	}
	return toPublicCloudSyncSettings(stored), nil
}

// SaveCloudSyncSettings validates, DPAPI-encrypts any new WebDAV password, and persists sync settings.
func (s *BackupService) SaveCloudSyncSettings(req domain.SaveCloudSyncSettingsRequest) (domain.CloudSyncSettings, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.CloudSyncSettings{}, bErr
	}
	ctx := s.c.Context()
	prev, err := repo.GetStoredCloudSyncSettings(ctx)
	if err != nil {
		return domain.CloudSyncSettings{}, err
	}

	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider != "" && provider != "local" && provider != "webdav" {
		return domain.CloudSyncSettings{}, domain.NewError(domain.ErrValidation, "不支持的云同步类型: "+req.Provider)
	}
	maxKeep := req.MaxBackupsPerGame
	if maxKeep <= 0 {
		maxKeep = 10
	}

	encPass := prev.EncryptedPasswordB64
	if req.ClearPassword {
		encPass = ""
	} else if req.WebDAVPassword != "" {
		protected, pErr := win32.ProtectBase64(req.WebDAVPassword)
		if pErr != nil {
			return domain.CloudSyncSettings{}, domain.WrapError(domain.ErrIO, "dpapi-protect", "加密保存 WebDAV 密码失败", "", pErr)
		}
		encPass = protected
	}

	next := storage.StoredCloudSyncSettings{
		Enabled:              req.Enabled,
		Provider:             provider,
		LocalFolderPath:      strings.TrimSpace(req.LocalFolderPath),
		WebDAVURL:            strings.TrimSpace(req.WebDAVURL),
		WebDAVUsername:       strings.TrimSpace(req.WebDAVUsername),
		EncryptedPasswordB64: encPass,
		AutoBackupOnExit:     req.AutoBackupOnExit,
		MaxBackupsPerGame:    maxKeep,
		AutoSyncAfterBackup:  req.AutoSyncAfterBackup,
		UpdatedAt:            time.Now().UTC().Format(time.RFC3339),
	}
	if err := repo.SaveStoredCloudSyncSettings(ctx, next); err != nil {
		return domain.CloudSyncSettings{}, err
	}
	return toPublicCloudSyncSettings(next), nil
}

// TestCloudSyncConnection verifies connectivity for the supplied (or stored) cloud sync backend.
func (s *BackupService) TestCloudSyncConnection(req domain.SaveCloudSyncSettingsRequest) (domain.CloudSyncTestResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.CloudSyncTestResult{}, bErr
	}
	ctx := s.c.Context()

	password := req.WebDAVPassword
	if password == "" && !req.ClearPassword {
		if prev, err := repo.GetStoredCloudSyncSettings(ctx); err == nil && prev.EncryptedPasswordB64 != "" {
			dec, dErr := win32.UnprotectBase64(prev.EncryptedPasswordB64)
			if dErr != nil {
				return domain.CloudSyncTestResult{
					OK:       false,
					Provider: strings.ToLower(strings.TrimSpace(req.Provider)),
					Message:  "已保存的 WebDAV 密码无法解密，请重新输入密码后再测试连接",
				}, nil
			}
			password = dec
		}
	}

	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	backend, err := buildSyncBackend(provider, req.LocalFolderPath, req.WebDAVURL, req.WebDAVUsername, password)
	if err != nil {
		return domain.CloudSyncTestResult{
			OK:       false,
			Provider: provider,
			Message:  err.Error(),
		}, nil
	}
	if err := backend.TestConnection(ctx); err != nil {
		return domain.CloudSyncTestResult{
			OK:       false,
			Provider: provider,
			Message:  err.Error(),
		}, nil
	}
	objs, err := backend.List(ctx, "games")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || gowebdav.IsErrCode(err, http.StatusNotFound) {
			return domain.CloudSyncTestResult{
				OK:       true,
				Provider: provider,
				Message:  "连接成功（games 目录尚未创建）",
			}, nil
		}
		return domain.CloudSyncTestResult{
			OK:       false,
			Provider: provider,
			Message:  "远端目录检查失败：" + err.Error(),
		}, nil
	}
	return domain.CloudSyncTestResult{
		OK:              true,
		Provider:        provider,
		Message:         "连接测试成功",
		RemoteFileCount: len(objs),
	}, nil
}

// SyncGameSaves pushes/pulls/syncs zip-packaged save backups for gameId with the configured backend.
func (s *BackupService) SyncGameSaves(gameId, direction string) (domain.CloudSyncResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.CloudSyncResult{}, bErr
	}
	ctx := s.c.Context()
	game, err := repo.GetGame(ctx, gameId)
	if err != nil {
		return domain.CloudSyncResult{}, err
	}
	stored, err := repo.GetStoredCloudSyncSettings(ctx)
	if err != nil {
		return domain.CloudSyncResult{}, err
	}
	if !stored.Enabled || stored.Provider == "" {
		return domain.CloudSyncResult{}, domain.NewError(domain.ErrValidation, "请先在设置中启用并配置云同步方式")
	}

	var password string
	if stored.EncryptedPasswordB64 != "" {
		password, err = win32.UnprotectBase64(stored.EncryptedPasswordB64)
		if err != nil {
			return domain.CloudSyncResult{}, domain.WrapError(domain.ErrIO, "dpapi-unprotect", "解密 WebDAV 密码失败，请重新输入保存", "", err)
		}
	}

	backend, err := buildSyncBackend(stored.Provider, stored.LocalFolderPath, stored.WebDAVURL, stored.WebDAVUsername, password)
	if err != nil {
		return domain.CloudSyncResult{}, domain.NewError(domain.ErrValidation, err.Error())
	}
	return syncpkg.SyncGameBackupsForGame(ctx, backend, s.c.userDataDir, game, direction)
}

// PurgeOrphanAssets removes files in library/assets/ not referenced by any active or recently-removed game.
func (s *BackupService) PurgeOrphanAssets() (int, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return 0, bErr
	}
	if s.c.Archiver == nil {
		return 0, nil
	}
	ctx := s.c.Context()
	games, err := repo.ListGames(ctx)
	if err != nil {
		return 0, err
	}
	trash, err := repo.ListAllTrashGames(ctx)
	if err != nil {
		return 0, err
	}

	assetsRoot := s.c.Archiver.AssetsRoot()
	refPaths := make(map[string]bool)
	refNames := make(map[string]bool)

	addRef := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "data:") {
			return
		}
		if strings.HasPrefix(lower, "sha256:") {
			rest := strings.TrimPrefix(lower, "sha256:")
			ext := filepath.Ext(rest)
			hash := strings.TrimSuffix(rest, ext)
			if p, ok := s.c.Archiver.ResolveHash(hash, ext); ok {
				refPaths[strings.ToLower(filepath.Clean(p))] = true
				refNames[strings.ToLower(filepath.Base(p))] = true
			}
			return
		}
		base := filepath.Base(trimmed)
		if base != "" && base != "." && base != string(filepath.Separator) {
			refNames[strings.ToLower(base)] = true
		}
		if abs, aErr := filepath.Abs(trimmed); aErr == nil {
			refPaths[strings.ToLower(filepath.Clean(abs))] = true
		}
	}

	for _, g := range games {
		addRef(g.CoverPath)
		addRef(g.BackgroundPath)
	}
	for _, t := range trash {
		addRef(t.Game.CoverPath)
		addRef(t.Game.BackgroundPath)
	}

	entries, err := os.ReadDir(assetsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, domain.WrapError(domain.ErrIO, "purge-assets-readdir", "读取素材目录失败", assetsRoot, err)
	}

	purged := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, iErr := e.Info()
		if iErr != nil || !info.Mode().IsRegular() {
			continue
		}
		full := filepath.Join(assetsRoot, e.Name())
		if refPaths[strings.ToLower(filepath.Clean(full))] || refNames[strings.ToLower(e.Name())] {
			continue
		}
		if err := os.Remove(full); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return purged, domain.WrapError(domain.ErrIO, "purge-assets-remove", "清理孤立素材文件失败", full, err)
		}
		purged++
	}
	return purged, nil
}

func toPublicCloudSyncSettings(stored storage.StoredCloudSyncSettings) domain.CloudSyncSettings {
	return domain.CloudSyncSettings{
		Enabled:             stored.Enabled,
		Provider:            stored.Provider,
		LocalFolderPath:     stored.LocalFolderPath,
		WebDAVURL:           stored.WebDAVURL,
		WebDAVUsername:      stored.WebDAVUsername,
		HasPassword:         stored.EncryptedPasswordB64 != "",
		AutoBackupOnExit:    stored.AutoBackupOnExit,
		MaxBackupsPerGame:   stored.MaxBackupsPerGame,
		AutoSyncAfterBackup: stored.AutoSyncAfterBackup,
		UpdatedAt:           stored.UpdatedAt,
	}
}

func buildSyncBackend(provider, localDir, webdavURL, username, password string) (syncpkg.SyncBackend, error) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "local":
		return syncpkg.NewLocalFolderBackend(localDir)
	case "webdav":
		return syncpkg.NewWebDAVBackend(webdavURL, username, password, nil)
	default:
		return nil, domain.NewError(domain.ErrValidation, "未选择有效的云同步方式（local 或 webdav）")
	}
}

func hasAnyExistingSavePath(savePaths []string, installPath string) bool {
	for _, raw := range savePaths {
		exp := launcher.ExpandPortableSavePath(raw, installPath, nil)
		if exp == "" {
			continue
		}
		if _, err := os.Stat(exp); err == nil {
			return true
		}
	}
	return false
}

func validateSafeRecycleTarget(targetDir, userDataDir string) error {
	abs, err := filepath.Abs(targetDir)
	if err != nil {
		return domain.WrapError(domain.ErrPathInvalid, "recycle-path", "游戏安装路径无效", targetDir, err)
	}
	clean := filepath.Clean(abs)
	if filepath.Dir(clean) == clean {
		return domain.NewError(domain.ErrValidation, "安全拦截：禁止将磁盘根目录移入回收站")
	}
	lowerClean := strings.ToLower(clean)
	if userDataDir != "" {
		if absUD, err := filepath.Abs(userDataDir); err == nil && (pathIsSameOrWithin(lowerClean, strings.ToLower(absUD)) || pathIsSameOrWithin(strings.ToLower(absUD), lowerClean)) {
			return domain.NewError(domain.ErrValidation, "安全拦截：禁止回收启动器数据目录或与之重叠的目录")
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cleanHome := filepath.Clean(home)
		for _, protected := range []string{
			cleanHome,
			filepath.Join(cleanHome, "Desktop"),
			filepath.Join(cleanHome, "Documents"),
			filepath.Join(cleanHome, "Downloads"),
		} {
			if strings.EqualFold(clean, protected) {
				return domain.NewError(domain.ErrValidation, "安全拦截：禁止将系统用户目录移入回收站: "+clean)
			}
		}
	}
	for _, envName := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "APPDATA", "LOCALAPPDATA"} {
		if val := strings.TrimSpace(os.Getenv(envName)); val != "" && strings.EqualFold(lowerClean, strings.ToLower(filepath.Clean(val))) {
			return domain.NewError(domain.ErrValidation, "安全拦截：禁止将系统目录移入回收站")
		}
	}
	return nil
}

// Map only locations already configured by the user. A cloud manifest can
// identify a snapshot but cannot authorize a new write destination.
func rebindConfiguredSavePaths(existing []string, previousInstall, newInstall string) []string {
	out := make([]string, 0, len(existing))
	for _, raw := range existing {
		portable := launcher.FoldPortableSavePath(raw, previousInstall, nil)
		if portable != "" {
			if target := launcher.ExpandPortableSavePath(portable, newInstall, nil); target != "" {
				out = append(out, target)
				continue
			}
		}
		out = append(out, raw)
	}
	return out
}

func effectiveInstallPathForGame(game domain.Game) string {
	if p := strings.TrimSpace(game.InstallPath); p != "" {
		return p
	}
	exe := strings.TrimSpace(game.ExecutablePath)
	if exe == "" || strings.HasPrefix(strings.ToLower(exe), "steam://") {
		return ""
	}
	return filepath.Dir(exe)
}

func normalizeLocalComparePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(strings.ToLower(trimmed), "steam://") {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		abs = trimmed
	}
	return strings.ToLower(filepath.Clean(abs))
}

func pathIsSameOrWithin(baseDir, candidate string) bool {
	if baseDir == "" || candidate == "" {
		return false
	}
	if baseDir == candidate {
		return true
	}
	rel, err := filepath.Rel(baseDir, candidate)
	if err != nil || rel == "" || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func findSharedInstallDirGames(games []domain.Game, selfGameID, targetDir string) []string {
	normTarget := normalizeLocalComparePath(targetDir)
	if normTarget == "" {
		return nil
	}
	var titles []string
	for _, other := range games {
		if other.ID == selfGameID || other.Archived {
			continue
		}
		otherInstall := normalizeLocalComparePath(other.InstallPath)
		otherExe := normalizeLocalComparePath(other.ExecutablePath)
		otherWorkDir := normalizeLocalComparePath(other.WorkingDirectory)
		if pathIsSameOrWithin(normTarget, otherInstall) || pathIsSameOrWithin(otherInstall, normTarget) ||
			pathIsSameOrWithin(normTarget, otherExe) ||
			pathIsSameOrWithin(normTarget, otherWorkDir) {
			name := strings.TrimSpace(other.Title)
			if name == "" {
				name = other.ID
			}
			titles = append(titles, name)
		}
	}
	return titles
}

func (c *Container) startAutoBackupOnExit(game domain.Game) {
	c.autoBackupWG.Add(1)
	go func() {
		defer c.autoBackupWG.Done()
		c.runAutoBackupOnExit(game)
	}()
}

// runAutoBackupOnExit creates a silent exit save backup and prunes unpinned snapshots beyond MaxBackupsPerGame.
func (c *Container) runAutoBackupOnExit(game domain.Game) {
	if len(game.SavePaths) == 0 {
		return
	}
	repo, bErr := c.requireRepo()
	if bErr != nil {
		c.emitter.Emit("backup:autoFailed", map[string]any{
			"gameId":  game.ID,
			"message": "自动备份失败：无法访问游戏库（" + bErr.Message + "）",
		})
		return
	}
	ctx := context.Background()
	cfg, err := repo.GetStoredCloudSyncSettings(ctx)
	if err != nil {
		c.emitter.Emit("backup:autoFailed", map[string]any{
			"gameId":  game.ID,
			"message": "自动备份失败：读取自动备份与云同步设置失败（" + err.Error() + "）",
		})
		return
	}
	if !cfg.AutoBackupOnExit {
		return
	}

	backup, err := launcher.CreateSaveBackupWithOptions(c.userDataDir, game.ID, game.SavePaths, launcher.SaveBackupOptions{
		Reason:      "auto-exit",
		InstallPath: effectiveInstallPathForGame(game),
	}, time.Now())
	if err != nil {
		c.emitter.Emit("backup:autoFailed", map[string]any{
			"gameId":  game.ID,
			"message": err.Error(),
		})
		return
	}
	if cfg.MaxBackupsPerGame > 0 {
		if _, pErr := launcher.PruneSaveBackups(c.userDataDir, game.ID, cfg.MaxBackupsPerGame); pErr != nil {
			c.emitter.Emit("backup:autoFailed", map[string]any{
				"gameId":  game.ID,
				"message": "自动清理旧存档备份失败：" + pErr.Error(),
			})
		}
	}
	if cfg.Enabled && cfg.AutoSyncAfterBackup {
		if strings.TrimSpace(cfg.Provider) == "" {
			c.emitter.Emit("backup:autoSyncFailed", map[string]any{
				"gameId":  game.ID,
				"message": "自动云同步未执行：未配置同步目标（local 或 webdav）",
			})
		} else {
			var password string
			if cfg.EncryptedPasswordB64 != "" {
				dec, dErr := win32.UnprotectBase64(cfg.EncryptedPasswordB64)
				if dErr != nil {
					c.emitter.Emit("backup:autoSyncFailed", map[string]any{
						"gameId":  game.ID,
						"message": "自动云同步失败：无法解密 WebDAV 密码，请在设置中重新保存",
					})
					return
				}
				password = dec
			}
			backend, bErr := buildSyncBackend(cfg.Provider, cfg.LocalFolderPath, cfg.WebDAVURL, cfg.WebDAVUsername, password)
			if bErr != nil {
				c.emitter.Emit("backup:autoSyncFailed", map[string]any{
					"gameId":  game.ID,
					"message": "自动云同步失败：" + bErr.Error(),
				})
			} else if _, sErr := syncpkg.SyncGameBackupsForGame(ctx, backend, c.userDataDir, game, "push"); sErr != nil {
				c.emitter.Emit("backup:autoSyncFailed", map[string]any{
					"gameId":  game.ID,
					"message": "自动云同步推送失败：" + sErr.Error(),
				})
			}
		}
	}
	c.emitter.Emit("backup:autoCreated", map[string]any{
		"gameId":   game.ID,
		"backupId": backup.ID,
	})
}
