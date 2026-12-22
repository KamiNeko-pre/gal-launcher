package media

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

var sha256TailRE = regexp.MustCompile(`^(?:sha256:)?([a-fA-F0-9]{64})(\.[a-zA-Z0-9]+)?$`)

// HandlerConfig configures the local media HTTP middleware.
type HandlerConfig struct {
	ThumbCache   *ThumbnailCache
	Archiver     *Archiver
	AssetsDir    string
	AllowedRoots []string
	Next         http.Handler
}

// NewHandler returns an http.Handler serving /media/thumb, /media/hero, and /media/raw
// and delegating all other requests to cfg.Next (if provided).
func NewHandler(cfg HandlerConfig) http.Handler {
	assetsDir := strings.TrimSpace(cfg.AssetsDir)
	if cfg.Archiver != nil {
		assetsDir = cfg.Archiver.AssetsRoot()
	} else if assetsDir != "" {
		if abs, err := filepath.Abs(assetsDir); err == nil {
			assetsDir = abs
		}
	}
	return &mediaHandler{
		thumbs:       cfg.ThumbCache,
		archiver:     cfg.Archiver,
		assetsDir:    assetsDir,
		allowedRoots: normalizeRoots(cfg.AllowedRoots),
		next:         cfg.Next,
	}
}

type mediaHandler struct {
	thumbs       *ThumbnailCache
	archiver     *Archiver
	assetsDir    string
	allowedRoots []string
	next         http.Handler
}

func (h *mediaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case path == "/media/thumb" || strings.HasPrefix(path, "/media/thumb/"):
		h.serveScaled(w, r, DefaultThumbWidth)
	case path == "/media/hero" || strings.HasPrefix(path, "/media/hero/"):
		h.serveScaled(w, r, DefaultHeroWidth)
	case path == "/media/raw" || strings.HasPrefix(path, "/media/raw/"):
		h.serveRaw(w, r)
	default:
		if h.next != nil {
			h.next.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	}
}

