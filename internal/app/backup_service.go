package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/launcher"
	"gal-launcher-v2/internal/storage"
)

// SoftDeleteResponse matches frontend SoftDeleteResult DTO.
type SoftDeleteResponse struct {
	Removed         []domain.RecentlyRemovedEntry `json:"removed"`
	Skipped         []storage.TrashItemOutcome    `json:"skipped"`
	Missing         []storage.TrashItemOutcome    `json:"missing"`
	RecentlyRemoved []domain.RecentlyRemovedEntry `json:"recentlyRemoved"`
}

// PortableBackupExportResponse matches frontend PortableBackupExportResult DTO.
type PortableBackupExportResponse struct {
	FilePath string   `json:"filePath"`
	Copied   int      `json:"copied"`
	Missing  []string `json:"missing"`
}

// PortableBackupImportResponse matches frontend PortableBackupImportResult DTO.
type PortableBackupImportResponse struct {
	Snapshot             LibraryLoadResult `json:"snapshot"`
	Restored             int               `json:"restored"`
	Missing              []string          `json:"missing"`
	MissingGameIds       []string          `json:"missingGameIds,omitempty"`
	PreRestoreBackupPath string            `json:"preRestoreBackupPath,omitempty"`
}

// LegacyLibraryDetection describes whether an install of legacy Gal Launcher (v0.x/v3 JSON) exists locally.
type LegacyLibraryDetection struct {
	Found          bool   `json:"found"`
	UserDataDir    string `json:"userDataDir,omitempty"`
	GamesFilePath  string `json:"gamesFilePath,omitempty"`
	GameCount      int    `json:"gameCount,omitempty"`
	BookshelfCount int    `json:"bookshelfCount,omitempty"`
	SessionCount   int    `json:"sessionCount,omitempty"`
}

// RestoreSaveBackupResponse matches frontend BackupServiceAPI.restoreSaveBackup.
type RestoreSaveBackupResponse struct {
	Backup           domain.SaveBackup `json:"backup"`
	PreRestoreBackup domain.SaveBackup `json:"preRestoreBackup"`
}

// BackupService exposes trash, portable backup export/import, legacy v3 import, and save backups.
type BackupService struct {
	c *Container
}

// SoftDeleteGames moves selected stopped games to the 30-day tombstone table.
func (s *BackupService) SoftDeleteGames(ids []string, reason string) (SoftDeleteResponse, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return SoftDeleteResponse{}, bErr
	}
	ctx := s.c.Context()
	running := make(map[string]bool)
	games, err := repo.ListGames(ctx)
	if err == nil {
		for _, g := range games {
			if obs, ok := s.c.Sessions.Observation(g.ID); ok && obs.State == domain.MonitoringRunning {
				running[g.ID] = true
			}
		}
	}
	now := time.Now()
	delRes, err := repo.SoftDeleteGames(ctx, ids, storage.SoftDeleteOptions{
		RunningGameIDs: running,
		Reason:         reason,
		Now:            now,
		RetentionDays:  domain.DefaultTrashRetentionDays,
	})
	if err != nil {
		return SoftDeleteResponse{}, err
	}
	trash, err := repo.ListRecentlyRemoved(ctx, now)
	if err != nil {
		return SoftDeleteResponse{}, err
	}
	return SoftDeleteResponse{
		Removed:         delRes.Removed,
		Skipped:         delRes.Skipped,
		Missing:         delRes.Missing,
		RecentlyRemoved: trash,
	}, nil
}

// RestoreGames restores unexpired tombstones back into active games.
// An empty ids slice restores all unexpired entries (matching frontend restoreGames()).
func (s *BackupService) RestoreGames(ids []string) (storage.RestoreGamesResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return storage.RestoreGamesResult{}, bErr
	}
	if len(ids) == 0 {
		ids = nil
	}
	return repo.RestoreGames(s.c.Context(), ids, time.Now())
}

