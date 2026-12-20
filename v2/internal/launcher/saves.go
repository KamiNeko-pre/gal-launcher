package launcher

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

// PortablePathEnv overrides well-known user folders when folding or expanding portable save paths.
type PortablePathEnv struct {
	Documents       string
	AppData         string
	LocalAppData    string
	LocalLow        string
	SavedGames      string
	PublicDocuments string
	ProgramData     string
}

// SaveBackupOptions configures portable path folding, pin state, and note metadata.
type SaveBackupOptions struct {
	Reason      string
	InstallPath string
	Pinned      bool
	Note        string
	Env         *PortablePathEnv
}

// RestoreSaveOptions configures portable path expansion during save restoration.
type RestoreSaveOptions struct {
	InstallPath string
	Env         *PortablePathEnv
}

// DefaultPortablePathEnv resolves the current user's known save root directories.
func DefaultPortablePathEnv() PortablePathEnv {
	return defaultPortablePathEnvPlatform()
}

func resolvePortableEnv(env *PortablePathEnv) PortablePathEnv {
	if env != nil {
		return *env
	}
	return DefaultPortablePathEnv()
}

type portableTokenMapping struct {
	token string
	dir   string
}

func buildPortableMappings(installPath string, env PortablePathEnv) []portableTokenMapping {
	raw := []portableTokenMapping{
		{token: "%GAME_DIR%", dir: installPath},
		{token: "%DOCUMENTS%", dir: env.Documents},
		{token: "%APPDATA%", dir: env.AppData},
		{token: "%LOCALAPPDATA%", dir: env.LocalAppData},
		{token: "%LOCALLOW%", dir: env.LocalLow},
		{token: "%SAVED_GAMES%", dir: env.SavedGames},
		{token: "%PUBLIC_DOCUMENTS%", dir: env.PublicDocuments},
		{token: "%PROGRAMDATA%", dir: env.ProgramData},
	}
	out := make([]portableTokenMapping, 0, len(raw))
	for _, m := range raw {
		trimmed := strings.TrimSpace(m.dir)
		if trimmed == "" {
			continue
		}
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			continue
		}
		out = append(out, portableTokenMapping{
			token: m.token,
			dir:   filepath.Clean(abs),
		})
	}
	// Longest prefix first so %GAME_DIR% nested inside %DOCUMENTS% folds to %GAME_DIR%.
	sort.SliceStable(out, func(i, j int) bool {
		return len(out[i].dir) > len(out[j].dir)
	})
	return out
}

// FoldPortableSavePath folds rawPath against %GAME_DIR%, %DOCUMENTS%, %APPDATA%, and %LOCALAPPDATA%.
// Returns empty string if no portable root matches.
func FoldPortableSavePath(rawPath, installPath string, env *PortablePathEnv) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return ""
	}
	resolvedEnv := resolvePortableEnv(env)
	if hasPortableToken(trimmed) {
		return trimmed
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return ""
	}
	cleanTarget := filepath.Clean(abs)
	lowerTarget := strings.ToLower(cleanTarget)
	sep := strings.ToLower(string(filepath.Separator))

	for _, m := range buildPortableMappings(installPath, resolvedEnv) {
		lowerBase := strings.ToLower(m.dir)
		if lowerTarget == lowerBase {
			return m.token
		}
		if strings.HasPrefix(lowerTarget, lowerBase+sep) {
			suffix := cleanTarget[len(m.dir):]
			return m.token + suffix
		}
	}
	return ""
}

