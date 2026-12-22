package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gal-launcher-v2/internal/domain"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const invalidImageMessage = "所选文件不是有效的图片或文件为空"

var supportedImageExtensions = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".webp": true,
	".bmp":  true,
	".gif":  true,
	".avif": true,
	".ico":  true,
}

var hashLookupExts = []string{".jpg", ".jpeg", ".png", ".webp", ".bmp", ".gif", ".avif", ".ico"}

// DetectImageFormat identifies supported image formats by magic bytes/header structure.
func DetectImageFormat(data []byte) (ext string, contentType string, ok bool) {
	if len(data) == 0 {
		return "", "", false
	}
	if len(data) >= 8 &&
		data[0] == 0x89 && data[1] == 0x50 && data[2] == 0x4E && data[3] == 0x47 &&
		data[4] == 0x0D && data[5] == 0x0A && data[6] == 0x1A && data[7] == 0x0A {
		return ".png", "image/png", true
	}
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return ".jpg", "image/jpeg", true
	}
	if len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a") {
		return ".gif", "image/gif", true
	}
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return ".webp", "image/webp", true
	}
	if len(data) >= 14 && data[0] == 'B' && data[1] == 'M' {
		return ".bmp", "image/bmp", true
	}
	if len(data) >= 22 && data[0] == 0x00 && data[1] == 0x00 && data[2] == 0x01 && data[3] == 0x00 {
		if binary.LittleEndian.Uint16(data[4:6]) > 0 {
			return ".ico", "image/x-icon", true
		}
	}
	if len(data) >= 16 && string(data[4:8]) == "ftyp" {
		boxSize := uint64(binary.BigEndian.Uint32(data[0:4]))
		if boxSize == 0 || boxSize > uint64(len(data)) {
			boxSize = uint64(len(data))
		}
		if boxSize >= 16 {
			major := string(data[8:12])
			if major == "avif" || major == "avis" {
				return ".avif", "image/avif", true
			}
			for off := uint64(16); off+4 <= boxSize; off += 4 {
				brand := string(data[off : off+4])
				if brand == "avif" || brand == "avis" {
					return ".avif", "image/avif", true
				}
			}
		}
	}
	return "", "", false
}

// ValidateImageBytes verifies data is non-empty and a valid supported image.
// For formats with Go decoders (PNG/JPEG/GIF/WebP/BMP) it also validates image header dimensions.
func ValidateImageBytes(data []byte) (ext string, contentType string, err error) {
	if len(data) == 0 {
		return "", "", domain.WrapError(domain.ErrValidation, "empty-image", invalidImageMessage, "", nil)
	}
	detExt, detCT, ok := DetectImageFormat(data)
	if !ok {
		return "", "", domain.WrapError(domain.ErrValidation, "invalid-image", invalidImageMessage, "", nil)
	}
	if detExt != ".avif" && detExt != ".ico" {
		cfg, _, decErr := image.DecodeConfig(bytes.NewReader(data))
		if decErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return "", "", domain.WrapError(domain.ErrValidation, "invalid-image", invalidImageMessage, "", decErr)
		}
	}
	return detExt, detCT, nil
}

// ValidateImageFile verifies filePath exists, is a non-empty regular file, and contains a valid supported image.
func ValidateImageFile(filePath string) (ext string, contentType string, err error) {
	if strings.TrimSpace(filePath) == "" {
		return "", "", domain.NewError(domain.ErrPathInvalid, "图片路径不能为空")
	}
	f, err := os.Open(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", domain.WrapError(domain.ErrNotFound, "stat", "找不到源图片文件", filePath, err)
		}
		return "", "", domain.WrapError(domain.ErrIO, "open-image", "无法读取图片文件", filePath, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", "", domain.WrapError(domain.ErrIO, "stat-image", "无法读取图片文件信息", filePath, err)
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return "", "", domain.NewError(domain.ErrPathInvalid, "源路径不是常规文件")
	}
	if info.Size() == 0 {
		return "", "", domain.WrapError(domain.ErrValidation, "empty-image", invalidImageMessage, filePath, nil)
	}

	var hdr [512]byte
	n, readErr := io.ReadFull(f, hdr[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return "", "", domain.WrapError(domain.ErrIO, "read-image", "读取图片文件失败", filePath, readErr)
	}
	detExt, detCT, ok := DetectImageFormat(hdr[:n])
	if !ok {
		return "", "", domain.WrapError(domain.ErrValidation, "invalid-image", invalidImageMessage, filePath, nil)
	}
	if detExt != ".avif" && detExt != ".ico" {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return "", "", domain.WrapError(domain.ErrIO, "seek-image", "读取图片文件失败", filePath, err)
		}
		cfg, _, decErr := image.DecodeConfig(f)
		if decErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return "", "", domain.WrapError(domain.ErrValidation, "invalid-image", invalidImageMessage, filePath, decErr)
		}
	}
	return detExt, detCT, nil
}