// ListRecentlyRemoved lists unexpired recently-removed games.
func (s *BackupService) ListRecentlyRemoved() ([]domain.RecentlyRemovedEntry, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	return repo.ListRecentlyRemoved(s.c.Context(), time.Now())
}

// PurgeExpiredTrash deletes expired tombstone entries and returns the purged count.
func (s *BackupService) PurgeExpiredTrash() (int, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return 0, bErr
	}
	purged, err := repo.PurgeExpiredTrash(s.c.Context(), time.Now())
	return len(purged), err
}

// ExportPortableLibrary exports portable JSON + SHA256 asset bundle via save dialog.
func (s *BackupService) ExportPortableLibrary() (*PortableBackupExportResponse, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	targetPath, err := s.c.dialogs.SaveFile("导出便携书库备份", "", "gal-launcher-backup.json", []DialogFilter{
		{DisplayName: "JSON 备份文件 (*.json)", Pattern: "*.json"},
	})
	if err != nil || strings.TrimSpace(targetPath) == "" {
		return nil, err
	}
	report, err := repo.ExportPortableBackup(s.c.Context(), targetPath, time.Now())
	if err != nil {
		return nil, err
	}
	return &PortableBackupExportResponse{
		FilePath: report.FilePath,
		Copied:   len(report.Copied),
		Missing:  report.Missing,
	}, nil
}

// ImportPortableLibrary imports a portable JSON + SHA256 asset bundle via open dialog.
// If the live SQLite DB is currently blocked/corrupt, it validates the backup in a
// staging DB first, preserves the corrupt DB as .corrupt.*.bak, and restores cleanly.
func (s *BackupService) ImportPortableLibrary() (*PortableBackupImportResponse, error) {
	ctx := s.c.Context()
	liveRepo, liveErr := s.c.requireRepo()
	if err := s.ensureNoActiveSessionsForRestore(ctx, liveRepo); err != nil {
		return nil, err
	}

	sourcePath, err := s.c.dialogs.OpenFile("导入便携书库备份", "", []DialogFilter{
		{DisplayName: "JSON 备份文件 (*.json)", Pattern: "*.json"},
	})
	if err != nil || strings.TrimSpace(sourcePath) == "" {
		return nil, err
	}

	preview, err := storage.PreviewPortableBackup(sourcePath)
	if err != nil {
		return nil, err
	}

	repo, bErr := s.c.requireRepo()
	if liveErr != nil && bErr == nil {
		liveRepo = repo
	}
	var preRestorePath string
	if bErr == nil {
		if err := s.ensureNoActiveSessionsForRestore(ctx, repo); err != nil {
			return nil, err
		}
		if confirmed, err := s.confirmLibraryOverwrite(ctx, repo, "恢复便携书库备份", preview, "备份当前库并覆盖恢复", func() error { return s.stageValidatePortable(sourcePath) }); err != nil {
			return nil, err
		} else if !confirmed {
			return nil, nil
		}
		if err := s.ensureNoActiveSessionsForRestore(ctx, repo); err != nil {
			return nil, err
		}
		snapPath, snapErr := s.createPreRestoreSnapshot(ctx, repo, "pre-restore")
		if snapErr != nil {
			return nil, snapErr
		}
		preRestorePath = snapPath
	} else {
		if err := s.stageValidatePortable(sourcePath); err != nil {
			return nil, err
		}
		recovered, rErr := s.c.archiveCorruptAndResetRepo()
		if rErr != nil {
			return nil, rErr
		}
		repo = recovered
	}

	report, err := repo.ImportPortableBackup(ctx, sourcePath, s.c.Archiver.AssetsRoot())
	if err != nil {
		return nil, err
	}
	snapshot, err := (&LibraryService{c: s.c}).LoadLibraryDocument()
	if err != nil {
		return nil, err
	}
	missingGameIDs := findMissingAssetGameIDs(sourcePath, report.Missing)
	return &PortableBackupImportResponse{
		Snapshot:             snapshot,
		Restored:             report.Restored,
		Missing:              report.Missing,
		MissingGameIds:       missingGameIDs,
		PreRestoreBackupPath: preRestorePath,
	}, nil
}

