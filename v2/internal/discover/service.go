package discover

import (
	"context"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

// Service aggregates discovery feeds across VNDB, YmGal, and Bangumi with
// local TTL caching and library membership matching.
type Service struct {
	Net         *netclient.Client
	YmGal       *metadata.YmGalClient
	Bangumi     *metadata.BangumiClient
	VNDBBaseURL string
	Cache       *FileCache
	Now         func() time.Time

	ymTokMu      sync.Mutex
	ymToken      string
	ymTokenUntil time.Time
}

func (s *Service) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func timeDurationSeconds(sec int) time.Duration {
	return time.Duration(sec) * time.Second
}

// NormalizeRequest validates and fills defaults for a FeedRequest.
func NormalizeRequest(req FeedRequest) (FeedRequest, error) {
	src := strings.ToLower(strings.TrimSpace(req.Source))
	if src == "" {
		src = SourceVNDB
	}
	switch src {
	case SourceVNDB, SourceYmGal, SourceBangumi:
	default:
		return FeedRequest{}, domain.NewError(domain.ErrValidation, "不支持的发现页数据源: "+req.Source)
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = ModeRecent
	}
	switch mode {
	case ModeRecent, ModeTop, ModeChinese:
	default:
		return FeedRequest{}, domain.NewError(domain.ErrValidation, "不支持的发现页榜单模式: "+req.Mode)
	}

	page := req.Page
	if page < 1 {
		page = 1
	}

	return FeedRequest{
		Source: src,
		Mode:   mode,
		Query:  strings.TrimSpace(req.Query),
		Page:   page,
	}, nil
}

// FetchFeed retrieves discovery items from cache or upstream official APIs and
// populates inLibraryGameId against libraryGames.
func (s *Service) FetchFeed(ctx context.Context, rawReq FeedRequest, libraryGames []domain.Game) (FeedResult, error) {
	req, err := NormalizeRequest(rawReq)
	if err != nil {
		return FeedResult{}, err
	}

	if s.Cache != nil {
		if cached, ok := s.Cache.Get(req); ok {
			cached.Items = MarkInLibrary(cached.Items, libraryGames)
			return cached, nil
		}
	}

	var (
		items   []Item
		hasMore bool
	)
	switch req.Source {
	case SourceVNDB:
		items, hasMore, err = s.fetchVNDB(ctx, req)
	case SourceYmGal:
		items, hasMore, err = s.fetchYmGal(ctx, req)
	case SourceBangumi:
		items, hasMore, err = s.fetchBangumi(ctx, req)
	}
	if err != nil {
		return FeedResult{}, err
	}

	if items == nil {
		items = []Item{}
	}
	res := FeedResult{
		Source:    req.Source,
		Mode:      req.Mode,
		Query:     req.Query,
		Page:      req.Page,
		HasMore:   hasMore,
		Cached:    false,
		FetchedAt: s.now().UTC().Format(time.RFC3339),
		Items:     items,
	}
	if s.Cache != nil {
		_ = s.Cache.Put(req, res)
	}
	res.Items = MarkInLibrary(res.Items, libraryGames)
	return res, nil
}

// MarkInLibrary populates InLibraryGameID when an item matches an existing game
// by (metadataSource, metadataSourceId) or normalized title/originalTitle.
func MarkInLibrary(items []Item, games []domain.Game) []Item {
	if len(items) == 0 {
		return items
	}
	bySource := make(map[string]string, len(games))
	byTitle := make(map[string]string, len(games)*2)
	for _, g := range games {
		if src := strings.ToLower(strings.TrimSpace(g.MetadataSource)); src != "" && strings.TrimSpace(g.MetadataSourceID) != "" {
			bySource[src+":"+strings.ToLower(strings.TrimSpace(g.MetadataSourceID))] = g.ID
		}
		for _, t := range []string{g.Title, g.OriginalTitle} {
			if norm := metadata.NormalizeSearchText(t); norm != "" {
				if _, exists := byTitle[norm]; !exists {
					byTitle[norm] = g.ID
				}
			}
		}
	}

	out := make([]Item, len(items))
	copy(out, items)
	for i := range out {
		out[i].InLibraryGameID = ""
		key := strings.ToLower(strings.TrimSpace(out[i].Source)) + ":" + strings.ToLower(strings.TrimSpace(out[i].SourceID))
		if gid, ok := bySource[key]; ok {
			out[i].InLibraryGameID = gid
			continue
		}
		for _, t := range []string{out[i].Title, out[i].OriginalTitle} {
			if norm := metadata.NormalizeSearchText(t); norm != "" {
				if gid, ok := byTitle[norm]; ok {
					out[i].InLibraryGameID = gid
					break
				}
			}
		}
	}
	return out
}
