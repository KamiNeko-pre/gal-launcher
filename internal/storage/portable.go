package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

// CopiedPortableAsset describes a single content-addressed image written during export.
type CopiedPortableAsset struct {
	Source   string `json:"source"`
	Relative string `json:"relative"`
	SHA256   string `json:"sha256"`
	Bytes    int64  `json:"bytes"`
}

// PortableExportReport summarizes a portable library + SHA256 asset bundle export.
type PortableExportReport struct {
	FilePath   string                `json:"filePath"`
	AssetDir   string                `json:"assetDir"`
	Copied     []CopiedPortableAsset `json:"copied"`
	Missing    []string              `json:"missing"`
	ExportedAt string                `json:"exportedAt"`
}

// PortableImportReport summarizes a portable library + asset bundle import.
type PortableImportReport struct {
	Document domain.LibraryDocument `json:"document"`
	Restored int                    `json:"restored"`
	Missing  []string               `json:"missing"`
}

// PortableBackupPreview summarizes the entity counts inside a portable backup or legacy games.json.
type PortableBackupPreview struct {
	GameCount      int `json:"gameCount"`
	BookshelfCount int `json:"bookshelfCount"`
	SessionCount   int `json:"sessionCount"`
}

// PreviewPortableBackup reads and validates a portable backup JSON file without mutating the repository.
func PreviewPortableBackup(backupJSONPath string) (PortableBackupPreview, error) {
	absBackup, err := filepath.Abs(backupJSONPath)
	if err != nil {
		return PortableBackupPreview{}, domain.WrapError(domain.ErrIO, "path", "无法解析备份路径", backupJSONPath, err)
	}
	raw, present, err := readFileStrict(absBackup, domain.ErrLibraryUnreadable)
	if err != nil {
		return PortableBackupPreview{}, err
	}
	if !present {
		return PortableBackupPreview{}, domain.NewError(domain.ErrNotFound, "找不到备份文件: "+absBackup)
	}
	doc, err := parseAndValidateLibraryJSON(raw, absBackup)
	if err != nil {
		return PortableBackupPreview{}, err
	}
	var sessions int
	for _, g := range doc.Games {
		sessions += len(g.Sessions)
	}
	return PortableBackupPreview{
		GameCount:      len(doc.Games),
		BookshelfCount: len(doc.Bookshelves),
		SessionCount:   sessions,
	}, nil
}

