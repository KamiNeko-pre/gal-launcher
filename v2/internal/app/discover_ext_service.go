package app

import (
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"gal-launcher-v2/internal/discover"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/extensions"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/storage"
)

const settingKeyCustomBookmarks = "custom_bookmarks"

func (s *MetadataService) discoverEngine() *discover.Service {
	var (
		ymgal    *metadata.YmGalClient
		bangumi  *metadata.BangumiClient
		vndbBase string
	)
	if s.c.Metadata != nil {
		ymgal = s.c.Metadata.YmGal
		bangumi = s.c.Metadata.Bangumi
		if s.c.Metadata.VNDB != nil {
			vndbBase = s.c.Metadata.VNDB.BaseURL
		}
	}
	return &discover.Service{
		Net:         s.c.Net,
		YmGal:       ymgal,
		Bangumi:     bangumi,
		VNDBBaseURL: vndbBase,
		Cache:       discover.NewFileCache(s.c.cacheRoot, discover.DefaultCacheTTL, nil),
	}
}

// FetchDiscoverFeed queries compliant discovery feeds (VNDB/YmGal/Bangumi) with
// 2-hour local TTL caching and annotates entries already present in the library.
func (s *MetadataService) FetchDiscoverFeed(req discover.FeedRequest) (discover.FeedResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return discover.FeedResult{}, bErr
	}
	ctx := s.c.Context()
	games, err := repo.ListGames(ctx)
	if err != nil {
		return discover.FeedResult{}, err
	}
	return s.discoverEngine().FetchFeed(ctx, req, games)
}

// AddDiscoverItemToWishlist adds a discovery entry as StatusWantToPlay with empty ExecutablePath,
// hydrating full metadata when available and archiving its cover locally while preventing duplicates.
func (s *MetadataService) AddDiscoverItemToWishlist(item discover.Item) (domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Game{}, bErr
	}
	ctx := s.c.Context()
	existingGames, err := repo.ListGames(ctx)
	if err != nil {
		return domain.Game{}, err
	}

	if dup := findDuplicateDiscoverGame(item, existingGames); dup != nil {
		return domain.Game{}, domain.NewError(domain.ErrConflict, "该作品已在游戏库中: "+dup.Title)
	}

	title := strings.TrimSpace(item.Title)
	orig := strings.TrimSpace(item.OriginalTitle)
	if title == "" {
		title = orig
	}
	if title == "" {
		return domain.Game{}, domain.NewError(domain.ErrValidation, "作品标题不能为空")
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	tags := make([]string, len(item.Tags))
	copy(tags, item.Tags)
	if tags == nil {
		tags = []string{}
	}

	game := domain.Game{
		ID:                  newUUID(),
		Title:               title,
		OriginalTitle:       orig,
		Description:         strings.TrimSpace(item.Description),
		DescriptionOriginal: strings.TrimSpace(item.Description),
		MetadataSource:      strings.TrimSpace(item.Source),
		MetadataSourceID:    strings.TrimSpace(item.SourceID),
		Developer:           strings.TrimSpace(item.Developer),
		ReleaseDate:         strings.TrimSpace(item.ReleaseDate),
		CoverPath:           strings.TrimSpace(item.CoverURL),
		Tags:                tags,
		ExecutablePath:      "",
		Status:              domain.StatusWantToPlay,
		CreatedAt:           nowStr,
		UpdatedAt:           nowStr,
	}

	var (
		hydrateErr   error
		ratingSynced = true
	)
	if item.Source != "" && item.SourceID != "" && s.c.Metadata != nil {
		if prefs, pErr := repo.GetMachinePreferences(ctx); pErr == nil {
			ratingSynced = domain.CanProviderServe(prefs.MetadataProviders, "bangumi", domain.CapabilityRating)
			cand := domain.MetadataCandidate{
				Source:     item.Source,
				ProviderID: metadata.ProviderIDForSource(item.Source),
				SourceID:   item.SourceID,
				Confidence: 1.0,
				Title:      title,
			}
			if patch, hErr := s.c.Metadata.HydrateCandidate(ctx, game, cand, prefs.MetadataProviders, false); hErr == nil {
				if hydrated, aErr := domain.ApplyPatch(game, patch); aErr == nil {
					game = hydrated
				}
			} else {
				hydrateErr = hErr
			}
		}
	}

	if strings.EqualFold(strings.TrimSpace(item.Source), discover.SourceBangumi) {
		if subjID, pErr := strconv.Atoi(strings.TrimSpace(item.SourceID)); pErr == nil && subjID > 0 {
			if game.BgmID == nil || *game.BgmID <= 0 {
				id := subjID
				game.BgmID = &id
			}
			if ratingSynced && game.BgmScore == nil && item.Rating > 0 && item.RatingCount > 0 {
				score := item.Rating
				count := item.RatingCount
				checked := time.Now().UTC().Format(time.RFC3339Nano)
				game.BgmScore = &score
				game.BgmScoreCount = &count
				game.BgmRatingStatus = domain.BgmRatingSuccess
				game.BgmRatingCheckedAt = checked
				game.BgmRatingLastAttemptAt = checked
			} else if game.BgmRatingStatus == "" && game.BgmScore == nil && hydrateErr != nil {
				game.BgmRatingStatus = domain.BgmRatingNetworkErr
				game.BgmRatingLastAttemptAt = time.Now().UTC().Format(time.RFC3339Nano)
			}
		}
	}

	// Wishlist entries must never accidentally carry an executable path or non-wishlist status.
	game.Status = domain.StatusWantToPlay
	game.ExecutablePath = ""

	libSvc := &LibraryService{c: s.c}
	if game.CoverPath != "" {
		if archived, aErr := libSvc.archiveLocalImageIfPresent(game.CoverPath); aErr == nil {
			game.CoverPath = archived
		}
	}
	if game.BackgroundPath != "" {
		if archived, aErr := libSvc.archiveLocalImageIfPresent(game.BackgroundPath); aErr == nil {
			game.BackgroundPath = archived
		}
	}

	if err := repo.UpsertGame(ctx, game); err != nil {
		return domain.Game{}, err
	}
	return repo.GetGame(ctx, game.ID)
}