func resolveArchiveExt(detectedExt, requestedOrSourcePath string) string {
	reqExt := strings.ToLower(strings.TrimSpace(filepath.Ext(strings.TrimSpace(requestedOrSourcePath))))
	if detectedExt == ".jpg" && reqExt == ".jpeg" {
		return ".jpeg"
	}
	return detectedExt
}

// ArchivedAsset describes a content-addressed file stored in the media archive.
type ArchivedAsset struct {
	SHA256 string `json:"sha256"`
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	Reused bool   `json:"reused"`
}

// Archiver stores content-addressed copies of local images under a managed root
// without ever modifying or deleting the original source files.
type Archiver struct {
	assetsRoot string
	mu         sync.Mutex
	inflight   map[string]*sync.Mutex
}

// NewArchiver creates an Archiver storing assets inside assetsRoot.
func NewArchiver(assetsRoot string) (*Archiver, error) {
	if strings.TrimSpace(assetsRoot) == "" {
		return nil, domain.NewError(domain.ErrValidation, "素材归档目录不能为空")
	}
	abs, err := filepath.Abs(assetsRoot)
	if err != nil {
		return nil, domain.WrapError(domain.ErrIO, "archive-path", "无法解析素材归档路径", assetsRoot, err)
	}
	return &Archiver{
		assetsRoot: abs,
		inflight:   make(map[string]*sync.Mutex),
	}, nil
}

// AssetsRoot returns the resolved archive directory.
func (a *Archiver) AssetsRoot() string {
	return a.assetsRoot
}

// IsManagedPath reports whether filePath already resides inside the managed assets root.
func (a *Archiver) IsManagedPath(filePath string) bool {
	if strings.TrimSpace(filePath) == "" {
		return false
	}
	abs, err := filepath.Abs(filePath)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(a.assetsRoot, abs)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")
}

// ResolveHash finds an archived asset by 64-hex sha256 (with optional extension).
func (a *Archiver) ResolveHash(hash string, ext string) (string, bool) {
	return resolveHashInDir(a.assetsRoot, hash, ext)
}

func resolveHashInDir(dir, hash, ext string) (string, bool) {
	if dir == "" || len(hash) != 64 {
		return "", false
	}
	hash = strings.ToLower(hash)
	if ext != "" {
		ext = strings.ToLower(ext)
		if !supportedImageExtensions[ext] {
			return "", false
		}
		candidate := filepath.Join(dir, hash+ext)
		if st, err := os.Stat(candidate); err == nil && st.Mode().IsRegular() {
			return candidate, true
		}
		return "", false
	}
	for _, e := range hashLookupExts {
		candidate := filepath.Join(dir, hash+e)
		if st, err := os.Stat(candidate); err == nil && st.Mode().IsRegular() {
			return candidate, true
		}
	}
	return "", false
}