func findMissingAssetGameIDs(backupJSONPath string, missing []string) []string {
	if len(missing) == 0 {
		return nil
	}
	raw, err := os.ReadFile(backupJSONPath)
	if err != nil {
		return nil
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	type gameRef struct {
		ID             string `json:"id"`
		CoverPath      string `json:"coverPath"`
		BackgroundPath string `json:"backgroundPath"`
	}
	var games []gameRef
	if err := json.Unmarshal(raw, &games); err != nil {
		var env struct {
			Games []gameRef `json:"games"`
		}
		if err2 := json.Unmarshal(raw, &env); err2 != nil {
			return nil
		}
		games = env.Games
	}
	missingSet := make(map[string]struct{}, len(missing))
	for _, m := range missing {
		if m != "" {
			missingSet[m] = struct{}{}
		}
	}
	seen := make(map[string]struct{})
	var ids []string
	for _, g := range games {
		gid := strings.TrimSpace(g.ID)
		if gid == "" {
			continue
		}
		_, coverMiss := missingSet[g.CoverPath]
		_, bgMiss := missingSet[g.BackgroundPath]
		if !coverMiss && !bgMiss {
			continue
		}
		if _, dup := seen[gid]; dup {
			continue
		}
		seen[gid] = struct{}{}
		ids = append(ids, gid)
	}
	return ids
}

// DetectLegacyV3Library inspects standard legacy Gal Launcher userData directories
// (without modifying any files) so the UI can offer one-click migration to v2.
func (s *BackupService) DetectLegacyV3Library() LegacyLibraryDetection {
	var candidates []string
	if env := strings.TrimSpace(os.Getenv("GAL_LAUNCHER_V2_LEGACY_USER_DATA")); env != "" {
		candidates = append(candidates, env)
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		candidates = append(candidates,
			filepath.Join(cfgDir, "gal-launcher"),
			filepath.Join(cfgDir, "Gal Launcher"),
		)
	}
	return s.detectLegacyInCandidates(candidates)
}

func (s *BackupService) detectLegacyInCandidates(candidates []string) LegacyLibraryDetection {
	seen := make(map[string]bool)
	selfNorm := normalizeLocalComparePath(s.c.userDataDir)
	for _, rawDir := range candidates {
		trimmed := strings.TrimSpace(rawDir)
		if trimmed == "" {
			continue
		}
		absDir, err := filepath.Abs(trimmed)
		if err != nil {
			absDir = trimmed
		}
		norm := normalizeLocalComparePath(absDir)
		if norm == "" || norm == selfNorm || seen[norm] {
			continue
		}
		seen[norm] = true

		gamesPath := filepath.Join(absDir, "library", "games.json")
		info, statErr := os.Stat(gamesPath)
		if statErr != nil || info.IsDir() {
			continue
		}
		preview, pErr := storage.PreviewPortableBackup(gamesPath)
		if pErr != nil || (preview.GameCount == 0 && preview.BookshelfCount == 0) {
			continue
		}
		return LegacyLibraryDetection{
			Found:          true,
			UserDataDir:    absDir,
			GamesFilePath:  gamesPath,
			GameCount:      preview.GameCount,
			BookshelfCount: preview.BookshelfCount,
			SessionCount:   preview.SessionCount,
		}
	}
	return LegacyLibraryDetection{}
}

func (s *BackupService) ensureNoActiveSessionsForRestore(ctx context.Context, repo *storage.Repository) error {
	var name string
	if s.c.Sessions != nil {
		if active := s.c.Sessions.ActiveSessions(); len(active) > 0 {
			name = active[0].GameID
		}
	}
	if name == "" && repo != nil {
		var err error
		name, err = repo.FirstActiveGameForRestore(ctx)
		if err != nil {
			return err
		}
	}
	if name != "" {
		return domain.NewError(domain.ErrGameRunning, fmt.Sprintf("作品「%s」有未结束会话，请先结束游玩后再恢复书库", name))
	}
	return nil
}

func (s *BackupService) confirmLibraryOverwrite(
	ctx context.Context,
	repo *storage.Repository,
	dialogTitle string,
	preview storage.PortableBackupPreview,
	confirmButton string,
	validateIncoming func() error,
) (bool, error) {
	currGames, err := repo.ListGames(ctx)
	if err != nil {
		if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrLibraryCorrupt {
			return false, err
		}
		if err := validateIncoming(); err != nil {
			return false, err
		}
		msg := fmt.Sprintf("当前书库存在损坏记录，无法完整读取。请先关闭游戏。已校验备份，包含 %d 款作品、%d 个书架、%d 条游玩记录。确定后会先保存原数据库副本，再用备份替换书库。", preview.GameCount, preview.BookshelfCount, preview.SessionCount)
		choice, err := s.c.dialogs.ConfirmChoice(dialogTitle, msg, []string{confirmButton, "取消"}, 1, 1)
		return choice == 0, err
	}
	currShelves, err := repo.ListBookshelves(ctx)
	if err != nil {
		return false, err
	}
	currSessions := 0
	for _, g := range currGames {
		currSessions += len(g.Sessions)
	}
	msg := fmt.Sprintf(
		"当前书库共有 %d 款作品、%d 个书架、%d 条游玩记录；\n"+
			"即将导入 %d 款作品、%d 个书架、%d 条游玩记录。\n\n"+
			"此操作会整体替换当前书库、书架和游玩记录（当前设备配置保留）。继续前系统将自动保存当前数据库副本到备份目录。",
		len(currGames), len(currShelves), currSessions,
		preview.GameCount, preview.BookshelfCount, preview.SessionCount,
	)
	choice, err := s.c.dialogs.ConfirmChoice(dialogTitle, msg, []string{confirmButton, "取消"}, 1, 1)
	if err != nil {
		return false, err
	}
	return choice == 0, nil
}

func (s *BackupService) createPreRestoreSnapshot(ctx context.Context, repo *storage.Repository, tag string) (string, error) {
	backupDir := filepath.Join(s.c.libraryRoot, "backups")
	name := fmt.Sprintf("library-%s-%s.db", tag, time.Now().Format("20060102-150405.000"))
	dest := filepath.Join(backupDir, name)
	if err := repo.SnapshotDatabase(ctx, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func (s *BackupService) stageValidatePortable(sourcePath string) error {
	stageDir, err := os.MkdirTemp("", "gal-recover-stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)
	stageRepo, err := storage.Open(filepath.Join(stageDir, "stage.db"))
	if err != nil {
		return err
	}
	defer stageRepo.Close()
	_, err = stageRepo.ImportPortableBackup(s.c.Context(), sourcePath, filepath.Join(stageDir, "assets"))
	return err
}

// ImportLegacyV3Library performs a read-only lossless import from a legacy v3 userData
// directory or games.json file path (also supporting recovery from blocked corrupt DB).
func (s *BackupService) ImportLegacyV3Library(filePath string) (*LibraryLoadResult, error) {
	ctx := s.c.Context()
	liveRepo, _ := s.c.requireRepo()
	if err := s.ensureNoActiveSessionsForRestore(ctx, liveRepo); err != nil {
		return nil, err
	}

	target := strings.TrimSpace(filePath)
	if target == "" {
		picked, err := s.c.dialogs.OpenFile("选择旧版 games.json", "", []DialogFilter{
			{DisplayName: "旧版书库文件 (games.json)", Pattern: "*.json"},
		})
		if err != nil || strings.TrimSpace(picked) == "" {
			return nil, err
		}
		target = picked
	}
	userDataDir := resolveLegacyUserDataRoot(target)

	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		if err := s.stageValidateLegacy(userDataDir); err != nil {
			return nil, err
		}
		recovered, rErr := s.c.archiveCorruptAndResetRepo()
		if rErr != nil {
			return nil, rErr
		}
		repo = recovered
	} else {
		if err := s.ensureNoActiveSessionsForRestore(ctx, repo); err != nil {
			return nil, err
		}
		currGames, gErr := repo.ListGames(ctx)
		currShelves, sErr := repo.ListBookshelves(ctx)
		if sErr != nil {
			return nil, sErr
		}
		if gErr != nil {
			if code, ok := domain.ErrorCodeOf(gErr); !ok || code != domain.ErrLibraryCorrupt {
				return nil, gErr
			}
		}
		if gErr != nil || len(currGames) > 0 || len(currShelves) > 0 {
			legacyGamesPath := filepath.Join(userDataDir, "library", "games.json")
			preview, prevErr := storage.PreviewPortableBackup(legacyGamesPath)
			if prevErr != nil {
				if code, ok := domain.ErrorCodeOf(prevErr); gErr != nil || !ok || code != domain.ErrNotFound {
					return nil, prevErr
				}
			}
			if confirmed, err := s.confirmLibraryOverwrite(ctx, repo, "从旧版书库迁移", preview, "备份当前库并迁移导入", func() error { return s.stageValidateLegacy(userDataDir) }); err != nil {
				return nil, err
			} else if !confirmed {
				return nil, nil
			}
			if err := s.ensureNoActiveSessionsForRestore(ctx, repo); err != nil {
				return nil, err
			}
			if _, snapErr := s.createPreRestoreSnapshot(ctx, repo, "pre-legacy-import"); snapErr != nil {
				return nil, snapErr
			}
		}
	}

	report, err := repo.ImportLegacyUserData(ctx, userDataDir)
	if err != nil {
		return nil, err
	}
	snapshot, err := (&LibraryService{c: s.c}).LoadLibraryDocument()
	if err != nil {
		return nil, err
	}
	if report.ActiveJournalCount > 0 {
		recReport, recErr := s.c.Sessions.RecoverSessions(ctx, false)
		if len(recReport.RecoveredSessions) > 0 {
			snapshot.RecoveredSessions = recReport.RecoveredSessions
		}
		s.c.emitSessionRecoveryOutcome(recReport, recErr)
	}
	return &snapshot, nil
}

func (s *BackupService) stageValidateLegacy(userDataDir string) error {
	stageDir, err := os.MkdirTemp("", "gal-legacy-stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)
	stageRepo, err := storage.Open(filepath.Join(stageDir, "stage.db"))
	if err != nil {
		return err
	}
	defer stageRepo.Close()
	_, err = stageRepo.ImportLegacyUserData(s.c.Context(), userDataDir)
	return err
}

func resolveLegacyUserDataRoot(input string) string {
	cleaned := filepath.Clean(input)
	if strings.EqualFold(filepath.Base(cleaned), "games.json") {
		parent := filepath.Dir(cleaned)
		if strings.EqualFold(filepath.Base(parent), "library") {
			return filepath.Dir(parent)
		}
		return parent
	}
	return cleaned
}

// ListSaveBackups lists saved snapshots for a game's configured save paths.
func (s *BackupService) ListSaveBackups(gameId string) ([]domain.SaveBackup, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	if _, err := repo.GetGame(s.c.Context(), gameId); err != nil {
		return nil, err
	}
	return launcher.ListSaveBackups(s.c.userDataDir, gameId)
}

// CreateSaveBackup creates a manual snapshot of a game's save directories/files.
func (s *BackupService) CreateSaveBackup(gameId string) (domain.SaveBackup, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.SaveBackup{}, bErr
	}
	game, err := repo.GetGame(s.c.Context(), gameId)
	if err != nil {
		return domain.SaveBackup{}, err
	}
	return launcher.CreateSaveBackupWithOptions(s.c.userDataDir, game.ID, game.SavePaths, launcher.SaveBackupOptions{
		Reason:      "manual",
		InstallPath: effectiveInstallPathForGame(game),
	}, time.Now())
}

// PickSavePath opens the native picker without filtering save-file extensions.
func (s *BackupService) PickSavePath(gameID string, folder bool) (*string, error) {
	repo, repoErr := s.c.requireRepo()
	if repoErr != nil {
		return nil, repoErr
	}
	g, err := repo.GetGame(s.c.Context(), gameID)
	if err != nil {
		return nil, err
	}
	start := effectiveInstallPathForGame(g)
	if st, err := os.Stat(start); err != nil || !st.IsDir() {
		start = ""
	}
	var picked string
	if folder {
		picked, err = s.c.dialogs.OpenDirectory("选择游戏存档文件夹", start)
	} else {
		picked, err = s.c.dialogs.OpenFile("选择游戏存档文件", start, nil)
	}
	if err != nil || strings.TrimSpace(picked) == "" {
		return nil, err
	}
	return &picked, nil
}

// DiscoverSavePathCandidates discovers likely Galgame/VN save directories with engine,
// source reason, file count, and portable-path metadata. Nothing is persisted here.
func (s *BackupService) DiscoverSavePathCandidates(gameID string) ([]domain.SavePathCandidate, error) {
	repo, repoErr := s.c.requireRepo()
	if repoErr != nil {
		return nil, repoErr
	}
	g, err := repo.GetGame(s.c.Context(), gameID)
	if err != nil {
		return nil, err
	}
	install := effectiveInstallPathForGame(g)
	return launcher.DiscoverSavePathCandidates(g, install, s.c.userDataDir, nil), nil
}

// FindSavePathCandidates returns discovered save directory paths for backward compatibility.
// A matching directory name alone is not evidence, and nothing is persisted here.
func (s *BackupService) FindSavePathCandidates(gameID string) ([]string, error) {
	candidates, err := s.DiscoverSavePathCandidates(gameID)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(candidates))
	for _, item := range candidates {
		out = append(out, item.Path)
	}
	return out, nil
}

// reserveForSaveRestore prevents a new launch from racing with either restore entry point.
// On success the caller holds the reservation through the last write.
func (s *BackupService) reserveForSaveRestore(repo *storage.Repository, gameID string) (domain.Game, error) {
	if !s.c.Sessions.ReserveLaunch(gameID) {
		return domain.Game{}, domain.NewError(domain.ErrGameRunning, "游戏已在运行或启动中，请先退出后再恢复存档")
	}
	game, err := repo.GetGame(s.c.Context(), gameID)
	if err == nil && ((game.CurrentSessionID != nil && strings.TrimSpace(*game.CurrentSessionID) != "") || (game.CurrentSessionStartedAt != nil && strings.TrimSpace(*game.CurrentSessionStartedAt) != "")) {
		err = domain.NewError(domain.ErrGameRunning, "游戏会话未结算，不能覆盖存档")
	}
	if err != nil {
		s.c.Sessions.ReleaseReservation(gameID)
		return domain.Game{}, err
	}
	return game, nil
}

// RestoreSaveBackup creates a pre-restore safety snapshot and restores backupId.
func (s *BackupService) RestoreSaveBackup(gameId, backupId string) (RestoreSaveBackupResponse, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return RestoreSaveBackupResponse{}, bErr
	}
	game, err := s.reserveForSaveRestore(repo, gameId)
	if err != nil {
		return RestoreSaveBackupResponse{}, err
	}
	defer s.c.Sessions.ReleaseReservation(gameId)
	backup, preRestore, err := launcher.RestoreSaveBackupWithOptions(
		s.c.userDataDir,
		game.ID,
		game.SavePaths,
		backupId,
		launcher.RestoreSaveOptions{InstallPath: effectiveInstallPathForGame(game)},
		time.Now(),
	)
	if err != nil {
		return RestoreSaveBackupResponse{}, err
	}
	return RestoreSaveBackupResponse{
		Backup:           backup,
		PreRestoreBackup: preRestore,
	}, nil
}
