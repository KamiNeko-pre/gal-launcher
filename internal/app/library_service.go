package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"gal-launcher-v2/internal/domain"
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
	if strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "blob:") {
		return trimmed, nil
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if archived, ok := s.archiveRemoteImage(s.c.Context(), trimmed); ok {
			return archived, nil
		}
		// Keep original remote URL if offline or unreachable so edits never fail offline.
		return trimmed, nil
	}
	if s.c.Archiver == nil || s.c.Archiver.IsManagedPath(trimmed) {
		return trimmed, nil
	}
	st, err := os.Stat(trimmed)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return trimmed, nil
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

func (s *LibraryService) archiveRemoteImage(ctx context.Context, rawURL string) (string, bool) {
	if s == nil || s.c == nil || s.c.Net == nil || s.c.Archiver == nil {
		return "", false
	}
	data, _, out := s.c.Net.FetchBytes(ctx, http.MethodGet, rawURL, nil, domain.NetRequestOptions{
		TimeoutMs:  12000,
		MaxRetries: 0,
	})
	if !out.OK() || len(data) == 0 {
		return "", false
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", false
	}
	ext := imageExtFromFormatOrURL(format, rawURL)
	res, err := s.c.Archiver.ArchiveBytes(data, ext)
	if err != nil {
		return "", false
	}
	return res.Path, true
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
	}
	if parsed, err := url.Parse(rawURL); err == nil {
		if ext := strings.ToLower(filepath.Ext(parsed.Path)); ext != "" {
			return ext
		}
	}
	return ".jpg"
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
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Bookshelf{}, bErr
	}
	return repo.RenameBookshelf(s.c.Context(), id, name)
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
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return bErr
	}
	_, err := repo.DeleteBookshelf(s.c.Context(), id)
	return err
}

// AssignBookshelves adds bookshelfIds onto each specified game without removing existing memberships.
func (s *LibraryService) AssignBookshelves(gameIds, bookshelfIds []string) ([]domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	ctx := s.c.Context()
	updated := make([]domain.Game, 0, len(gameIds))
	for _, gid := range gameIds {
		g, err := repo.GetGame(ctx, gid)
		if err != nil {
			if code, ok := domain.ErrorCodeOf(err); ok && code == domain.ErrNotFound {
				continue
			}
			return nil, err
		}
		merged := append([]string(nil), g.BookshelfIDs...)
		merged = append(merged, bookshelfIds...)
		saved, err := repo.SetGameBookshelves(ctx, gid, merged)
		if err != nil {
			return nil, err
		}
		updated = append(updated, saved)
	}
	return updated, nil
}

// RemoveGamesFromBookshelf removes bookshelfId from each specified game.
func (s *LibraryService) RemoveGamesFromBookshelf(gameIds []string, bookshelfId string) ([]domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	ctx := s.c.Context()
	updated := make([]domain.Game, 0, len(gameIds))
	for _, gid := range gameIds {
		g, err := repo.GetGame(ctx, gid)
		if err != nil {
			if code, ok := domain.ErrorCodeOf(err); ok && code == domain.ErrNotFound {
				continue
			}
			return nil, err
		}
		filtered := make([]string, 0, len(g.BookshelfIDs))
		for _, sid := range g.BookshelfIDs {
			if sid != bookshelfId {
				filtered = append(filtered, sid)
			}
		}
		saved, err := repo.SetGameBookshelves(ctx, gid, filtered)
		if err != nil {
			return nil, err
		}
		updated = append(updated, saved)
	}
	return updated, nil
}
