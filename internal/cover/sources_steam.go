package cover

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

// AttemptRecord captures whether an outbound cover request completed or failed.
type AttemptRecord struct {
	Source          string
	ProviderID      string
	OK              bool
	NoMatch         bool
	HTTPStatus      int
	Status          domain.NetStatusCode
	ErrorKind       string
	IsImageDownload bool
	Err             error
}

func attemptFromOutcome(out netclient.Outcome) AttemptRecord {
	return AttemptRecord{
		OK:         out.OK(),
		NoMatch:    out.Status == domain.NetStatusNoMatch,
		HTTPStatus: out.HTTPStatus,
		Status:     out.Status,
		ErrorKind:  out.Diagnostic.ErrorKind,
		Err:        out.Err,
	}
}

// DownloadFunc downloads rawURL, validates landscape dimensions, caches the file,
// and returns a CoverCandidate or nil if ineligible/failed.
type DownloadFunc func(ctx context.Context, rawURL, source string, sourceWeight float64, reason string) *domain.CoverCandidate

func candidateID(parts ...string) string {
	sum := sha1.Sum([]byte(strings.Join(parts, ":")))
	return hex.EncodeToString(sum[:])
}

func steamFallbackExecutableQuery(game domain.Game) string {
	if game.ExecutablePath == "" {
		return ""
	}
	base := filepath.Base(game.ExecutablePath)
	stem := strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
	if metadata.IsGenericSearchText(stem) {
		return ""
	}
	return stem
}

// SteamCoverSource searches Steam Store APIs and CDN assets for landscape covers.
type SteamCoverSource struct {
	Client       *netclient.Client
	StoreBaseURL string
	CDNBaseURL   string
}

func (s *SteamCoverSource) storeBase() string {
	b := strings.TrimRight(strings.TrimSpace(s.StoreBaseURL), "/")
	if b == "" {
		return "https://store.steampowered.com"
	}
	return b
}

func (s *SteamCoverSource) cdnBase() string {
	b := strings.TrimRight(strings.TrimSpace(s.CDNBaseURL), "/")
	if b == "" {
		return "https://cdn.cloudflare.steamstatic.com"
	}
	return b
}

// FindByAppID fetches Steam CDN hero banners, capsules, page backgrounds, and screenshots for an explicit AppID.
func (s *SteamCoverSource) FindByAppID(
	ctx context.Context,
	appID int,
	titleHint string,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	var seenMu sync.Mutex
	return s.fetchAppCandidates(ctx, appID, titleHint, 1.0, &seenMu, make(map[string]struct{}), download, record, true)
}

func (s *SteamCoverSource) fetchAppCandidates(
	ctx context.Context,
	appID int,
	titleHint string,
	confidence float64,
	seenMu *sync.Mutex,
	seenURL map[string]struct{},
	download DownloadFunc,
	record func(AttemptRecord),
	allowUnknownType bool,
) []domain.CoverCandidate {
	if s == nil || s.Client == nil || appID <= 0 || ctx.Err() != nil {
		return nil
	}
	reqURL := fmt.Sprintf("%s/api/appdetails?appids=%d&filters=basic,screenshots", s.storeBase(), appID)
	var rawMap map[string]struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	out := s.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 7000}, &rawMap)
	record(attemptFromOutcome(out))

	var details struct {
		Type          string `json:"type"`
		Name          string `json:"name"`
		HeaderImage   string `json:"header_image"`
		BackgroundRaw string `json:"background_raw"`
		Screenshots   []struct {
			PathFull      string `json:"path_full"`
			PathThumbnail string `json:"path_thumbnail"`
		} `json:"screenshots"`
	}
	if out.OK() {
		if entry, ok := rawMap[fmt.Sprintf("%d", appID)]; ok && len(entry.Data) > 0 {
			if err := json.Unmarshal(entry.Data, &details); err == nil {
				if !allowUnknownType && details.Type != "" && details.Type != "game" {
					return nil
				}
			}
		} else if !allowUnknownType {
			return nil
		}
	} else if !allowUnknownType {
		return nil
	}

	type steamAsset struct {
		url    string
		source string
		weight float64
	}
	assets := []steamAsset{
		{url: fmt.Sprintf("%s/steam/apps/%d/library_hero_2x.jpg", s.cdnBase(), appID), source: "Steam", weight: 158},
		{url: fmt.Sprintf("%s/steam/apps/%d/library_hero.jpg", s.cdnBase(), appID), source: "Steam", weight: 155},
		{url: fmt.Sprintf("%s/steam/apps/%d/page_bg_raw.jpg", s.cdnBase(), appID), source: "Steam", weight: 150},
		{url: fmt.Sprintf("%s/steam/apps/%d/capsule_616x353.jpg", s.cdnBase(), appID), source: "Steam", weight: 144},
		{url: fmt.Sprintf("%s/steam/apps/%d/header.jpg", s.cdnBase(), appID), source: "Steam", weight: 142},
	}
	if details.BackgroundRaw != "" {
		assets = append(assets, steamAsset{url: details.BackgroundRaw, source: "Steam", weight: 152})
	}
	if details.HeaderImage != "" {
		assets = append(assets, steamAsset{url: details.HeaderImage, source: "Steam", weight: 143})
	}
	for idx, ss := range details.Screenshots {
		if idx >= 4 {
			break
		}
		if ss.PathFull != "" {
			assets = append(assets, steamAsset{url: ss.PathFull, source: "Steam 截图", weight: 118 - float64(idx*2)})
		} else if ss.PathThumbnail != "" {
			assets = append(assets, steamAsset{url: ss.PathThumbnail, source: "Steam 截图", weight: 112 - float64(idx*2)})
		}
	}

	title := details.Name
	if title == "" {
		title = titleHint
	}

	var tasks []downloadTask
	for _, a := range assets {
		if a.url == "" {
			continue
		}
		seenMu.Lock()
		_, dup := seenURL[a.url]
		if !dup {
			seenURL[a.url] = struct{}{}
		}
		seenMu.Unlock()
		if dup {
			continue
		}
		weight := a.weight + confidence*28 - float64(len(tasks)*2)
		tasks = append(tasks, downloadTask{
			url:          a.url,
			source:       a.source,
			sourceWeight: weight,
			reason:       fmt.Sprintf("%s / Steam %d", title, appID),
		})
		if len(tasks) >= 12 {
			break
		}
	}
	return downloadParallel(ctx, 4, 6, tasks, download)
}