func findDuplicateDiscoverGame(item discover.Item, games []domain.Game) *domain.Game {
	src := strings.ToLower(strings.TrimSpace(item.Source))
	srcID := strings.ToLower(strings.TrimSpace(item.SourceID))
	itemTitle := metadata.NormalizeSearchText(item.Title)
	itemOrig := metadata.NormalizeSearchText(item.OriginalTitle)

	for i := range games {
		g := &games[i]
		if src != "" && srcID != "" {
			if strings.ToLower(strings.TrimSpace(g.MetadataSource)) == src &&
				strings.ToLower(strings.TrimSpace(g.MetadataSourceID)) == srcID {
				return g
			}
		}
		gTitle := metadata.NormalizeSearchText(g.Title)
		gOrig := metadata.NormalizeSearchText(g.OriginalTitle)
		if itemTitle != "" && (itemTitle == gTitle || itemTitle == gOrig) {
			return g
		}
		if itemOrig != "" && (itemOrig == gTitle || itemOrig == gOrig) {
			return g
		}
	}
	return nil
}

// GetBookmarksAndExtensions returns custom/default official search bookmarks and installed extensions.
func (s *MetadataService) GetBookmarksAndExtensions() (extensions.Overview, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return extensions.Overview{}, bErr
	}
	bookmarks, err := loadCustomBookmarks(repo)
	if err != nil {
		return extensions.Overview{}, err
	}
	summaries, err := extensions.NewStore(s.c.userDataDir).ListSummaries()
	if err != nil {
		return extensions.Overview{}, err
	}
	if summaries == nil {
		summaries = []extensions.Summary{}
	}
	return extensions.Overview{
		Bookmarks:  bookmarks,
		Extensions: summaries,
	}, nil
}