// ExpandPortableSavePath expands %GAME_DIR%, %DOCUMENTS%, %APPDATA%, and %LOCALAPPDATA% placeholders.
// Returns empty string if a required token cannot be resolved (for example missing installPath).
func ExpandPortableSavePath(rawOrPortable, installPath string, env *PortablePathEnv) string {
	trimmed := strings.TrimSpace(rawOrPortable)
	if trimmed == "" {
		return ""
	}
	resolvedEnv := resolvePortableEnv(env)
	tokens := []struct {
		token string
		dir   string
	}{
		{"%GAME_DIR%", strings.TrimSpace(installPath)},
		{"%DOCUMENTS%", strings.TrimSpace(resolvedEnv.Documents)},
		{"%APPDATA%", strings.TrimSpace(resolvedEnv.AppData)},
		{"%LOCALAPPDATA%", strings.TrimSpace(resolvedEnv.LocalAppData)},
		{"%LOCALLOW%", strings.TrimSpace(resolvedEnv.LocalLow)},
		{"%SAVED_GAMES%", strings.TrimSpace(resolvedEnv.SavedGames)},
		{"%PUBLIC_DOCUMENTS%", strings.TrimSpace(resolvedEnv.PublicDocuments)},
		{"%PROGRAMDATA%", strings.TrimSpace(resolvedEnv.ProgramData)},
	}
	upper := strings.ToUpper(trimmed)
	for _, tk := range tokens {
		if upper == tk.token {
			if tk.dir == "" {
				return ""
			}
			return filepath.Clean(tk.dir)
		}
		if strings.HasPrefix(upper, tk.token+`\`) || strings.HasPrefix(upper, tk.token+`/`) {
			if tk.dir == "" {
				return ""
			}
			rel := filepath.FromSlash(strings.TrimLeft(trimmed[len(tk.token):], `\/`))
			if !filepath.IsLocal(rel) || rel == "." {
				return ""
			}
			return filepath.Join(tk.dir, rel)
		}
	}
	return trimmed
}

func hasPortableToken(p string) bool {
	upper := strings.ToUpper(strings.TrimSpace(p))
	for _, tk := range []string{
		"%GAME_DIR%",
		"%DOCUMENTS%",
		"%APPDATA%",
		"%LOCALAPPDATA%",
		"%LOCALLOW%",
		"%SAVED_GAMES%",
		"%PUBLIC_DOCUMENTS%",
		"%PROGRAMDATA%",
	} {
		if upper == tk || strings.HasPrefix(upper, tk+`\`) || strings.HasPrefix(upper, tk+`/`) {
			return true
		}
	}
	return false
}

// SaveBackupRoot returns the directory storing save backups for a given game.
// gameID must be a single local path component so backups can never escape save-backups.
func SaveBackupRoot(userDataPath, gameID string) (string, error) {
	if strings.TrimSpace(userDataPath) == "" || strings.TrimSpace(gameID) == "" {
		return "", domain.NewError(domain.ErrValidation, "缺少游戏存档备份位置")
	}
	if !isSinglePathComponent(gameID) {
		return "", domain.NewError(domain.ErrPathInvalid, "游戏 ID 含有非法路径字符")
	}
	return filepath.Join(userDataPath, "library", "save-backups", gameID), nil
}

// isSinglePathComponent reports whether name is exactly one local path element
// (rejects "", ".", "..", separators, drive/UNC prefixes, and reserved device names).
func isSinglePathComponent(name string) bool {
	return name != "." && filepath.IsLocal(name) && filepath.Base(name) == name
}

// NormalizeSavePaths deduplicates save directory paths case-insensitively.
func NormalizeSavePaths(savePaths []string) ([]string, error) {
	seen := make(map[string]struct{}, len(savePaths))
	var out []string
	for _, raw := range savePaths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return nil, domain.WrapError(domain.ErrPathInvalid, "save-path", "存档路径无效", raw, err)
		}
		key := strings.ToLower(filepath.Clean(abs))
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, abs)
	}
	return out, nil
}

func expandAndNormalizeSavePaths(savePaths []string, installPath string, env *PortablePathEnv) ([]string, error) {
	expanded := make([]string, 0, len(savePaths))
	for _, raw := range savePaths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		exp := ExpandPortableSavePath(trimmed, installPath, env)
		if exp == "" {
			return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("无法展开便携存档路径：%s", trimmed))
		}
		expanded = append(expanded, exp)
	}
	return NormalizeSavePaths(expanded)
}

type saveSourceInfo struct {
	path   string
	isFile bool
}

func requireExistingSaveSources(savePaths []string) ([]saveSourceInfo, error) {
	paths, err := NormalizeSavePaths(savePaths)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, domain.NewError(domain.ErrValidation, "请先添加至少一个存档位置")
	}
	out := make([]saveSourceInfo, 0, len(paths))
	for _, src := range paths {
		st, err := os.Stat(src)
		if err != nil || (!st.IsDir() && !st.Mode().IsRegular()) {
			return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("存档位置不可用：%s", src))
		}
		out = append(out, saveSourceInfo{
			path:   src,
			isFile: !st.IsDir(),
		})
	}
	return out, nil
}

func makeBackupID(now time.Time) string {
	stamp := strings.NewReplacer(":", "-", ".", "-").Replace(now.UTC().Format("2006-01-02T15-04-05.000Z"))
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	return stamp + "-" + hex.EncodeToString(rnd[:])
}

// CreateSaveBackup snapshots every configured save directory or file and writes manifest.json atomically.
func CreateSaveBackup(userDataPath, gameID string, savePaths []string, reason string, now time.Time) (domain.SaveBackup, error) {
	return CreateSaveBackupWithOptions(userDataPath, gameID, savePaths, SaveBackupOptions{Reason: reason}, now)
}

// CreateSaveBackupWithOptions snapshots save paths, automatically folding PortablePath placeholders
// and storing optional Pinned/Note metadata.
func CreateSaveBackupWithOptions(userDataPath, gameID string, savePaths []string, opts SaveBackupOptions, now time.Time) (domain.SaveBackup, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	reason := strings.TrimSpace(opts.Reason)
	if reason == "" {
		reason = "manual"
	}
	expandedPaths, err := expandAndNormalizeSavePaths(savePaths, opts.InstallPath, opts.Env)
	if err != nil {
		return domain.SaveBackup{}, err
	}
	sources, err := requireExistingSaveSources(expandedPaths)
	if err != nil {
		return domain.SaveBackup{}, err
	}
	root, err := SaveBackupRoot(userDataPath, gameID)
	if err != nil {
		return domain.SaveBackup{}, err
	}

	for _, src := range sources {
		if pathWithinDir(root, src.path) || pathWithinDir(src.path, root) {
			return domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "存档路径与备份仓库重叠，请编辑存档路径并选择实际的游戏存档目录。")
		}
	}
	id := makeBackupID(now)
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return domain.SaveBackup{}, domain.WrapError(domain.ErrIO, "backup-mkdir", "无法创建存档备份目录", dir, err)
	}

	manifestSources := make([]domain.SaveBackupSource, 0, len(sources))
	for i, src := range sources {
		snapName := strconv.Itoa(i)
		dst := filepath.Join(dir, snapName)
		if src.isFile {
			if err := copySingleFile(src.path, dst); err != nil {
				_ = os.RemoveAll(dir)
				return domain.SaveBackup{}, domain.WrapError(domain.ErrIO, "backup-copy", "复制存档文件失败", src.path, err)
			}
		} else if err := copyDirRecursive(src.path, dst); err != nil {
			_ = os.RemoveAll(dir)
			return domain.SaveBackup{}, domain.WrapError(domain.ErrIO, "backup-copy", "复制存档目录失败", src.path, err)
		}
		manifestSources = append(manifestSources, domain.SaveBackupSource{
			Path:         src.path,
			PortablePath: FoldPortableSavePath(src.path, opts.InstallPath, opts.Env),
			Snapshot:     snapName,
			IsFile:       src.isFile,
		})
	}

	if reason == "archive" {
		hasFile := false
		if err := filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type().IsRegular() {
				hasFile = true
				return fs.SkipAll
			}
			return nil
		}); err != nil || !hasFile {
			_ = os.RemoveAll(dir)
			if err != nil {
				return domain.SaveBackup{}, domain.WrapError(domain.ErrIO, "archive-verify", "无法核对本次快照，未封存或移动游戏。请检查备份目录权限。", dir, err)
			}
			return domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "配置的存档位置没有文件，本次未封存或移动游戏。要保留进度，请选实际含有存档文件的位置；只封存记录则先清空存档路径并取消锁定。")
		}
	}

	backup := domain.SaveBackup{
		ID:        id,
		CreatedAt: now.UTC().Format(time.RFC3339Nano),
		Reason:    reason,
		Pinned:    opts.Pinned,
		Note:      strings.TrimSpace(opts.Note),
		Sources:   manifestSources,
		Directory: dir,
	}
	if err := writeManifestAtomic(dir, backup); err != nil {
		_ = os.RemoveAll(dir)
		return domain.SaveBackup{}, err
	}
	return backup, nil
}

// ListSaveBackups returns valid save backup manifests for gameID ordered newest first.
func ListSaveBackups(userDataPath, gameID string) ([]domain.SaveBackup, error) {
	root, err := SaveBackupRoot(userDataPath, gameID)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, domain.WrapError(domain.ErrIO, "backup-list", "读取存档备份目录失败", root, err)
	}

	var backups []domain.SaveBackup
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		b, ok := readManifest(dir)
		if !ok {
			continue
		}
		backups = append(backups, b)
	}
	sort.Slice(backups, func(i, j int) bool {
		return backups[i].CreatedAt > backups[j].CreatedAt
	})
	return backups, nil
}

func readManifest(dir string) (domain.SaveBackup, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return domain.SaveBackup{}, false
	}
	var b domain.SaveBackup
	if err := json.Unmarshal(raw, &b); err != nil {
		return domain.SaveBackup{}, false
	}
	if b.ID == "" || b.Sources == nil {
		return domain.SaveBackup{}, false
	}
	b.Directory = dir
	return b, true
}

// PinSaveBackup updates the Pinned flag and Note of an existing backup manifest atomically.
func PinSaveBackup(userDataPath, gameID, backupID string, pinned bool, note string) (domain.SaveBackup, error) {
	if !isSinglePathComponent(backupID) {
		return domain.SaveBackup{}, domain.NewError(domain.ErrPathInvalid, "备份 ID 非法")
	}
	root, err := SaveBackupRoot(userDataPath, gameID)
	if err != nil {
		return domain.SaveBackup{}, err
	}
	dir := filepath.Join(root, backupID)
	b, ok := readManifest(dir)
	if !ok {
		return domain.SaveBackup{}, domain.NewError(domain.ErrNotFound, "未找到所选存档备份")
	}
	b.Pinned = pinned
	b.Note = strings.TrimSpace(note)
	if err := writeManifestAtomic(dir, b); err != nil {
		return domain.SaveBackup{}, err
	}
	return b, nil
}

// DeleteSaveBackup removes a single save backup directory for gameID.
func DeleteSaveBackup(userDataPath, gameID, backupID string) error {
	if !isSinglePathComponent(backupID) {
		return domain.NewError(domain.ErrPathInvalid, "备份 ID 非法")
	}
	root, err := SaveBackupRoot(userDataPath, gameID)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, backupID)
	if _, ok := readManifest(dir); !ok {
		return domain.NewError(domain.ErrNotFound, "未找到所选存档备份")
	}
	if err := os.RemoveAll(dir); err != nil {
		return domain.WrapError(domain.ErrIO, "backup-delete", "删除存档备份失败", dir, err)
	}
	return nil
}

// PruneSaveBackups deletes oldest unpinned backups beyond maxKeep. Pinned backups are never deleted.
func PruneSaveBackups(userDataPath, gameID string, maxKeep int) (int, error) {
	if maxKeep <= 0 {
		return 0, nil
	}
	backups, err := ListSaveBackups(userDataPath, gameID)
	if err != nil {
		return 0, err
	}
	unpinnedKept := 0
	deleted := 0
	for _, b := range backups {
		if b.Pinned {
			continue
		}
		unpinnedKept++
		if unpinnedKept <= maxKeep {
			continue
		}
		if err := os.RemoveAll(b.Directory); err != nil {
			return deleted, domain.WrapError(domain.ErrIO, "backup-prune", "清理旧存档备份失败", b.Directory, err)
		}
		deleted++
	}
	return deleted, nil
}

// RestoreSaveBackup validates source path parity, snapshots existing targets ("before-restore"),
// creates missing target directories if needed, and restores the chosen backup.
func RestoreSaveBackup(userDataPath, gameID string, savePaths []string, backupID string, now time.Time) (backup domain.SaveBackup, preRestore domain.SaveBackup, err error) {
	return RestoreSaveBackupWithOptions(userDataPath, gameID, savePaths, backupID, RestoreSaveOptions{}, now)
}

// RestoreSaveBackupWithOptions restores backupID, expanding PortablePath against opts.InstallPath
// when rebinding after reinstall/drive move, creating missing target folders with os.MkdirAll,
// and still creating a mandatory "before-restore" backup whenever target files already exist.
func RestoreSaveBackupWithOptions(
	userDataPath, gameID string,
	savePaths []string,
	backupID string,
	opts RestoreSaveOptions,
	now time.Time,
) (backup domain.SaveBackup, preRestore domain.SaveBackup, err error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	backups, err := ListSaveBackups(userDataPath, gameID)
	if err != nil {
		return domain.SaveBackup{}, domain.SaveBackup{}, err
	}
	var found *domain.SaveBackup
	for i := range backups {
		if backups[i].ID == backupID {
			found = &backups[i]
			break
		}
	}
	if found == nil {
		return domain.SaveBackup{}, domain.SaveBackup{}, domain.NewError(domain.ErrNotFound, "未找到所选存档备份")
	}

	targetPaths, err := expandAndNormalizeSavePaths(savePaths, opts.InstallPath, opts.Env)
	if err != nil {
		return domain.SaveBackup{}, domain.SaveBackup{}, err
	}
	if len(targetPaths) == 0 {
		return domain.SaveBackup{}, domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "请先在编辑资料中选择要恢复的本机存档位置；封存的作品可先仅重绑路径。")
	}

	pairs, err := matchBackupSourcesToTargets(found.Sources, targetPaths, opts, found.Reason == "before-restore")
	if err != nil {
		return domain.SaveBackup{}, domain.SaveBackup{}, err
	}
	for i, p := range pairs {
		if filepath.Dir(p.target) == p.target || pathWithinDir(userDataPath, p.target) || pathWithinDir(p.target, userDataPath) {
			return domain.SaveBackup{}, domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "存档目标不能是磁盘根目录，也不能与启动器数据目录重叠；请在编辑资料中选择具体的存档目录或文件。")
		}
		for _, other := range pairs[:i] {
			if pathWithinDir(p.target, other.target) || pathWithinDir(other.target, p.target) {
				return domain.SaveBackup{}, domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "存档路径互相包含，请只保留上层存档目录后重建备份，或分开手动恢复。")
			}
		}
	}

	for _, s := range found.Sources {
		snapPath := filepath.Join(found.Directory, s.Snapshot)
		st, statErr := os.Lstat(snapPath)
		if statErr != nil || (s.IsFile && !st.Mode().IsRegular()) || (!s.IsFile && !st.IsDir()) {
			return domain.SaveBackup{}, domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "备份文件不完整，已停止恢复")
		}
	}

	// Build a pre-restore snapshot for any target that already exists on disk.
	var existingTargets []string
	for _, p := range pairs {
		st, statErr := os.Lstat(p.target)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return domain.SaveBackup{}, domain.SaveBackup{}, domain.WrapError(domain.ErrIO, "restore-stat", "检查目标存档位置失败", p.target, statErr)
		}
		if p.source.IsFile && !st.Mode().IsRegular() {
			return domain.SaveBackup{}, domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "当前存档位置类型（文件/目录）与该备份不一致，请确认后再恢复")
		}
		if !p.source.IsFile && !st.IsDir() {
			return domain.SaveBackup{}, domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "当前存档位置类型（文件/目录）与该备份不一致，请确认后再恢复")
		}
		existingTargets = append(existingTargets, p.target)
	}

	var pre domain.SaveBackup
	if len(existingTargets) > 0 {
		pre, err = CreateSaveBackupWithOptions(userDataPath, gameID, existingTargets, SaveBackupOptions{
			Reason:      "before-restore",
			InstallPath: opts.InstallPath,
			Env:         opts.Env,
		}, now)
		if err != nil {
			return domain.SaveBackup{}, domain.SaveBackup{}, err
		}
	}

	if err := replaceSaveTargets(found.Directory, pairs, pre); err != nil {
		return domain.SaveBackup{}, pre, err
	}
	return *found, pre, nil
}

// All staged copies live on the target volume. Nothing is removed from a live
// save directory until every copy has finished, and originals are renamed, not cleared.
func replaceSaveTargets(snapshotDir string, pairs []matchedRestorePair, pre domain.SaveBackup) error {
	type stagedSave struct {
		target, work         string
		old, installed, keep bool
	}
	stages := make([]stagedSave, 0, len(pairs))
	defer func() {
		for _, s := range stages {
			if !s.keep {
				_ = os.RemoveAll(s.work)
			}
		}
	}()
	fail := func(path string, cause error, duringCommit bool) error {
		var recovery []string
		for i := len(stages) - 1; i >= 0; i-- {
			s := &stages[i]
			if s.installed {
				if err := os.Rename(s.target, filepath.Join(s.work, "restored")); err != nil {
					s.keep = true
					recovery = append(recovery, fmt.Sprintf("%s（回滚工作目录：%s；%v）", s.target, s.work, err))
					continue
				}
			}
			if s.old {
				if err := os.Rename(filepath.Join(s.work, "original"), s.target); err != nil {
					s.keep = true
					recovery = append(recovery, fmt.Sprintf("%s（原件：%s；%v）", s.target, filepath.Join(s.work, "original"), err))
				}
			}
		}
		message := "恢复未写入存档。"
		if duringCommit {
			message = "恢复未完成，已经撤回本次替换。"
		}
		if len(recovery) > 0 {
			message = "自动回滚未完成，先不要启动游戏或再次恢复。请关闭占用存档的程序，按以下位置核对并取回原件：" + strings.Join(recovery, "；") + "。"
		} else {
			message += "请关闭游戏，检查可用磁盘空间和目标目录写入权限后重试。"
		}
		if pre.ID != "" {
			message += " 恢复前快照：" + pre.Directory + "。"
		}
		return domain.WrapError(domain.ErrIO, "restore-replace", message+" 出错位置："+path+"："+cause.Error(), path, cause)
	}
	for _, p := range pairs {
		parent := filepath.Dir(p.target)
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return fail(parent, err, false)
		}
		work, err := os.MkdirTemp(parent, ".gal-restore-")
		if err != nil {
			return fail(parent, err, false)
		}
		stages = append(stages, stagedSave{target: p.target, work: work})
		src := filepath.Join(snapshotDir, p.source.Snapshot)
		dst := filepath.Join(work, "next")
		if p.source.IsFile {
			err = copySingleFile(src, dst)
		} else {
			err = copyDirRecursive(src, dst)
		}
		if err != nil {
			return fail(p.target, err, false)
		}
	}
	previouslyPresent := make(map[string]bool, len(pre.Sources))
	for _, source := range pre.Sources {
		previouslyPresent[filepath.Clean(source.Path)] = true
	}
	for i := range stages {
		s := &stages[i]
		_, err := os.Lstat(s.target)
		if err != nil && !os.IsNotExist(err) {
			return fail(s.target, err, true)
		}
		if (err == nil) != previouslyPresent[filepath.Clean(s.target)] {
			return fail(s.target, fmt.Errorf("目标在备份后已发生变化"), true)
		}
		if err == nil {
			if err := os.Rename(s.target, filepath.Join(s.work, "original")); err != nil {
				return fail(s.target, err, true)
			}
			s.old = true
		}
		if err := os.Rename(filepath.Join(s.work, "next"), s.target); err != nil {
			return fail(s.target, err, true)
		}
		s.installed = true
	}
	return nil
}

type matchedRestorePair struct {
	target string
	source domain.SaveBackupSource
}

func matchBackupSourcesToTargets(
	sources []domain.SaveBackupSource,
	targetPaths []string,
	opts RestoreSaveOptions,
	allowSubset bool,
) ([]matchedRestorePair, error) {
	if len(sources) == 0 || len(sources) > len(targetPaths) || (!allowSubset && len(sources) != len(targetPaths)) {
		return nil, domain.NewError(domain.ErrValidation, "当前存档位置与该备份不一致，请确认后再恢复")
	}

	targetByKey := make(map[string]string, len(targetPaths))
	for _, tp := range targetPaths {
		targetByKey[strings.ToLower(filepath.Clean(tp))] = tp
	}

	pairs := make([]matchedRestorePair, 0, len(sources))
	usedTargets := make(map[string]bool, len(targetPaths))

	for _, s := range sources {
		if !isSinglePathComponent(s.Snapshot) {
			return nil, domain.NewError(domain.ErrPathInvalid, "备份清单中的快照路径非法，已停止恢复")
		}
		var candidateKeys []string
		if strings.TrimSpace(s.Path) != "" {
			if abs, err := filepath.Abs(s.Path); err == nil {
				candidateKeys = append(candidateKeys, strings.ToLower(filepath.Clean(abs)))
			}
		}
		if strings.TrimSpace(s.PortablePath) != "" {
			if exp := ExpandPortableSavePath(s.PortablePath, opts.InstallPath, opts.Env); exp != "" {
				if abs, err := filepath.Abs(exp); err == nil {
					candidateKeys = append(candidateKeys, strings.ToLower(filepath.Clean(abs)))
				}
			}
		}
		if len(candidateKeys) == 0 {
			return nil, domain.NewError(domain.ErrPathInvalid, "备份中的存档路径无效")
		}

		var matchedTarget string
		for _, ck := range candidateKeys {
			if tp, ok := targetByKey[ck]; ok && !usedTargets[ck] {
				matchedTarget = tp
				usedTargets[ck] = true
				break
			}
		}
		if matchedTarget == "" {
			return nil, domain.NewError(domain.ErrValidation, "当前存档位置与该备份不一致，请确认后再恢复")
		}
		pairs = append(pairs, matchedRestorePair{
			target: matchedTarget,
			source: s,
		})
	}
	return pairs, nil
}

func writeManifestAtomic(dir string, manifest domain.SaveBackup) error {
	payload := manifest
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return domain.WrapError(domain.ErrIO, "manifest-marshal", "序列化存档清单失败", dir, err)
	}
	target := filepath.Join(dir, "manifest.json")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return domain.WrapError(domain.ErrIO, "manifest-write", "写入存档清单失败", tmp, err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return domain.WrapError(domain.ErrIO, "manifest-rename", "保存存档清单失败", target, err)
	}
	return nil
}

func copyDirRecursive(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("refusing to follow symlink in save path: %s", path)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copySingleFile(path, target)
	})
}

func copySingleFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
