package sync

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/launcher"
)

const maxBackupZipBytes int64 = 512 * 1024 * 1024

func isSingleComponent(name string) bool {
	return name != "" && name != "." && filepath.IsLocal(name) && filepath.Base(name) == name
}

// PackSaveBackupZip packages manifest.json and all snapshot files of backup into a zip byte slice.
func PackSaveBackupZip(backup domain.SaveBackup) ([]byte, error) {
	return packSaveBackupZip(backup, maxBackupZipBytes)
}

func packSaveBackupZip(backup domain.SaveBackup, limit int64) ([]byte, error) {
	if strings.TrimSpace(backup.Directory) == "" || !isSingleComponent(backup.ID) {
		return nil, domain.NewError(domain.ErrValidation, "存档备份结构不完整，无法打包")
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	portableManifest := backup
	portableManifest.Directory = ""
	manifestBytes, err := json.MarshalIndent(portableManifest, "", "  ")
	if err != nil {
		_ = zw.Close()
		return nil, err
	}
	remaining := limit - int64(len(manifestBytes))
	if remaining < 0 {
		_ = zw.Close()
		return nil, backupTooLarge()
	}
	mw, err := zw.Create("manifest.json")
	if err != nil {
		_ = zw.Close()
		return nil, err
	}
	if _, err := mw.Write(manifestBytes); err != nil {
		_ = zw.Close()
		return nil, err
	}

	for _, src := range backup.Sources {
		if !isSingleComponent(src.Snapshot) {
			_ = zw.Close()
			return nil, domain.NewError(domain.ErrPathInvalid, "备份快照名称非法")
		}
		srcPath := filepath.Join(backup.Directory, src.Snapshot)
		st, err := os.Stat(srcPath)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if st.Mode().IsRegular() {
			if err := addFileToZip(zw, srcPath, src.Snapshot, &remaining); err != nil {
				_ = zw.Close()
				return nil, err
			}
			continue
		}
		if err := filepath.WalkDir(srcPath, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("refusing symlink in backup snapshot: %s", p)
			}
			rel, err := filepath.Rel(srcPath, p)
			if err != nil {
				return err
			}
			if rel == "." {
				return nil
			}
			zipName := path.Join(src.Snapshot, filepath.ToSlash(rel))
			if d.IsDir() {
				_, err := zw.Create(zipName + "/")
				return err
			}
			return addFileToZip(zw, p, zipName, &remaining)
		}); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	if int64(buf.Len()) > limit {
		return nil, backupTooLarge()
	}
	return buf.Bytes(), nil
}

func backupTooLarge() error {
	return domain.NewError(domain.ErrValidation, "存档包超过 512 MiB 同步上限")
}

func addFileToZip(zw *zip.Writer, filePath, zipName string, remaining *int64) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() > *remaining {
		return backupTooLarge()
	}
	w, err := zw.Create(zipName)
	if err != nil {
		return err
	}
	n, err := io.Copy(w, io.LimitReader(f, *remaining+1))
	if err != nil {
		return err
	}
	*remaining -= n
	if *remaining < 0 {
		return backupTooLarge()
	}
	return nil
}