// FindCandidates queries Steam storesearch and appdetails for game covers.
func (s *SteamCoverSource) FindCandidates(
	ctx context.Context,
	game domain.Game,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	return s.FindCandidatesWithIdentity(ctx, DefaultIdentity(game), download, record)
}

// FindCandidatesWithIdentity uses cross-linked Steam AppIDs first and fans out
// multilingual store searches concurrently to avoid serial Steam lookup stalls.
func (s *SteamCoverSource) FindCandidatesWithIdentity(
	ctx context.Context,
	id ResolvedIdentity,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if s == nil || s.Client == nil || ctx.Err() != nil {
		return nil
	}

	var seenMu sync.Mutex
	seenURL := make(map[string]struct{})
	var candidates []domain.CoverCandidate

	// 1. Direct lookup for known or cross-linked Steam AppIDs in parallel.
	if len(id.SteamAppIDs) > 0 {
		limit := len(id.SteamAppIDs)
		if limit > 2 {
			limit = 2
		}
		perApp := make([][]domain.CoverCandidate, limit)
		var wg sync.WaitGroup
		wg.Add(limit)
		for i := 0; i < limit; i++ {
			idx := i
			appID := id.SteamAppIDs[idx]
			go func() {
				defer wg.Done()
				perApp[idx] = s.fetchAppCandidates(ctx, appID, id.EnrichedGame.Title, 1.0, &seenMu, seenURL, download, record, true)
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

	// 2. Concurrent storesearch across English, Japanese, Chinese, and executable queries.
	rawQueries := make([]string, 0, 8)
	rawQueries = append(rawQueries, id.EnglishQueries...)
	rawQueries = append(rawQueries, id.ChineseQueries...)
	rawQueries = append(rawQueries, id.JapaneseQueries...)
	if exeQ := steamFallbackExecutableQuery(id.EnrichedGame); exeQ != "" {
		rawQueries = append(rawQueries, exeQ)
	}
	queries := dedupeCoverQueries(rawQueries, 5)
	if len(queries) == 0 {
		return candidates
	}

	type storeReq struct {
		q    string
		lang string
		cc   string
	}
	reqs := make([]storeReq, 0, len(queries)+2)
	for idx, q := range queries {
		if hasLatinLetter(q) && !hasHan(q) && !hasKana(q) {
			reqs = append(reqs, storeReq{q: q, lang: "english", cc: "us"})
		} else {
			reqs = append(reqs, storeReq{q: q, lang: "schinese", cc: "cn"})
			if idx == 0 {
				reqs = append(reqs, storeReq{q: q, lang: "english", cc: "us"})
			}
		}
	}

	type steamMatch struct {
		appID      int
		name       string
		confidence float64
	}
	reqKeys := make([]string, len(reqs))
	for i := range reqs {
		reqKeys[i] = strconv.Itoa(i)
	}
	perReq := fanOutQueries(ctx, reqKeys, 4, func(qCtx context.Context, idxStr string) []steamMatch {
		idx, _ := strconv.Atoi(idxStr)
		r := reqs[idx]
		reqURL := fmt.Sprintf("%s/api/storesearch/?term=%s&l=%s&cc=%s", s.storeBase(), url.QueryEscape(r.q), r.lang, r.cc)
		var resp struct {
			Items []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"items"`
		}
		out := s.Client.RequestJSON(qCtx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 6500}, &resp)
		record(attemptFromOutcome(out))
		if !out.OK() {
			return nil
		}
		var outMatches []steamMatch
		for _, item := range resp.Items {
			if item.ID <= 0 || item.Name == "" {
				continue
			}
			conf := maxVariantSimilarity(id.EnrichedGame, item.Name)
			if conf < 0.58 {
				continue
			}
			outMatches = append(outMatches, steamMatch{appID: item.ID, name: item.Name, confidence: conf})
		}
		return outMatches
	})

	bestByApp := make(map[int]steamMatch)
	for _, list := range perReq {
		for _, m := range list {
			if prev, ok := bestByApp[m.appID]; !ok || m.confidence > prev.confidence {
				bestByApp[m.appID] = m
			}
		}
	}

	matches := make([]steamMatch, 0, len(bestByApp))
	for _, m := range bestByApp {
		matches = append(matches, m)
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].confidence > matches[j].confidence })
	if len(matches) > 2 {
		matches = matches[:2]
	}

	if len(matches) == 0 {
		return candidates
	}
	perMatch := make([][]domain.CoverCandidate, len(matches))
	var wg sync.WaitGroup
	wg.Add(len(matches))
	for i, m := range matches {
		idx := i
		match := m
		go func() {
			defer wg.Done()
			perMatch[idx] = s.fetchAppCandidates(ctx, match.appID, match.name, match.confidence, &seenMu, seenURL, download, record, false)
		}()
	}
	wg.Wait()
	for _, grp := range perMatch {
		candidates = append(candidates, grp...)
	}
	return candidates
}