// FirstActiveGameForRestore reads only activity markers, not unrelated game metadata.
// A damaged game payload can still have a journal entry and must not be overwritten then.
func (r *Repository) FirstActiveGameForRestore(ctx context.Context) (string, error) {
	var name string
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT name FROM (
		SELECT COALESCE(NULLIF(title,''),id) AS name FROM games WHERE CASE WHEN json_valid(payload_json) THEN
			trim(COALESCE(json_extract(payload_json,'$.currentSessionId'),'')) <> '' OR
			trim(COALESCE(json_extract(payload_json,'$.currentSessionStartedAt'),'')) <> ''
			ELSE 0 END
		UNION ALL
		SELECT game_id AS name FROM play_session_journal
	) LIMIT 1),'')`).Scan(&name)
	return name, err
}

// SnapshotDatabase writes a standalone, crash-consistent SQLite copy of the live repository to destPath.
func (r *Repository) SnapshotDatabase(ctx context.Context, destPath string) error {
	if r == nil || r.db == nil {
		return domain.NewError(domain.ErrLibraryUnreadable, "当前数据库不可用，无法创建恢复前快照")
	}
	absDest, err := filepath.Abs(destPath)
	if err != nil {
		return domain.WrapError(domain.ErrIO, "snapshot-path", "无法解析快照保存路径", destPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(absDest), 0o755); err != nil {
		return domain.WrapError(domain.ErrIO, "snapshot-mkdir", "无法创建备份快照目录", absDest, err)
	}

	tmpPath := fmt.Sprintf("%s.tmp-%d", absDest, time.Now().UnixNano())
	_ = os.Remove(tmpPath)

	r.mu.Lock()
	defer r.mu.Unlock()
	escaped := strings.ReplaceAll(tmpPath, "'", "''")
	if _, err := r.db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s';", escaped)); err != nil {
		_ = os.Remove(tmpPath)
		return domain.WrapError(domain.ErrIO, "snapshot-vacuum", "保存恢复前数据库副本失败", absDest, err)
	}
	if err := os.Rename(tmpPath, absDest); err != nil {
		_ = os.Remove(tmpPath)
		return domain.WrapError(domain.ErrIO, "snapshot-rename", "写入恢复前数据库副本失败", absDest, err)
	}
	return nil
}

var allowedImageExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".webp": true,
	".bmp":  true,
}

func safeImageExt(path string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	if allowedImageExts[ext] {
		return ext
	}
	return ".jpg"
}

func assetDirectoryName(backupPath string) string {
	base := filepath.Base(backupPath)
	ext := filepath.Ext(base)
	return strings.TrimSuffix(base, ext) + ".assets"
}

func isRemoteOrDataURL(p string) bool {
	lower := strings.ToLower(strings.TrimSpace(p))
	return strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "data:") ||
		strings.HasPrefix(lower, "blob:")
}

func isAbsoluteOrDrivePath(p string) bool {
	if p == "" {
		return false
	}
	if filepath.IsAbs(p) {
		return true
	}
	return len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

// ExportPortableBackup writes a portable JSON backup plus content-addressed
// SHA256 asset copies in <name>.assets/. Same-filename images with different
// contents never collide. Machine-local preferences are never exported.
func (r *Repository) ExportPortableBackup(
	ctx context.Context,
	backupJSONPath string,
	now time.Time,
) (PortableExportReport, error) {
	if strings.TrimSpace(backupJSONPath) == "" {
		return PortableExportReport{}, domain.NewError(domain.ErrValidation, "导出路径不能为空")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	absBackup, err := filepath.Abs(backupJSONPath)
	if err != nil {
		return PortableExportReport{}, domain.WrapError(domain.ErrIO, "path", "无法解析导出路径", backupJSONPath, err)
	}
	backupDir := filepath.Dir(absBackup)
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return PortableExportReport{}, domain.WrapError(domain.ErrIO, "mkdir", "无法创建导出目录", backupDir, err)
	}

	games, err := r.ListGames(ctx)
	if err != nil {
		return PortableExportReport{}, err
	}
	shelves, err := r.ListBookshelves(ctx)
	if err != nil {
		return PortableExportReport{}, err
	}
	prefs, err := r.GetCollectionPreferences(ctx)
	if err != nil {
		return PortableExportReport{}, err
	}
	rev, err := r.GetLibraryRevision(ctx)
	if err != nil {
		return PortableExportReport{}, err
	}

	assetSubDir := assetDirectoryName(absBackup)
	assetDir := filepath.Join(backupDir, assetSubDir)
	report := PortableExportReport{
		FilePath:   absBackup,
		AssetDir:   assetDir,
		Copied:     make([]CopiedPortableAsset, 0),
		Missing:    make([]string, 0),
		ExportedAt: nowISO(now),
	}

	// Cache per source path so a shared cover/background is hashed and copied once.
	bySource := make(map[string]string)
	stageAsset := func(source string) (string, error) {
		if source == "" || isRemoteOrDataURL(source) {
			return source, nil
		}
		if cached, ok := bySource[source]; ok {
			return cached, nil
		}
		if !isAbsoluteOrDrivePath(source) {
			bySource[source] = source
			return source, nil
		}
		info, err := os.Stat(source)
		if err != nil || info.IsDir() {
			report.Missing = append(report.Missing, source)
			bySource[source] = source
			return source, nil
		}

		hash, size, err := hashFileSHA256(source)
		if err != nil {
			return "", domain.WrapError(domain.ErrIO, "hash-asset", "计算图片校验和失败", source, err)
		}
		ext := safeImageExt(source)
		rel := filepath.ToSlash(filepath.Join(assetSubDir, hash+ext))
		dest := filepath.Join(backupDir, filepath.FromSlash(rel))

		if _, err := os.Stat(dest); os.IsNotExist(err) {
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return "", domain.WrapError(domain.ErrIO, "mkdir-assets", "创建导出素材目录失败", dest, err)
			}
			if err := copyFileAtomic(source, dest); err != nil {
				return "", domain.WrapError(domain.ErrIO, "copy-asset", "复制导出图片失败", dest, err)
			}
		}
		bySource[source] = rel
		report.Copied = append(report.Copied, CopiedPortableAsset{
			Source:   source,
			Relative: rel,
			SHA256:   hash,
			Bytes:    size,
		})
		return rel, nil
	}

	exportedGames := make([]domain.Game, len(games))
	for i, g := range games {
		next := g
		if next.CoverPath != "" {
			rel, err := stageAsset(next.CoverPath)
			if err != nil {
				return report, err
			}
			next.CoverPath = rel
		}
		if next.BackgroundPath != "" {
			rel, err := stageAsset(next.BackgroundPath)
			if err != nil {
				return report, err
			}
			next.BackgroundPath = rel
		}
		exportedGames[i] = next
	}

	doc := domain.LibraryDocument{
		App:                   "Gal Launcher",
		Version:               domain.CurrentLibraryVersion,
		Revision:              rev,
		ExportedAt:            report.ExportedAt,
		Games:                 exportedGames,
		Bookshelves:           shelves,
		CollectionPreferences: prefs,
	}

	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return report, domain.WrapError(domain.ErrValidation, "marshal-backup", "序列化便携备份失败", absBackup, err)
	}

	if err := writeVerifiedJSONFile(absBackup, raw); err != nil {
		return report, err
	}
	return report, nil
}

// ImportPortableBackup validates a portable JSON backup, restores SHA256
// content-addressed images into assetArchiveDir, and replaces repository contents
// inside a single SQLite transaction.
func (r *Repository) ImportPortableBackup(
	ctx context.Context,
	backupJSONPath string,
	assetArchiveDir string,
) (PortableImportReport, error) {
	var report PortableImportReport
	absBackup, err := filepath.Abs(backupJSONPath)
	if err != nil {
		return report, domain.WrapError(domain.ErrIO, "path", "无法解析备份路径", backupJSONPath, err)
	}
	raw, present, err := readFileStrict(absBackup, domain.ErrLibraryUnreadable)
	if err != nil {
		return report, err
	}
	if !present {
		return report, domain.NewError(domain.ErrNotFound, "找不到备份文件: "+absBackup)
	}

	doc, err := parseAndValidateLibraryJSON(raw, absBackup)
	if err != nil {
		return report, err
	}

	backupDir := filepath.Dir(absBackup)
	absArchive, err := filepath.Abs(assetArchiveDir)
	if err != nil {
		return report, domain.WrapError(domain.ErrIO, "archive-path", "无法解析素材目录", assetArchiveDir, err)
	}

	report.Missing = make([]string, 0)
	resolvedCache := make(map[string]string)

	resolveAsset := func(val string) (string, error) {
		if val == "" || isRemoteOrDataURL(val) {
			return val, nil
		}
		if cached, ok := resolvedCache[val]; ok {
			return cached, nil
		}
		var sourcePath string
		if isAbsoluteOrDrivePath(val) {
			sourcePath = val
		} else {
			cleaned := filepath.Clean(filepath.FromSlash(val))
			candidate := filepath.Join(backupDir, cleaned)
			relCheck, relErr := filepath.Rel(backupDir, candidate)
			if relErr != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
				report.Missing = append(report.Missing, val)
				resolvedCache[val] = ""
				return "", nil
			}
			sourcePath = candidate
		}

		info, statErr := os.Stat(sourcePath)
		if statErr != nil || info.IsDir() {
			report.Missing = append(report.Missing, val)
			resolvedCache[val] = ""
			return "", nil
		}

		hash, _, hashErr := hashFileSHA256(sourcePath)
		if hashErr != nil {
			return "", domain.WrapError(domain.ErrIO, "hash-import-asset", "读取备份图片失败", sourcePath, hashErr)
		}
		dest := filepath.Join(absArchive, hash+safeImageExt(sourcePath))
		if _, err := os.Stat(dest); os.IsNotExist(err) {
			if err := os.MkdirAll(absArchive, 0o755); err != nil {
				return "", domain.WrapError(domain.ErrIO, "mkdir-archive", "创建素材归档目录失败", absArchive, err)
			}
			if err := copyFileAtomic(sourcePath, dest); err != nil {
				return "", domain.WrapError(domain.ErrIO, "copy-import-asset", "恢复图片素材失败", dest, err)
			}
		}
		report.Restored++
		resolvedCache[val] = dest
		return dest, nil
	}

	for i := range doc.Games {
		if doc.Games[i].CoverPath != "" {
			p, err := resolveAsset(doc.Games[i].CoverPath)
			if err != nil {
				return report, err
			}
			doc.Games[i].CoverPath = p
		}
		if doc.Games[i].BackgroundPath != "" {
			p, err := resolveAsset(doc.Games[i].BackgroundPath)
			if err != nil {
				return report, err
			}
			doc.Games[i].BackgroundPath = p
		}
	}

	if err := r.withTx(ctx, func(tx *sql.Tx) error {
		return applyDocumentTx(tx, doc)
	}); err != nil {
		return report, err
	}

	report.Document = doc
	return report, nil
}

func hashFileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := out.Name()
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	_ = os.Chmod(tmp, 0o644)
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func writeVerifiedJSONFile(target string, data []byte) error {
	out, err := os.CreateTemp(filepath.Dir(target), filepath.Base(target)+".*.tmp")
	if err != nil {
		return domain.WrapError(domain.ErrLibraryWriteFailed, "write-tmp", "创建临时文件失败", target, err)
	}
	tmp := out.Name()
	_, writeErr := out.Write(data)
	closeErr := out.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		cause := writeErr
		if cause == nil {
			cause = closeErr
		}
		return domain.WrapError(domain.ErrLibraryWriteFailed, "write-tmp", "写入临时文件失败", target, cause)
	}
	_ = os.Chmod(tmp, 0o644)
	staged, err := os.ReadFile(tmp)
	if err != nil || string(staged) != string(data) {
		_ = os.Remove(tmp)
		return domain.WrapError(domain.ErrLibraryWriteFailed, "verify-mismatch", "写入校验失败，原文件未替换", target, err)
	}
	var check any
	if err := json.Unmarshal(staged, &check); err != nil {
		_ = os.Remove(tmp)
		return domain.WrapError(domain.ErrLibraryWriteFailed, "verify-unparseable", "JSON 校验失败，原文件未替换", target, err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return domain.WrapError(domain.ErrLibraryWriteFailed, "rename", "替换目标文件失败", target, err)
	}
	return nil
}