// UnpackSaveBackupZip validates every zip entry against Zip Slip traversal and extracts into destDir.
func UnpackSaveBackupZip(data []byte, destDir string) (domain.SaveBackup, error) {
	if int64(len(data)) > maxBackupZipBytes {
		return domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "云端存档包体积超出上限")
	}
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return domain.SaveBackup{}, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return domain.SaveBackup{}, fmt.Errorf("解析存档压缩包失败: %w", err)
	}

	stageDir := absDest + ".unpacking"
	_ = os.RemoveAll(stageDir)
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return domain.SaveBackup{}, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stageDir)
		}
	}()

	var totalWritten int64
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return domain.SaveBackup{}, domain.NewError(domain.ErrPathInvalid, "存档压缩包包含非法符号链接")
		}
		targetPath, err := validateZipEntryPath(stageDir, f.Name)
		if err != nil {
			return domain.SaveBackup{}, err
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(strings.ReplaceAll(f.Name, "\\", "/"), "/") {
			if err := os.MkdirAll(targetPath, 0o755); err != nil {
				return domain.SaveBackup{}, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return domain.SaveBackup{}, err
		}
		rc, err := f.Open()
		if err != nil {
			return domain.SaveBackup{}, err
		}
		out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return domain.SaveBackup{}, err
		}
		remaining := maxBackupZipBytes - totalWritten
		n, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		_ = rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return domain.SaveBackup{}, copyErr
		}
		if closeErr != nil {
			return domain.SaveBackup{}, closeErr
		}
		totalWritten += n
		if totalWritten > maxBackupZipBytes {
			return domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "云端存档解压体积超出上限")
		}
	}

	rawManifest, err := os.ReadFile(filepath.Join(stageDir, "manifest.json"))
	if err != nil {
		return domain.SaveBackup{}, fmt.Errorf("存档压缩包缺少 manifest.json: %w", err)
	}
	var manifest domain.SaveBackup
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		return domain.SaveBackup{}, fmt.Errorf("存档 manifest.json 无效: %w", err)
	}
	if !isSingleComponent(manifest.ID) || len(manifest.Sources) == 0 {
		return domain.SaveBackup{}, domain.NewError(domain.ErrValidation, "存档 manifest.json 字段不合法")
	}
	for _, s := range manifest.Sources {
		if !isSingleComponent(s.Snapshot) {
			return domain.SaveBackup{}, domain.NewError(domain.ErrPathInvalid, "存档快照路径非法")
		}
	}

	if err := os.MkdirAll(filepath.Dir(absDest), 0o755); err != nil {
		return domain.SaveBackup{}, err
	}
	if _, statErr := os.Stat(absDest); statErr == nil {
		if err := os.RemoveAll(absDest); err != nil {
			return domain.SaveBackup{}, err
		}
	}
	if err := os.Rename(stageDir, absDest); err != nil {
		return domain.SaveBackup{}, err
	}
	cleanup = false
	manifest.Directory = absDest
	return manifest, nil
}

func validateZipEntryPath(destRoot, rawEntryName string) (string, error) {
	if strings.TrimSpace(rawEntryName) == "" {
		return "", domain.NewError(domain.ErrPathInvalid, "压缩包存在空路径条目")
	}
	slashName := strings.ReplaceAll(rawEntryName, "\\", "/")
	if strings.HasPrefix(slashName, "/") || strings.Contains(slashName, ":") {
		return "", domain.NewError(domain.ErrPathInvalid, "检测到压缩包路径穿越风险（绝对路径/盘符）")
	}
	for _, seg := range strings.Split(slashName, "/") {
		if seg == ".." {
			return "", domain.NewError(domain.ErrPathInvalid, "检测到压缩包 Zip Slip 路径穿越")
		}
	}
	cleanSlash := strings.TrimSuffix(path.Clean(slashName), "/")
	relOS := filepath.FromSlash(cleanSlash)
	if cleanSlash == "" || cleanSlash == "." || !filepath.IsLocal(relOS) {
		return "", domain.NewError(domain.ErrPathInvalid, "检测到压缩包非法相对路径")
	}
	joined := filepath.Join(destRoot, relOS)
	rel, err := filepath.Rel(destRoot, joined)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", domain.NewError(domain.ErrPathInvalid, "检测到压缩包目录逃逸")
	}
	return joined, nil
}

// SyncGameBackups synchronizes local save backups for gameID against backend ("push", "pull", or "both").
func SyncGameBackups(
	ctx context.Context,
	backend SyncBackend,
	userDataPath, gameID, direction string,
) (domain.CloudSyncResult, error) {
	return SyncGameBackupsForGame(ctx, backend, userDataPath, domain.Game{ID: gameID}, direction)
}

