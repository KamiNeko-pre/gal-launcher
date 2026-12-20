package metadata

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const (
	defaultGalgameWikiBaseURL = "https://www.galgamewiki.com"
	maxWikiDetailsPerLookup   = 3
	wikiSearchCacheTTL        = 5 * time.Minute
)

// GalgameWikiRawDetail models the JSON payload from /wp-json/galgame-launcher/v1/games/{id}.
type GalgameWikiRawDetail struct {
	PostID      int      `json:"post_id"`
	Title       string   `json:"title"`
	Excerpt     string   `json:"excerpt"`
	CoverURL    string   `json:"cover_url"`
	Permalink   string   `json:"permalink"`
	ContentHTML string   `json:"content_html"`
	Categories  []string `json:"categories"`
	Tags        []string `json:"tags"`
}

// GalgameWikiDetail is the normalized, sanitized game detail from GalgameWiki.
type GalgameWikiDetail struct {
	ID            string
	Title         string
	OriginalTitle string
	TitleAliases  []string
	Developer     string
	ReleaseDate   string
	Description   string
	CoverURL      string
	Permalink     string
	Categories    []string
	Tags          []string
}

type wikiCacheEntry struct {
	createdAt time.Time
	items     []GalgameWikiDetail
}

// GalgameWikiClient queries the GalgameWiki API using netclient.
type GalgameWikiClient struct {
	Client  *netclient.Client
	BaseURL string
	Now     func() time.Time

	mu    sync.Mutex
	cache map[string]wikiCacheEntry
}

func (c *GalgameWikiClient) baseURL() string {
	b := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if b == "" {
		return defaultGalgameWikiBaseURL
	}
	return b
}

func (c *GalgameWikiClient) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

var (
	reNumericID    = regexp.MustCompile(`^\d+$`)
	reWikiSubtitle = regexp.MustCompile(`[～~－—：:]|\s+-\s*`)
)

// GetByID fetches a single GalgameWiki game detail by numeric ID.
func (c *GalgameWikiClient) GetByID(ctx context.Context, id string) (*GalgameWikiDetail, netclient.Outcome, error) {
	id = strings.TrimSpace(id)
	if !reNumericID.MatchString(id) {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}, domain.NewError(domain.ErrValidation, "无效的 GalgameWiki 条目")
	}
	var raw GalgameWikiRawDetail
	reqURL := fmt.Sprintf("%s/wp-json/galgame-launcher/v1/games/%s", c.baseURL(), id)
	out := c.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 7000}, &raw)
	if !out.OK() {
		return nil, out, classifyNetOutcomeError("GalgameWiki", out, nil)
	}
	if raw.PostID <= 0 {
		out.Status = domain.NetStatusNoMatch
		return nil, out, domain.NewError(domain.ErrNoMatch, "GalgameWiki 详情不可用")
	}
	detail := NormalizeGalgameWikiDetail(raw)
	return &detail, out, nil
}

// Search searches GalgameWiki index and fetches up to 3 top-ranked game details
// with bounded concurrency (<= 2).
func (c *GalgameWikiClient) Search(ctx context.Context, query string) ([]GalgameWikiDetail, netclient.Outcome, error) {
	keyword := strings.Join(strings.Fields(CleanText(query)), " ")
	if keyword == "" {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}, nil
	}

	cacheKey := strings.ToLower(keyword)
	c.mu.Lock()
	if c.cache != nil {
		if entry, ok := c.cache[cacheKey]; ok && c.now().Sub(entry.createdAt) < wikiSearchCacheTTL {
			items := append([]GalgameWikiDetail(nil), entry.items...)
			c.mu.Unlock()
			return items, netclient.Outcome{Status: domain.NetStatusSuccess}, nil
		}
	}
	c.mu.Unlock()

	type indexHit struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
	}
	searchIndex := func(term string) ([]indexHit, netclient.Outcome, error) {
		reqURL := fmt.Sprintf("%s/wp-json/wp/v2/search?search=%s&type=post&subtype=post&page=1&per_page=30",
			c.baseURL(), url.QueryEscape(term))
		var hits []indexHit
		out := c.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 6500}, &hits)
		if !out.OK() {
			return nil, out, classifyNetOutcomeError("GalgameWiki", out, nil)
		}
		return hits, out, nil
	}

	hits, out, err := searchIndex(keyword)
	if err != nil {
		return nil, out, err
	}
	if len(hits) == 0 {
		parts := reWikiSubtitle.Split(keyword, 2)
		mainTitle := strings.TrimSpace(parts[0])
		if mainTitle != "" && mainTitle != keyword && len([]rune(CompactTitle(mainTitle))) >= 3 {
			hits, out, err = searchIndex(mainTitle)
			if err != nil {
				return nil, out, err
			}
		}
	}

	type scoredID struct {
		id    string
		score float64
	}
	seenIDs := make(map[string]struct{})
	var ranked []scoredID
	for _, h := range hits {
		if h.ID <= 0 {
			continue
		}
		idStr := strconv.Itoa(h.ID)
		if _, dup := seenIDs[idStr]; dup {
			continue
		}
		seenIDs[idStr] = struct{}{}
		_, _, aliases := splitWikiTitle(h.Title)
		ranked = append(ranked, scoredID{id: idStr, score: wikiTitleScore(keyword, aliases)})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		return ranked[i].score > ranked[j].score
	})
	if len(ranked) > maxWikiDetailsPerLookup {
		ranked = ranked[:maxWikiDetailsPerLookup]
	}

	if len(ranked) == 0 {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}, nil
	}

	details := make([]*GalgameWikiDetail, len(ranked))
	sem := make(chan struct{}, 2)
	var wg sync.WaitGroup
	for i, r := range ranked {
		wg.Add(1)
		go func(idx int, id string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			d, _, derr := c.GetByID(ctx, id)
			if derr == nil && d != nil {
				details[idx] = d
			}
		}(i, r.id)
	}
	wg.Wait()

	var available []GalgameWikiDetail
	var games []GalgameWikiDetail
	for _, d := range details {
		if d != nil {
			available = append(available, *d)
			if isWikiGameDetail(*d) {
				games = append(games, *d)
			}
		}
	}
	if len(ranked) > 0 && len(available) == 0 {
		return nil, netclient.Outcome{Status: domain.NetStatusNetworkErr}, domain.NewError(domain.ErrNetwork, "GalgameWiki 详情不可用")
	}

	c.mu.Lock()
	if c.cache == nil {
		c.cache = make(map[string]wikiCacheEntry)
	}
	c.cache[cacheKey] = wikiCacheEntry{
		createdAt: c.now(),
		items:     append([]GalgameWikiDetail(nil), games...),
	}
	c.mu.Unlock()

	return games, netclient.Outcome{Status: domain.NetStatusSuccess}, nil
}
