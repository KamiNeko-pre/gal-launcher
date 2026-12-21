package cover

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const defaultSteamGridDBBaseURL = "https://www.steamgriddb.com"

// SteamGridDBCoverSource fetches widescreen hero banners (1920x620 / 3840x1240)
// and landscape grids (920x430 / 460x215) concurrently from SteamGridDB v2 API
// using verified Steam AppIDs and multilingual title queries.
type SteamGridDBCoverSource struct {
	Client  *netclient.Client
	BaseURL string
}

func (s *SteamGridDBCoverSource) baseURL() string {
	b := strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	if b == "" {
		return defaultSteamGridDBBaseURL
	}
	return b
}

type sgdbAsset struct {
	ID       int    `json:"id"`
	URL      string `json:"url"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Score    int    `json:"score"`
	Epilepsy bool   `json:"epilepsy"`
}

// FindCandidates queries SteamGridDB heroes and wide grids using baseline game identity.
func (s *SteamGridDBCoverSource) FindCandidates(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	return s.FindCandidatesWithIdentity(ctx, DefaultIdentity(game), settings, download, record)
}

// FindCandidatesWithIdentity queries SteamGridDB heroes and wide grids concurrently
// using cross-database Steam AppIDs and normalized English/Romaji/Japanese titles.
// When no API key is configured, it returns nil immediately without network calls.
func (s *SteamGridDBCoverSource) FindCandidatesWithIdentity(
	ctx context.Context,
	id ResolvedIdentity,
	settings domain.ProviderSettings,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if s == nil || s.Client == nil || ctx.Err() != nil {
		return nil
	}
	apiKey := strings.TrimSpace(settings.SteamGridDBAPIKey)
	if apiKey == "" {
		return nil
	}

	headers := map[string]string{
		"Authorization": "Bearer " + apiKey,
		"Accept":        "application/json",
	}

	var (
		seenMu  sync.Mutex
		seenURL = make(map[string]struct{})
	)
	claimURL := func(raw string) bool {
		seenMu.Lock()
		defer seenMu.Unlock()
		if _, dup := seenURL[raw]; dup {
			return false
		}
		seenURL[raw] = struct{}{}
		return true
	}

	fetchAssetEndpoint := func(epCtx context.Context, endpoint, sourceLabel string, baseWeight float64, reason string, maxItems int) []domain.CoverCandidate {
		reqURL := s.baseURL() + endpoint
		var resp struct {
			Success bool        `json:"success"`
			Data    []sgdbAsset `json:"data"`
		}
		out := s.Client.RequestJSON(epCtx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{
			TimeoutMs: 7000,
			Headers:   headers,
		}, &resp)
		record(attemptFromOutcome(out))
		if !out.OK() || !resp.Success || len(resp.Data) == 0 {
			return nil
		}
		assets := make([]sgdbAsset, 0, len(resp.Data))
		for _, a := range resp.Data {
			if a.URL == "" || a.Epilepsy {
				continue
			}
			if a.Width > 0 && a.Height > 0 && !IsLandscapeCoverDimensions(a.Width, a.Height) {
				continue
			}
			assets = append(assets, a)
		}
		sort.SliceStable(assets, func(i, j int) bool {
			if assets[i].Score != assets[j].Score {
				return assets[i].Score > assets[j].Score
			}
			return assets[i].Width*assets[i].Height > assets[j].Width*assets[j].Height
		})
		if len(assets) > 6 {
			assets = assets[:6]
		}
		tasks := make([]downloadTask, 0, len(assets))
		for idx, a := range assets {
			if !claimURL(a.URL) {
				continue
			}
			tasks = append(tasks, downloadTask{
				url:          a.URL,
				source:       sourceLabel,
				sourceWeight: baseWeight - float64(idx*3),
				reason:       reason,
			})
		}
		got := downloadParallel(epCtx, 4, maxItems, tasks, download)
		for i := range got {
			got[i].ProviderID = "steamgriddb"
		}
		return got
	}

	// Fetch both heroes and wide grids concurrently for a given Steam AppID or SGDB Game ID.
	fetchSteamPair := func(appID int) []domain.CoverCandidate {
		var wg sync.WaitGroup
		var heroes, grids []domain.CoverCandidate
		wg.Add(2)
		go func() {
			defer wg.Done()
			heroes = fetchAssetEndpoint(ctx, fmt.Sprintf("/api/v2/heroes/steam/%d", appID), "SteamGridDB", 160, fmt.Sprintf("Steam %d / SteamGridDB Hero", appID), 4)
		}()
		go func() {
			defer wg.Done()
			grids = fetchAssetEndpoint(ctx, fmt.Sprintf("/api/v2/grids/steam/%d?dimensions=920x430,460x215", appID), "SteamGridDB 宽卡", 148, fmt.Sprintf("Steam %d / SteamGridDB 宽卡", appID), 3)
		}()
		wg.Wait()
		return append(heroes, grids...)
	}

	var candidates []domain.CoverCandidate

	// 1. Direct lookup using Steam AppIDs discovered from game metadata, VNDB, or YmGal.
	if len(id.SteamAppIDs) > 0 {
		appLimit := len(id.SteamAppIDs)
		if appLimit > 2 {
			appLimit = 2
		}
		var wg sync.WaitGroup
		perApp := make([][]domain.CoverCandidate, appLimit)
		wg.Add(appLimit)
		for i := 0; i < appLimit; i++ {
			idx := i
			appID := id.SteamAppIDs[idx]
			go func() {
				defer wg.Done()
				perApp[idx] = fetchSteamPair(appID)
			}()
		}
		wg.Wait()
		for _, grp := range perApp {
			candidates = append(candidates, grp...)
		}
		if len(candidates) >= 3 {
			return candidates
		}
	}

	// 2. Concurrent title autocomplete using normalized English/Romaji/Japanese queries.
	queries := id.EnglishQueries
	if len(queries) == 0 {
		queries = coverTitleQueries(id.EnrichedGame, 3)
	}
	if len(queries) > 3 {
		queries = queries[:3]
	}

	type sgdbMatch struct {
		id   int
		name string
		conf float64
	}
	perQuery := fanOutQueries(ctx, queries, 3, func(qCtx context.Context, q string) []sgdbMatch {
		reqURL := fmt.Sprintf("%s/api/v2/search/autocomplete/%s", s.baseURL(), url.PathEscape(q))
		var resp struct {
			Success bool `json:"success"`
			Data    []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"data"`
		}
		out := s.Client.RequestJSON(qCtx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{
			TimeoutMs: 7000,
			Headers:   headers,
		}, &resp)
		record(attemptFromOutcome(out))
		if !out.OK() || !resp.Success {
			return nil
		}
		var matches []sgdbMatch
		for _, item := range resp.Data {
			if item.ID <= 0 || strings.TrimSpace(item.Name) == "" {
				continue
			}
			conf := maxVariantSimilarity(id.EnrichedGame, item.Name)
			if conf < 0.58 {
				continue
			}
			matches = append(matches, sgdbMatch{id: item.ID, name: item.Name, conf: conf})
		}
		return matches
	})

	bestByID := make(map[int]sgdbMatch)
	for _, list := range perQuery {
		for _, m := range list {
			if prev, ok := bestByID[m.id]; !ok || m.conf > prev.conf {
				bestByID[m.id] = m
			}
		}
	}
	if len(bestByID) == 0 {
		return candidates
	}

	matches := make([]sgdbMatch, 0, len(bestByID))
	for _, m := range bestByID {
		matches = append(matches, m)
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].conf > matches[j].conf })
	if len(matches) > 2 {
		matches = matches[:2]
	}

	var wg sync.WaitGroup
	perGame := make([][]domain.CoverCandidate, len(matches)*2)
	for idx, m := range matches {
		m := m
		baseIdx := idx * 2
		wg.Add(2)
		go func() {
			defer wg.Done()
			perGame[baseIdx] = fetchAssetEndpoint(
				ctx,
				fmt.Sprintf("/api/v2/heroes/game/%d", m.id),
				"SteamGridDB",
				158,
				fmt.Sprintf("%s / SGDB %s Hero", m.name, strconv.Itoa(m.id)),
				4,
			)
		}()
		go func() {
			defer wg.Done()
			perGame[baseIdx+1] = fetchAssetEndpoint(
				ctx,
				fmt.Sprintf("/api/v2/grids/game/%d?dimensions=920x430,460x215", m.id),
				"SteamGridDB 宽卡",
				146,
				fmt.Sprintf("%s / SGDB %s 宽卡", m.name, strconv.Itoa(m.id)),
				3,
			)
		}()
	}
	wg.Wait()
	for _, grp := range perGame {
		candidates = append(candidates, grp...)
	}
	return candidates
}