// ArchiveFile copies sourcePath into the content-addressed archive as <sha256><ext>.
// Two files with the same filename in different folders but different contents
// produce distinct hashes and never collide. Original files remain untouched.
func (a *Archiver) ArchiveFile(sourcePath string) (ArchivedAsset, error) {
	if strings.TrimSpace(sourcePath) == "" {
		return ArchivedAsset{}, domain.NewError(domain.ErrPathInvalid, "图片路径不能为空")
	}
	absSrc, err := filepath.Abs(sourcePath)
	if err != nil {
		return ArchivedAsset{}, domain.WrapError(domain.ErrPathInvalid, "path", "无效图片路径", sourcePath, err)
	}
	info, err := os.Stat(absSrc)
	if err != nil {
		return ArchivedAsset{}, domain.WrapError(domain.ErrNotFound, "stat", "找不到源图片文件", absSrc, err)
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return ArchivedAsset{}, domain.NewError(domain.ErrPathInvalid, "源路径不是常规文件")
	}

	detExt, _, err := ValidateImageFile(absSrc)
	if err != nil {
		return ArchivedAsset{}, err
	}

	hash, size, err := hashFile(absSrc)
	if err != nil {
		return ArchivedAsset{}, domain.WrapError(domain.ErrIO, "hash", "读取源图片校验和失败", absSrc, err)
	}

	ext := resolveArchiveExt(detExt, absSrc)
	dest := filepath.Join(a.assetsRoot, hash+ext)

	lock := a.hashMutex(hash + ext)
	lock.Lock()
	defer lock.Unlock()

	if existing, err := os.Stat(dest); err == nil && existing.Mode().IsRegular() {
		return ArchivedAsset{
			SHA256: hash,
			Path:   dest,
			Bytes:  existing.Size(),
			Reused: true,
		}, nil
	}

	if err := os.MkdirAll(a.assetsRoot, 0o755); err != nil {
		return ArchivedAsset{}, domain.WrapError(domain.ErrIO, "mkdir", "创建素材归档目录失败", a.assetsRoot, err)
	}
	reused, err := copyFileAtomic(absSrc, dest)
	if err != nil {
		return ArchivedAsset{}, domain.WrapError(domain.ErrIO, "copy", "归档图片文件失败", dest, err)
	}
	return ArchivedAsset{
		SHA256: hash,
		Path:   dest,
		Bytes:  size,
		Reused: reused,
	}, nil
}

// ArchiveBytes writes raw image bytes into the content-addressed archive safely under concurrency.
func (a *Archiver) ArchiveBytes(data []byte, ext string) (ArchivedAsset, error) {
	detExt, _, err := ValidateImageBytes(data)
	if err != nil {
		return ArchivedAsset{}, err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	safeExt := resolveArchiveExt(detExt, "file"+ext)
	dest := filepath.Join(a.assetsRoot, hash+safeExt)

	lock := a.hashMutex(hash + safeExt)
	lock.Lock()
	defer lock.Unlock()

	if existing, err := os.Stat(dest); err == nil && existing.Mode().IsRegular() {
		return ArchivedAsset{
			SHA256: hash,
			Path:   dest,
			Bytes:  existing.Size(),
			Reused: true,
		}, nil
	}
	if err := os.MkdirAll(a.assetsRoot, 0o755); err != nil {
		return ArchivedAsset{}, domain.WrapError(domain.ErrIO, "mkdir", "创建素材归档目录失败", a.assetsRoot, err)
	}
	tmpFile, err := os.CreateTemp(a.assetsRoot, hash+".*.tmp")
	if err != nil {
		return ArchivedAsset{}, domain.WrapError(domain.ErrIO, "write", "创建图片临时文件失败", dest, err)
	}
	tmp := tmpFile.Name()
	_, writeErr := tmpFile.Write(data)
	closeErr := tmpFile.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		cause := writeErr
		if cause == nil {
			cause = closeErr
		}
		return ArchivedAsset{}, domain.WrapError(domain.ErrIO, "write", "写入图片素材失败", dest, cause)
	}
	_ = os.Chmod(tmp, 0o644)

	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		if existing, stErr := os.Stat(dest); stErr == nil && existing.Mode().IsRegular() {
			return ArchivedAsset{
				SHA256: hash,
				Path:   dest,
				Bytes:  existing.Size(),
				Reused: true,
			}, nil
		}
		return ArchivedAsset{}, domain.WrapError(domain.ErrIO, "rename", "保存图片素材失败", dest, err)
	}
	return ArchivedAsset{
		SHA256: hash,
		Path:   dest,
		Bytes:  int64(len(data)),
		Reused: false,
	}, nil
}

func (a *Archiver) hashMutex(key string) *sync.Mutex {
	a.mu.Lock()
	defer a.mu.Unlock()
	if m, ok := a.inflight[key]; ok {
		return m
	}
	m := &sync.Mutex{}
	a.inflight[key] = m
	return m
}

func normalizeImageExt(p string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(p)))
	if supportedImageExtensions[ext] {
		return ext
	}
	return ""
}

func hashFile(path string) (string, int64, error) {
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

func copyFileAtomic(src, dst string) (bool, error) {
	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()

	out, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.tmp")
	if err != nil {
		return false, err
	}
	tmp := out.Name()
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return false, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return false, closeErr
	}
	_ = os.Chmod(tmp, 0o644)
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		if existing, stErr := os.Stat(dst); stErr == nil && existing.Mode().IsRegular() {
			return true, nil
		}
		return false, err
	}
	return false, nil
}