// SyncGameBackupsForGame uses a stable remote namespace for independently imported Steam games.
// Pulls also consult the original local-ID namespace without deleting or renaming legacy objects.
func SyncGameBackupsForGame(ctx context.Context, backend SyncBackend, userDataPath string, game domain.Game, direction string) (domain.CloudSyncResult, error) {
	gameID := game.ID
	if backend == nil {
		return domain.CloudSyncResult{}, errors.New("未配置云同步后端")
	}
	if !isSingleComponent(gameID) {
		return domain.CloudSyncResult{}, domain.NewError(domain.ErrPathInvalid, "游戏 ID 非法")
	}
	dir := strings.ToLower(strings.TrimSpace(direction))
	if dir == "" {
		dir = "both"
	}
	if dir != "push" && dir != "pull" && dir != "both" {
		return domain.CloudSyncResult{}, domain.NewError(domain.ErrValidation, "不支持的同步方向: "+direction)
	}

	legacyPrefix := path.Join("games", gameID)
	prefix := legacyPrefix
	if game.SteamAppID > 0 {
		prefix = path.Join("steam-games", strconv.Itoa(game.SteamAppID))
	}
	remoteList, err := backend.List(ctx, prefix)
	if err != nil {
		return domain.CloudSyncResult{}, err
	}
	remoteByID := make(map[string]RemoteObject, len(remoteList))
	for _, obj := range remoteList {
		if strings.HasSuffix(strings.ToLower(obj.Name), ".zip") {
			id := strings.TrimSuffix(obj.Name, filepath.Ext(obj.Name))
			if isSingleComponent(id) {
				remoteByID[id] = obj
			}
		}
	}

	localBackups, err := launcher.ListSaveBackups(userDataPath, gameID)
	if err != nil {
		return domain.CloudSyncResult{}, err
	}
	localByID := make(map[string]domain.SaveBackup, len(localBackups))
	for _, b := range localBackups {
		localByID[b.ID] = b
	}

	res := domain.CloudSyncResult{
		OK:        true,
		Direction: dir,
	}

	if dir == "pull" || dir == "both" {
		root, err := launcher.SaveBackupRoot(userDataPath, gameID)
		if err != nil {
			return domain.CloudSyncResult{}, err
		}
		downloadPaths := make(map[string]string, len(remoteByID))
		for id, obj := range remoteByID {
			downloadPaths[id] = path.Join(prefix, obj.Name)
		}
		if legacyPrefix != prefix {
			old, err := backend.List(ctx, legacyPrefix)
			if err != nil {
				return res, err
			}
			for _, obj := range old {
				if !strings.HasSuffix(strings.ToLower(obj.Name), ".zip") {
					continue
				}
				id := strings.TrimSuffix(obj.Name, filepath.Ext(obj.Name))
				if _, exists := downloadPaths[id]; !exists && isSingleComponent(id) {
					downloadPaths[id] = path.Join(legacyPrefix, obj.Name)
				}
			}
		}
		for id, remotePath := range downloadPaths {
			if _, exists := localByID[id]; exists {
				res.Skipped++
				continue
			}
			rawZip, err := backend.Download(ctx, remotePath)
			if err != nil {
				return res, err
			}
			destDir := filepath.Join(root, id)
			unpacked, err := UnpackSaveBackupZip(rawZip, destDir)
			if err != nil {
				return res, err
			}
			if unpacked.ID != id {
				_ = os.RemoveAll(destDir)
				return res, domain.NewError(domain.ErrValidation, fmt.Sprintf("云端存档包 %s 清单 ID (%s) 与文件名不一致，已拒绝写入", remotePath, unpacked.ID))
			}
			localByID[unpacked.ID] = unpacked
			if path.Dir(remotePath) != prefix {
				localBackups = append(localBackups, unpacked)
			}
			res.Downloaded++
		}
	}

	if dir == "push" || dir == "both" {
		for _, b := range localBackups {
			if _, exists := remoteByID[b.ID]; exists {
				res.Skipped++
				continue
			}
			payload, err := PackSaveBackupZip(b)
			if err != nil {
				return res, err
			}
			if err := backend.Upload(ctx, path.Join(prefix, b.ID+".zip"), payload); err != nil {
				return res, err
			}
			res.Uploaded++
		}
	}

	updated, err := launcher.ListSaveBackups(userDataPath, gameID)
	if err == nil {
		res.Backups = updated
	}
	res.Message = fmt.Sprintf("同步完成：上传 %d 个，下载 %d 个，跳过 %d 个", res.Uploaded, res.Downloaded, res.Skipped)
	return res, nil
}
