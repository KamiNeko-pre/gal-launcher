package sync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/studio-b12/gowebdav"
)

// RemoteObject describes one object stored in a cloud sync backend.
type RemoteObject struct {
	Name    string
	Size    int64
	ModTime time.Time
}

// SyncBackend abstracts remote save-backup storage over local folders or WebDAV.
type SyncBackend interface {
	TestConnection(ctx context.Context) error
	List(ctx context.Context, prefix string) ([]RemoteObject, error)
	Upload(ctx context.Context, remotePath string, data []byte) error
	Download(ctx context.Context, remotePath string) ([]byte, error)
	Delete(ctx context.Context, remotePath string) error
}

// LocalFolderBackend stores zipped save backups inside a local or synced directory (e.g. OneDrive/Dropbox folder).
type LocalFolderBackend struct {
	root string
}

// NewLocalFolderBackend creates a SyncBackend rooted at dir.
func NewLocalFolderBackend(dir string) (*LocalFolderBackend, error) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return nil, errors.New("本地同步目录不能为空")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, fmt.Errorf("解析本地同步目录失败: %w", err)
	}
	return &LocalFolderBackend{root: filepath.Clean(abs)}, nil
}

func (b *LocalFolderBackend) resolveRel(remotePath string) (string, error) {
	cleanSlash := path.Clean(strings.ReplaceAll(strings.TrimSpace(remotePath), "\\", "/"))
	cleanSlash = strings.TrimLeft(cleanSlash, "/")
	if cleanSlash == "" || cleanSlash == "." || cleanSlash == ".." || strings.HasPrefix(cleanSlash, "../") {
		return "", fmt.Errorf("非法的同步相对路径: %q", remotePath)
	}
	relOS := filepath.FromSlash(cleanSlash)
	if !filepath.IsLocal(relOS) {
		return "", fmt.Errorf("非法的同步相对路径: %q", remotePath)
	}
	full := filepath.Join(b.root, relOS)
	relCheck, err := filepath.Rel(b.root, full)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("同步路径越界: %q", remotePath)
	}
	return full, nil
}

// TestConnection verifies the local sync directory exists or can be created and read.
func (b *LocalFolderBackend) TestConnection(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(b.root, 0o755); err != nil {
		return fmt.Errorf("无法创建或访问同步目录: %w", err)
	}
	if _, err := os.ReadDir(b.root); err != nil {
		return fmt.Errorf("无法读取同步目录: %w", err)
	}
	return nil
}

// List returns regular files inside prefix under the local sync root.
func (b *LocalFolderBackend) List(ctx context.Context, prefix string) ([]RemoteObject, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target := b.root
	if strings.TrimSpace(prefix) != "" {
		var err error
		target, err = b.resolveRel(prefix)
		if err != nil {
			return nil, err
		}
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]RemoteObject, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, RemoteObject{
			Name:    e.Name(),
			Size:    info.Size(),
			ModTime: info.ModTime().UTC(),
		})
	}
	return out, nil
}

