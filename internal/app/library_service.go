package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/media"
	"gal-launcher-v2/internal/storage"
)

// LibraryLoadResult matches frontend LibraryLoadResult DTO.
type LibraryLoadResult struct {
	Version               int                                    `json:"version"`
	Revision              int                                    `json:"revision,omitempty"`
	Games                 []domain.Game                          `json:"games"`
	Bookshelves           []domain.Bookshelf                     `json:"bookshelves"`
	RecentlyRemoved       []domain.RecentlyRemovedEntry          `json:"recentlyRemoved,omitempty"`
	CollectionPreferences map[string]domain.CollectionPreference `json:"collectionPreferences,omitempty"`
	RecoveredSessions     []domain.RecoveredSession              `json:"recoveredSessions,omitempty"`
	State                 string                                 `json:"state,omitempty"`
	Code                  string                                 `json:"code,omitempty"`
	Kind                  string                                 `json:"kind,omitempty"`
	Message               string                                 `json:"message,omitempty"`
	Path                  string                                 `json:"path,omitempty"`
}

// LibraryStatus matches frontend LibraryStatus DTO.
type LibraryStatus struct {
	State   string `json:"state"`
	Code    string `json:"code,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Message string `json:"message,omitempty"`
	Path    string `json:"path,omitempty"`
}

// LibraryService exposes Wails bindings for reading and atomically mutating the library.
type LibraryService struct {
	c *Container
}

// LoadLibraryDocument loads games, bookshelves, trash, and collection preferences,
// returning a structured State:"blocked" payload when library.db is corrupt/unreadable.
func (s *LibraryService) LoadLibraryDocument() (LibraryLoadResult, error) {
	ctx := s.c.Context()
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		// Retry opening in case an external repair or lock release resolved the issue.
		repo, bErr = s.c.tryReopenRepo()
	}
	if bErr != nil {
		return LibraryLoadResult{
			Version:               domain.CurrentLibraryVersion,
			Games:                 []domain.Game{},
			Bookshelves:           []domain.Bookshelf{},
			CollectionPreferences: map[string]domain.CollectionPreference{},
			State:                 "blocked",
			Code:                  string(bErr.Code),
			Kind:                  bErr.Kind,
			Message:               bErr.Message,
			Path:                  bErr.Path,
		}, nil
	}
	return loadFromRepo(ctx, repo)
}

func loadFromRepo(ctx interface{ Done() <-chan struct{}; Value(any) any; Deadline() (time.Time, bool); Err() error }, repo *storage.Repository) (LibraryLoadResult, error) {
	games, err := repo.ListGames(ctx)
	if err != nil {
		return LibraryLoadResult{}, err
	}
	shelves, err := repo.ListBookshelves(ctx)
	if err != nil {
		return LibraryLoadResult{}, err
	}
	prefs, err := repo.GetCollectionPreferences(ctx)
	if err != nil {
		return LibraryLoadResult{}, err
	}
	trash, err := repo.ListRecentlyRemoved(ctx, time.Now())
	if err != nil {
		return LibraryLoadResult{}, err
	}
	rev, err := repo.GetLibraryRevision(ctx)
	if err != nil {
		return LibraryLoadResult{}, err
	}

	if games == nil {
		games = []domain.Game{}
	}
	if shelves == nil {
		shelves = []domain.Bookshelf{}
	}
	if trash == nil {
		trash = []domain.RecentlyRemovedEntry{}
	}

	state := "ok"
	if len(games) == 0 && len(shelves) == 0 {
		state = "empty"
	}
	return LibraryLoadResult{
		Version:               domain.CurrentLibraryVersion,
		Revision:              rev,
		Games:                 games,
		Bookshelves:           shelves,
		RecentlyRemoved:       trash,
		CollectionPreferences: prefs,
		State:                 state,
	}, nil
}

// GetLibraryStatus reports whether the SQLite library is readable, empty, or blocked.
func (s *LibraryService) GetLibraryStatus() (LibraryStatus, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		repo, bErr = s.c.tryReopenRepo()
	}
	if bErr != nil {
		return LibraryStatus{
			State:   "blocked",
			Code:    string(bErr.Code),
			Kind:    bErr.Kind,
			Message: bErr.Message,
			Path:    bErr.Path,
		}, nil
	}

	games, err := repo.ListGames(s.c.Context())
	if err != nil {
		code, _ := domain.ErrorCodeOf(err)
		return LibraryStatus{
			State:   "blocked",
			Code:    string(code),
			Kind:    "unreadable",
			Message: err.Error(),
			Path:    repo.Path(),
		}, nil
	}
	state := "ok"
	if len(games) == 0 {
		state = "empty"
	}
	return LibraryStatus{
		State: state,
		Path:  repo.Path(),
	}, nil
}

// PatchGame atomically patches a single game, archiving new local cover/background images by SHA256.
func (s *LibraryService) PatchGame(id string, patch domain.GamePatch) (domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Game{}, bErr
	}
	ctx := s.c.Context()
	if patch.CoverPath != nil {
		archived, err := s.archiveLocalImageIfPresent(*patch.CoverPath)
		if err != nil {
			return domain.Game{}, err
		}
		patch.CoverPath = &archived
	}
	if patch.BackgroundPath != nil {
		archived, err := s.archiveLocalImageIfPresent(*patch.BackgroundPath)
		if err != nil {
			return domain.Game{}, err
		}
		patch.BackgroundPath = &archived
	}
	return repo.PatchGame(ctx, id, patch)
}

func (s *LibraryService) archiveLocalImageIfPresent(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return "", nil
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "blob:") || strings.HasPrefix(lower, "sha256:") {
		return trimmed, nil
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if archived, err := s.archiveRemoteImage(s.c.Context(), trimmed); err == nil {
			return archived, nil
		}
		// Keep original remote URL if offline or unreachable in PatchGame/background flows
		// (explicit ApplyCover and ArchiveRemoteCovers surface the error directly).
		return trimmed, nil
	}
	if s.c.Archiver == nil {
		return trimmed, nil
	}
	if s.c.Archiver.IsManagedPath(trimmed) {
		if _, _, err := media.ValidateImageFile(trimmed); err != nil {
			return "", err
		}
		return trimmed, nil
	}
	st, err := os.Stat(trimmed)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", domain.WrapError(domain.ErrNotFound, "stat-image", "找不到所选图片文件", trimmed, err)
		}
		return "", domain.WrapError(domain.ErrIO, "stat-image", "无法访问图片文件", trimmed, err)
	}
	if st.IsDir() {
		return "", domain.NewError(domain.ErrPathInvalid, "图片路径不能是文件夹: "+trimmed)
	}
	res, err := s.c.Archiver.ArchiveFile(trimmed)
	if err != nil {
		return "", err
	}
	return res.Path, nil
}

func (s *LibraryService) archiveRemoteImage(ctx context.Context, rawURL string) (string, error) {
	if s == nil || s.c == nil || s.c.Net == nil || s.c.Archiver == nil {
		return "", domain.NewError(domain.ErrIO, "图片归档服务未初始化")
	}
	data, _, out := s.c.Net.FetchBytes(ctx, http.MethodGet, rawURL, nil, domain.NetRequestOptions{
		TimeoutMs:  12000,
		MaxRetries: 0,
	})
	if !out.OK() {
		switch {
		case out.Status == domain.NetStatusRateLimited || out.HTTPStatus == http.StatusTooManyRequests:
			return "", domain.WrapError(domain.ErrRateLimited, "download-image", "下载远程图片被限流 (HTTP 429)", rawURL, out.Err)
		case out.HTTPStatus == http.StatusNotFound:
			return "", domain.WrapError(domain.ErrNotFound, "download-image", "远程图片不存在 (HTTP 404)", rawURL, out.Err)
		case out.HTTPStatus >= 400:
			return "", domain.WrapError(domain.ErrNetwork, "download-image", fmt.Sprintf("下载远程图片失败 (HTTP %d)", out.HTTPStatus), rawURL, out.Err)
		default:
			return "", domain.WrapError(domain.ErrNetwork, "download-image", "下载远程图片失败", rawURL, out.Err)
		}
	}
	if len(data) == 0 {
		return "", domain.WrapError(domain.ErrValidation, "empty-remote-image", "远程图片内容为空", rawURL, nil)
	}
	detExt, _, vErr := media.ValidateImageBytes(data)
	if vErr != nil {
		return "", domain.WrapError(domain.ErrValidation, "decode-remote-image", "远程文件不是有效的图片或内容已损坏", rawURL, vErr)
	}
	ext := detExt
	if ext == ".jpg" {
		if parsed, err := url.Parse(rawURL); err == nil && strings.EqualFold(filepath.Ext(parsed.Path), ".jpeg") {
			ext = ".jpeg"
		}
	}
	res, err := s.c.Archiver.ArchiveBytes(data, ext)
	if err != nil {
		return "", err
	}
	return res.Path, nil
}

func imageExtFromFormatOrURL(format, rawURL string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "jpeg", "jpg":
		return ".jpg"
	case "png":
		return ".png"
	case "webp":
		return ".webp"
	case "gif":
		return ".gif"
	case "bmp":
		return ".bmp"
	case "avif":
		return ".avif"
	case "ico":
		return ".ico"
	}
	if parsed, err := url.Parse(rawURL); err == nil {
		if ext := strings.ToLower(filepath.Ext(parsed.Path)); ext != "" {
			return ext
		}
	}
	return ""
}

// SetCollectionPreference updates sort, direction, and manual order for a collection scope key.
func (s *LibraryService) SetCollectionPreference(key string, preference domain.CollectionPreference) error {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return bErr
	}
	scope, bookshelfID := parseCollectionScopeKey(key)
	_, err := repo.SetCollectionPreference(s.c.Context(), scope, bookshelfID, preference)
	return err
}

func parseCollectionScopeKey(key string) (scope, bookshelfID string) {
	trimmed := strings.TrimSpace(key)
	if strings.HasPrefix(trimmed, "shelf:") {
		return "shelf", strings.TrimPrefix(trimmed, "shelf:")
	}
	if trimmed == "unfiled" {
		return "unfiled", ""
	}
	if trimmed == "wishlist" {
		return "wishlist", ""
	}
	return "all", ""
}

// CreateBookshelf creates a uniquely named bookshelf.
func (s *LibraryService) CreateBookshelf(name string) (domain.Bookshelf, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Bookshelf{}, bErr
	}
	return repo.CreateBookshelf(s.c.Context(), name, time.Now())
}

// RenameBookshelf renames an existing bookshelf.
func (s *LibraryService) RenameBookshelf(id, name string) (domain.Bookshelf, error) {
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return domain.Bookshelf{}, domain.NewError(domain.ErrNotFound, "找不到目标书架")
	}
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Bookshelf{}, bErr
	}
	return repo.RenameBookshelf(s.c.Context(), trimmedID, name)
}

// ReorderBookshelves persists custom bookshelf ordering.
func (s *LibraryService) ReorderBookshelves(orderedIds []string) ([]domain.Bookshelf, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	return repo.ReorderBookshelves(s.c.Context(), orderedIds)
}

// DeleteBookshelf deletes a bookshelf and its collection preference.
func (s *LibraryService) DeleteBookshelf(id string) error {
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return domain.NewError(domain.ErrNotFound, "找不到目标书架")
	}
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return bErr
	}
	_, err := repo.DeleteBookshelf(s.c.Context(), trimmedID)
	return err
}

func normalizeUniqueIDs(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func ensureBookshelvesExist(ctx context.Context, repo *storage.Repository, bookshelfIDs []string) error {
	if len(bookshelfIDs) == 0 {
		return nil
	}
	shelves, err := repo.ListBookshelves(ctx)
	if err != nil {
		return err
	}
	existing := make(map[string]struct{}, len(shelves))
	for _, sh := range shelves {
		existing[sh.ID] = struct{}{}
	}
	for _, sid := range bookshelfIDs {
		if _, ok := existing[sid]; !ok {
			return domain.NewError(domain.ErrNotFound, "找不到目标书架："+sid)
		}
	}
	return nil
}

type bookshelfEditSnapshot struct {
	gameID  string
	prevIDs []string
}

// AssignBookshelves adds bookshelfIds onto each specified game without removing existing memberships.
func (s *LibraryService) AssignBookshelves(gameIds, bookshelfIds []string) ([]domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	ctx := s.c.Context()
	cleanShelfIDs := normalizeUniqueIDs(bookshelfIds)
	if err := ensureBookshelvesExist(ctx, repo, cleanShelfIDs); err != nil {
		return nil, err
	}
	cleanGameIDs := normalizeUniqueIDs(gameIds)
	snapshots := make([]domain.Game, 0, len(cleanGameIDs))
	for _, gid := range cleanGameIDs {
		g, err := repo.GetGame(ctx, gid)
		if err != nil {
			return nil, err
		}
		snapshots = append(snapshots, g)
	}

	applied := make([]bookshelfEditSnapshot, 0, len(snapshots))
	updated := make([]domain.Game, 0, len(snapshots))
	for _, g := range snapshots {
		merged := append([]string(nil), g.BookshelfIDs...)
		merged = append(merged, cleanShelfIDs...)
		saved, err := repo.SetGameBookshelves(ctx, g.ID, merged)
		if err != nil {
			return nil, rollbackBookshelfEdits(ctx, repo, applied, err)
		}
		applied = append(applied, bookshelfEditSnapshot{gameID: g.ID, prevIDs: g.BookshelfIDs})
		updated = append(updated, saved)
	}
	return updated, nil
}

// RemoveGamesFromBookshelf removes bookshelfId from each specified game.
func (s *LibraryService) RemoveGamesFromBookshelf(gameIds []string, bookshelfId string) ([]domain.Game, error) {
	trimmedShelf := strings.TrimSpace(bookshelfId)
	if trimmedShelf == "" {
		return nil, domain.NewError(domain.ErrNotFound, "找不到目标书架")
	}
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	ctx := s.c.Context()
	if err := ensureBookshelvesExist(ctx, repo, []string{trimmedShelf}); err != nil {
		return nil, err
	}
	cleanGameIDs := normalizeUniqueIDs(gameIds)
	snapshots := make([]domain.Game, 0, len(cleanGameIDs))
	for _, gid := range cleanGameIDs {
		g, err := repo.GetGame(ctx, gid)
		if err != nil {
			return nil, err
		}
		snapshots = append(snapshots, g)
	}

	applied := make([]bookshelfEditSnapshot, 0, len(snapshots))
	updated := make([]domain.Game, 0, len(snapshots))
	for _, g := range snapshots {
		filtered := make([]string, 0, len(g.BookshelfIDs))
		for _, sid := range g.BookshelfIDs {
			if sid != trimmedShelf {
				filtered = append(filtered, sid)
			}
		}
		saved, err := repo.SetGameBookshelves(ctx, g.ID, filtered)
		if err != nil {
			return nil, rollbackBookshelfEdits(ctx, repo, applied, err)
		}
		applied = append(applied, bookshelfEditSnapshot{gameID: g.ID, prevIDs: g.BookshelfIDs})
		updated = append(updated, saved)
	}
	return updated, nil
}

func rollbackBookshelfEdits(ctx context.Context, repo *storage.Repository, applied []bookshelfEditSnapshot, origErr error) error {
	var rollbackErrs []string
	for i := len(applied) - 1; i >= 0; i-- {
		if _, rbErr := repo.SetGameBookshelves(ctx, applied[i].gameID, applied[i].prevIDs); rbErr != nil {
			rollbackErrs = append(rollbackErrs, fmt.Sprintf("%s: %v", applied[i].gameID, rbErr))
		}
	}
	if len(rollbackErrs) > 0 {
		return domain.WrapError(domain.ErrIO, "bookshelf_batch_rollback_failed", "批量更新书架失败且部分回滚失败："+strings.Join(rollbackErrs, "; "), "", origErr)
	}
	return origErr
}