// SaveCustomBookmarks validates and persists custom search bookmarks.
func (s *MetadataService) SaveCustomBookmarks(bookmarks []extensions.CustomBookmark) ([]extensions.CustomBookmark, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	validated, err := extensions.ValidateBookmarks(bookmarks)
	if err != nil {
		return nil, err
	}
	if err := writeAppSettingValue(repo, settingKeyCustomBookmarks, validated); err != nil {
		return nil, err
	}
	return validated, nil
}

// ResolveBookmarkURL inspects any pasted search or game-page URL and derives a usable bookmark search template.
func (s *MetadataService) ResolveBookmarkURL(rawURL string) (extensions.ResolvedBookmarkURL, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return extensions.ResolvedBookmarkURL{}, bErr
	}
	return extensions.ResolveBookmarkURL(s.c.Context(), s.c.Net, rawURL)
}

// ImportDeclarativeExtension validates and saves a JSON Extension Manifest v1.
func (s *MetadataService) ImportDeclarativeExtension(jsonContent string) (extensions.Summary, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return extensions.Summary{}, bErr
	}
	return extensions.NewStore(s.c.userDataDir).ImportJSON(jsonContent)
}

// ToggleExtension enables or disables an installed declarative extension.
func (s *MetadataService) ToggleExtension(id string, enabled bool) ([]extensions.Summary, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return nil, bErr
	}
	return extensions.NewStore(s.c.userDataDir).Toggle(id, enabled)
}

// DeleteExtension deletes an installed declarative extension file.
func (s *MetadataService) DeleteExtension(id string) ([]extensions.Summary, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return nil, bErr
	}
	return extensions.NewStore(s.c.userDataDir).Delete(id)
}

// SearchExtensions queries enabled declarative metadata/cover extensions for keyword.
func (s *MetadataService) SearchExtensions(keyword string) ([]domain.MetadataCandidate, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return nil, bErr
	}
	manifests, err := extensions.NewStore(s.c.userDataDir).List()
	if err != nil {
		return nil, err
	}
	return extensions.SearchExtensions(s.c.Context(), s.c.Net, manifests, keyword)
}

func loadCustomBookmarks(repo *storage.Repository) ([]extensions.CustomBookmark, error) {
	var saved []extensions.CustomBookmark
	ok, err := readAppSettingValue(repo, settingKeyCustomBookmarks, &saved)
	if err != nil {
		return nil, err
	}
	if !ok || len(saved) == 0 {
		return extensions.DefaultBookmarks(), nil
	}
	return saved, nil
}

func readAppSettingValue(repo *storage.Repository, key string, out any) (bool, error) {
	if repo == nil || repo.DB() == nil {
		return false, domain.NewError(domain.ErrLibraryUnreadable, "数据库未就绪")
	}
	var raw string
	err := repo.DB().QueryRow(`SELECT value_json FROM app_settings WHERE key = ?`, key).Scan(&raw)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, domain.WrapError(domain.ErrIO, "read-app-setting", "读取应用设置失败", key, err)
	}
	if err := json.Unmarshal([]byte(raw), out); err != nil {
		return false, domain.WrapError(domain.ErrPrefsUnreadable, "unmarshal-app-setting", "应用设置格式损坏", key, err)
	}
	return true, nil
}

func writeAppSettingValue(repo *storage.Repository, key string, val any) error {
	if repo == nil || repo.DB() == nil {
		return domain.NewError(domain.ErrLibraryUnreadable, "数据库未就绪")
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return domain.WrapError(domain.ErrValidation, "marshal-app-setting", "序列化应用设置失败", key, err)
	}
	if _, err := repo.DB().Exec(`
		INSERT INTO app_settings (key, value_json) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json
	`, key, string(raw)); err != nil {
		return domain.WrapError(domain.ErrIO, "write-app-setting", "保存应用设置失败", key, err)
	}
	return nil
}