// Upload atomically writes data to remotePath under the local sync root.
func (b *LocalFolderBackend) Upload(ctx context.Context, remotePath string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	full, err := b.resolveRel(remotePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Download reads remotePath from the local sync root.
func (b *LocalFolderBackend) Download(ctx context.Context, remotePath string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	full, err := b.resolveRel(remotePath)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(full)
}

// Delete removes remotePath from the local sync root.
func (b *LocalFolderBackend) Delete(ctx context.Context, remotePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	full, err := b.resolveRel(remotePath)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// WebDAVBackend stores zipped save backups on a WebDAV server via gowebdav.
type WebDAVBackend struct {
	rootURL string
	client  *gowebdav.Client
}

// NewWebDAVBackend creates a WebDAV sync backend, ensuring rootURL ends with '/'.
func NewWebDAVBackend(rawURL, username, password string, rt http.RoundTripper) (*WebDAVBackend, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("WebDAV 地址不能为空")
	}
	if !strings.HasPrefix(strings.ToLower(trimmed), "http://") && !strings.HasPrefix(strings.ToLower(trimmed), "https://") {
		return nil, errors.New("WebDAV 地址必须以 http:// 或 https:// 开头")
	}
	normalized := strings.TrimRight(trimmed, "/") + "/"
	cli := gowebdav.NewClient(normalized, strings.TrimSpace(username), password)
	cli.SetTimeout(30 * time.Second)
	if rt != nil {
		cli.SetTransport(rt)
	}
	return &WebDAVBackend{
		rootURL: normalized,
		client:  cli,
	}, nil
}

func cleanWebDAVRel(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return "", nil
	}
	cleanSlash := path.Clean(strings.ReplaceAll(trimmed, "\\", "/"))
	cleanSlash = strings.TrimLeft(cleanSlash, "/")
	if cleanSlash == "" || cleanSlash == "." {
		return "", nil
	}
	if cleanSlash == ".." || strings.HasPrefix(cleanSlash, "../") {
		return "", fmt.Errorf("非法的 WebDAV 相对路径: %q", p)
	}
	return cleanSlash, nil
}

func ensureWebDAVDir(cli *gowebdav.Client, relDir string) error {
	clean, err := cleanWebDAVRel(relDir)
	if err != nil || clean == "" {
		return err
	}
	// Many WebDAV servers (including Nutstore) return 403/405 when MKCOL hits an
	// already-existing or root directory; tolerate 403/405 during MkdirAll.
	err = cli.MkdirAll(clean, 0o755)
	if err != nil && (gowebdav.IsErrCode(err, http.StatusForbidden) || gowebdav.IsErrCode(err, http.StatusMethodNotAllowed)) {
		return nil
	}
	return err
}

// TestConnection verifies credentials and directory listing on the WebDAV root.
func (b *WebDAVBackend) TestConnection(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := b.client.ReadDir(""); err != nil {
		if gowebdav.IsErrCode(err, http.StatusNotFound) {
			if mkErr := ensureWebDAVDir(b.client, ""); mkErr != nil {
				return mkErr
			}
			_, err = b.client.ReadDir("")
		}
		if err != nil {
			return fmt.Errorf("WebDAV 连接失败: %w", err)
		}
	}
	return nil
}

// List enumerates regular files inside prefix on the WebDAV server.
func (b *WebDAVBackend) List(ctx context.Context, prefix string) ([]RemoteObject, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	clean, err := cleanWebDAVRel(prefix)
	if err != nil {
		return nil, err
	}
	infos, err := b.client.ReadDir(clean)
	if err != nil {
		if gowebdav.IsErrCode(err, http.StatusNotFound) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]RemoteObject, 0, len(infos))
	for _, info := range infos {
		if info.IsDir() {
			continue
		}
		out = append(out, RemoteObject{
			Name:    info.Name(),
			Size:    info.Size(),
			ModTime: info.ModTime().UTC(),
		})
	}
	return out, nil
}

// Upload creates parent directories (tolerating 403/405) and writes data to remotePath.
func (b *WebDAVBackend) Upload(ctx context.Context, remotePath string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := cleanWebDAVRel(remotePath)
	if err != nil || clean == "" {
		return fmt.Errorf("非法的 WebDAV 目标路径: %q", remotePath)
	}
	if dir := path.Dir(clean); dir != "." && dir != "" {
		if err := ensureWebDAVDir(b.client, dir); err != nil {
			return err
		}
	}
	return b.client.WriteStreamWithLength(clean, bytes.NewReader(data), int64(len(data)), 0o644)
}

// Download fetches remotePath from the WebDAV server.
func (b *WebDAVBackend) Download(ctx context.Context, remotePath string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	clean, err := cleanWebDAVRel(remotePath)
	if err != nil || clean == "" {
		return nil, fmt.Errorf("非法的 WebDAV 目标路径: %q", remotePath)
	}
	rc, err := b.client.ReadStream(clean)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxBackupZipBytes+1))
}

// Delete removes remotePath from the WebDAV server.
func (b *WebDAVBackend) Delete(ctx context.Context, remotePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := cleanWebDAVRel(remotePath)
	if err != nil || clean == "" {
		return fmt.Errorf("非法的 WebDAV 目标路径: %q", remotePath)
	}
	err = b.client.Remove(clean)
	if err != nil && gowebdav.IsErrCode(err, http.StatusNotFound) {
		return nil
	}
	return err
}