func (h *mediaHandler) serveScaled(w http.ResponseWriter, r *http.Request, defaultWidth int) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	srcPath, isImmutable, modTime, status, msg := h.resolveRequestPath(r)
	if status != 0 {
		http.Error(w, msg, status)
		return
	}
	width := defaultWidth
	if rawW := strings.TrimSpace(r.URL.Query().Get("w")); rawW != "" {
		parsed, err := strconv.Atoi(rawW)
		if err != nil || parsed <= 0 || parsed > 4096 {
			http.Error(w, "invalid width parameter", http.StatusBadRequest)
			return
		}
		width = parsed
	}
	cacheControl := "no-cache, must-revalidate"
	if isImmutable {
		cacheControl = "public, max-age=31536000, immutable"
	}
	if h.thumbs != nil {
		if matchedETag := matchThumbConditionalETag(r.Header.Get("If-None-Match"), srcPath, modTime, width); matchedETag != "" {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", cacheControl)
			w.Header().Set("ETag", matchedETag)
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	if h.thumbs == nil {
		_, ct, vErr := ValidateImageFile(srcPath)
		if vErr != nil {
			h.writeMediaValidationError(w, vErr)
			return
		}
		if ct == "" {
			ct = contentTypeForExt(filepath.Ext(srcPath))
		}
		h.writeFile(w, r, srcPath, ct, "", cacheControl)
		return
	}
	res, err := h.thumbs.GetOrCreate(srcPath, width)
	if err != nil {
		if isCacheWriteIOError(err) {
			_, ct, vErr := ValidateImageFile(srcPath)
			if vErr != nil {
				h.writeMediaValidationError(w, vErr)
				return
			}
			if ct == "" {
				ct = contentTypeForExt(filepath.Ext(srcPath))
			}
			w.Header().Set("X-Media-Fallback", "original-io-error")
			h.writeFile(w, r, srcPath, ct, "", "no-cache, must-revalidate")
			return
		}
		if code, ok := domain.ErrorCodeOf(err); ok {
			switch code {
			case domain.ErrNotFound:
				http.Error(w, "image not found", http.StatusNotFound)
				return
			case domain.ErrValidation, domain.ErrUnsupportedFormat:
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			}
		} else if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "image not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.writeFile(w, r, res.Path, res.ContentType, res.ETag, cacheControl)
}

func (h *mediaHandler) serveRaw(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	srcPath, isImmutable, _, status, msg := h.resolveRequestPath(r)
	if status != 0 {
		http.Error(w, msg, status)
		return
	}
	_, ct, vErr := ValidateImageFile(srcPath)
	if vErr != nil {
		h.writeMediaValidationError(w, vErr)
		return
	}
	if ct == "" {
		ct = contentTypeForExt(filepath.Ext(srcPath))
	}
	cacheControl := "no-cache, must-revalidate"
	if isImmutable {
		cacheControl = "public, max-age=31536000, immutable"
	}
	h.writeFile(w, r, srcPath, ct, "", cacheControl)
}

func (h *mediaHandler) writeMediaValidationError(w http.ResponseWriter, err error) {
	if errors.Is(err, os.ErrNotExist) {
		http.Error(w, "image not found", http.StatusNotFound)
		return
	}
	if code, ok := domain.ErrorCodeOf(err); ok {
		switch code {
		case domain.ErrNotFound:
			http.Error(w, "image not found", http.StatusNotFound)
			return
		case domain.ErrValidation, domain.ErrUnsupportedFormat:
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		case domain.ErrPathInvalid:
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
	}
	http.Error(w, "cannot read image", http.StatusInternalServerError)
}

func isCacheWriteIOError(err error) bool {
	var de *domain.DomainError
	if !errors.As(err, &de) || de == nil || de.Code != domain.ErrIO {
		return false
	}
	switch de.Kind {
	case "mkdir-cache", "write-cache", "rename-cache":
		return true
	default:
		return false
	}
}

func (h *mediaHandler) writeFile(
	w http.ResponseWriter,
	r *http.Request,
	filePath string,
	contentType string,
	etag string,
	cacheControl string,
) {
	f, err := os.Open(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "image not found", http.StatusNotFound)
			return
		}
		http.Error(w, "cannot read image", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		http.Error(w, "image not found", http.StatusNotFound)
		return
	}

	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if cacheControl != "" {
		w.Header().Set("Cache-Control", cacheControl)
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	http.ServeContent(w, r, filepath.Base(filePath), info.ModTime(), f)
}

func (h *mediaHandler) resolveRequestPath(r *http.Request) (string, bool, time.Time, int, string) {
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	var tail string
	if rawPath == "" {
		for _, prefix := range []string{"/media/thumb/", "/media/hero/", "/media/raw/"} {
			if strings.HasPrefix(r.URL.Path, prefix) {
				// r.URL.Path is already percent-decoded by net/http; avoid double-unescaping
				// literal '%' characters such as "100%橙汁 cover.jpg".
				tail = strings.TrimSpace(strings.TrimPrefix(r.URL.Path, prefix))
				break
			}
		}
	}

	if rawPath == "" && tail != "" {
		if m := sha256TailRE.FindStringSubmatch(tail); m != nil {
			hash := strings.ToLower(m[1])
			ext := strings.ToLower(m[2])
			resolved, ok := h.resolveArchiveHash(hash, ext)
			if !ok {
				return "", true, time.Time{}, http.StatusNotFound, "archived image not found"
			}
			st, err := os.Stat(resolved)
			if err != nil {
				return "", true, time.Time{}, http.StatusNotFound, "archived image not found"
			}
			return resolved, true, st.ModTime(), 0, ""
		}
		rawPath = tail
	}

	if rawPath == "" {
		return "", false, time.Time{}, http.StatusBadRequest, "missing media path"
	}
	if strings.ContainsRune(rawPath, 0) {
		return "", false, time.Time{}, http.StatusBadRequest, "invalid path"
	}

	// Reject explicit path traversal segments before cleaning.
	normalized := strings.ReplaceAll(rawPath, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", false, time.Time{}, http.StatusForbidden, "path traversal rejected"
		}
	}

	native := filepath.FromSlash(normalized)
	if !isAbsoluteMediaPath(native) {
		return "", false, time.Time{}, http.StatusBadRequest, "media path must be absolute"
	}

	cleaned := filepath.Clean(native)
	if !isSupportedMediaPath(cleaned) {
		return "", false, time.Time{}, http.StatusForbidden, "unsupported media file type"
	}

	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return "", false, time.Time{}, http.StatusBadRequest, fmt.Sprintf("invalid path: %v", err)
	}

	if len(h.allowedRoots) > 0 && !isUnderAllowedRoot(abs, h.allowedRoots) {
		return "", false, time.Time{}, http.StatusForbidden, "path outside allowed media roots"
	}

	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, time.Time{}, http.StatusNotFound, "image not found"
		}
		return "", false, time.Time{}, http.StatusForbidden, "cannot access image"
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return "", false, time.Time{}, http.StatusForbidden, "media path is not a regular file"
	}
	return abs, false, info.ModTime(), 0, ""
}

func matchThumbConditionalETag(ifNoneMatch, absSrc string, modTime time.Time, width int) string {
	trimmed := strings.TrimSpace(ifNoneMatch)
	if trimmed == "" || modTime.IsZero() {
		return ""
	}
	if width <= 0 {
		width = DefaultThumbWidth
	}
	key := cacheKeyFor(absSrc, modTime.UTC().UnixNano(), width)
	scaledETag := `"` + key + `"`
	origETag := `"` + key + `-orig"`
	for _, token := range strings.Split(trimmed, ",") {
		candidate := strings.TrimSpace(token)
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == scaledETag {
			return scaledETag
		}
		if candidate == origETag {
			return origETag
		}
	}
	return ""
}

func (h *mediaHandler) resolveArchiveHash(hash, ext string) (string, bool) {
	if h.archiver != nil {
		return h.archiver.ResolveHash(hash, ext)
	}
	if h.assetsDir != "" {
		return resolveHashInDir(h.assetsDir, hash, ext)
	}
	return "", false
}

func isAbsoluteMediaPath(p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	if len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	return strings.HasPrefix(p, `\\`)
}

func isSupportedMediaPath(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return supportedImageExtensions[ext]
}

func normalizeRoots(roots []string) []string {
	var out []string
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if abs, err := filepath.Abs(r); err == nil {
			out = append(out, strings.ToLower(filepath.Clean(abs)))
		}
	}
	return out
}

func isUnderAllowedRoot(absPath string, roots []string) bool {
	lowerTarget := strings.ToLower(filepath.Clean(absPath))
	for _, root := range roots {
		rel, err := filepath.Rel(root, lowerTarget)
		if err != nil {
			continue
		}
		if rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..") {
			return true
		}
	}
	return false
}
