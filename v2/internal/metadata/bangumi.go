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

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const (
	defaultBangumiAPIBaseURL = "https://api.bgm.tv"
	defaultBangumiWebBaseURL = "https://bgm.tv"

	// bangumiLegacyMaxResults aligns /search/subject/{query} max_results with
	// Service's candidate pool cap (maxSearchCandidates = 12, within Bangumi's
	// legacy API cap of 25).
	bangumiLegacyMaxResults = maxSearchCandidates
)

// BangumiInfoboxItem models a key/value item in Bangumi's subject infobox.
type BangumiInfoboxItem struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Value any    `json:"value"`
}

// BangumiTag represents a tag entry with vote count on a Bangumi subject.
type BangumiTag struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// BangumiSubject models Bangumi v0 subject responses.
type BangumiSubject struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	NameCN  string `json:"name_cn"`
	Summary string `json:"summary"`
	Date    string `json:"date"`
	Rank    int    `json:"rank"`
	Images  struct {
		Large  string `json:"large"`
		Common string `json:"common"`
	} `json:"images"`
	Rating struct {
		Score float64 `json:"score"`
		Total int     `json:"total"`
		Rank  int     `json:"rank"`
	} `json:"rating"`
	Infobox  []BangumiInfoboxItem `json:"infobox"`
	Tags     []BangumiTag         `json:"tags"`
	MetaTags []string             `json:"meta_tags"`
}

// BangumiSearchItem represents a confidence-scored Bangumi API or web match.
type BangumiSearchItem struct {
	ID         int
	Title      string
	Subtitle   string
	Info       string
	Summary    string
	Score      float64
	ScoreCount int
	Rank       int
	CoverURL   string
	Confidence float64
}

// BangumiClient queries Bangumi API and search pages using netclient.
type BangumiClient struct {
	Client     *netclient.Client
	APIBaseURL string
	WebBaseURL string
}

func (c *BangumiClient) apiBase() string {
	b := strings.TrimRight(strings.TrimSpace(c.APIBaseURL), "/")
	if b == "" {
		return defaultBangumiAPIBaseURL
	}
	return b
}

func (c *BangumiClient) webBase() string {
	b := strings.TrimRight(strings.TrimSpace(c.WebBaseURL), "/")
	if b == "" {
		return defaultBangumiWebBaseURL
	}
	return b
}

// SearchSubjects queries POST /v0/search/subjects for game subjects (type=4).
func (c *BangumiClient) SearchSubjects(ctx context.Context, query string) ([]BangumiSubject, netclient.Outcome) {
	body := map[string]any{
		"keyword": query,
		"filter": map[string]any{
			"type": []int{4},
			"nsfw": true,
		},
		"sort": "match",
	}
	var resp struct {
		Data []BangumiSubject `json:"data"`
	}
	out := c.Client.RequestJSON(ctx, http.MethodPost, c.apiBase()+"/v0/search/subjects", body, domain.NetRequestOptions{TimeoutMs: 10000}, &resp)
	if !out.OK() {
		return nil, out
	}
	return resp.Data, out
}

// GetSubject fetches a subject by numeric ID via GET /v0/subjects/{id}.
func (c *BangumiClient) GetSubject(ctx context.Context, subjectID int) (*BangumiSubject, netclient.Outcome) {
	if subjectID <= 0 {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}
	}
	var subj BangumiSubject
	out := c.Client.RequestJSON(ctx, http.MethodGet, fmt.Sprintf("%s/v0/subjects/%d", c.apiBase(), subjectID), nil, domain.NetRequestOptions{TimeoutMs: 10000}, &subj)
	if !out.OK() {
		if out.HTTPStatus == http.StatusNotFound {
			out.Status = domain.NetStatusNoMatch
		}
		return nil, out
	}
	if subj.ID <= 0 {
		out.Status = domain.NetStatusNoMatch
		return nil, out
	}
	return &subj, out
}

var (
	reBgmItemBlock = regexp.MustCompile(`(?is)<li\b[^>]*id=["']item_\d+["'][^>]*>.*?</li>`)
	reBgmHrefID    = regexp.MustCompile(`(?i)<a\b[^>]*href=["']/subject/(\d+)["']`)
	reBgmCover     = regexp.MustCompile(`(?i)<img\b[^>]*src=["']([^"']+)["'][^>]*class=["']cover["']`)
	reBgmResize    = regexp.MustCompile(`/r/\d+/`)
	reBgmTitle     = regexp.MustCompile(`(?is)<a\b[^>]*href=["']/subject/\d+["'][^>]*class=["']l["'][^>]*>(.*?)</a>`)
	reBgmSubtitle  = regexp.MustCompile(`(?is)<small\b[^>]*class=["']grey["'][^>]*>(.*?)</small>`)
	reBgmInfo      = regexp.MustCompile(`(?is)<p\b[^>]*class=["']info tip["'][^>]*>(.*?)</p>`)
	reBgmScore     = regexp.MustCompile(`(?i)<small\b[^>]*class=["']fade["'][^>]*>([\d.]+)</small>`)
	reBgmCount     = regexp.MustCompile(`(\d+)\s*人评分`)
	reBgmRank      = regexp.MustCompile(`(?i)Rank\s*</small>\s*(\d+)`)
)

// ParseBangumiSearchHTML parses Bangumi subject search HTML into scored items.
func ParseBangumiSearchHTML(htmlDoc, query string) []BangumiSearchItem {
	blocks := reBgmItemBlock.FindAllString(htmlDoc, -1)
	items := make([]BangumiSearchItem, 0, len(blocks))
	for _, block := range blocks {
		idMatch := reBgmHrefID.FindStringSubmatch(block)
		if len(idMatch) < 2 {
			continue
		}
		id, err := strconv.Atoi(idMatch[1])
		if err != nil || id <= 0 {
			continue
		}
		coverURL := ""
		if cm := reBgmCover.FindStringSubmatch(block); len(cm) >= 2 {
			raw := reBgmResize.ReplaceAllString(cm[1], "/")
			if strings.HasPrefix(raw, "//") {
				raw = "https:" + raw
			}
			if u, err := url.Parse(raw); err == nil {
				base, _ := url.Parse("https://bgm.tv")
				coverURL = base.ResolveReference(u).String()
			}
		}
		title := ""
		if tm := reBgmTitle.FindStringSubmatch(block); len(tm) >= 2 {
			title = StripHTML(tm[1])
		}
		subtitle := ""
		if sm := reBgmSubtitle.FindStringSubmatch(block); len(sm) >= 2 {
			subtitle = StripHTML(sm[1])
		}
		info := ""
		if im := reBgmInfo.FindStringSubmatch(block); len(im) >= 2 {
			info = StripHTML(im[1])
		}
		score := 0.0
		if scm := reBgmScore.FindStringSubmatch(block); len(scm) >= 2 {
			score, _ = strconv.ParseFloat(scm[1], 64)
		}
		scoreCount := 0
		if cntm := reBgmCount.FindStringSubmatch(block); len(cntm) >= 2 {
			scoreCount, _ = strconv.Atoi(cntm[1])
		}
		rank := 0
		if rkm := reBgmRank.FindStringSubmatch(block); len(rkm) >= 2 {
			rank, _ = strconv.Atoi(rkm[1])
		}

		conf := scoreBangumiMatch(query, title, subtitle, scoreCount)
		items = append(items, BangumiSearchItem{
			ID:         id,
			Title:      title,
			Subtitle:   subtitle,
			Info:       info,
			Score:      score,
			ScoreCount: scoreCount,
			Rank:       rank,
			CoverURL:   coverURL,
			Confidence: conf,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Confidence != items[j].Confidence {
			return items[i].Confidence > items[j].Confidence
		}
		return items[i].ScoreCount > items[j].ScoreCount
	})
	return items
}

func scoreBangumiMatch(query, name, nameCN string, scoreCount int) float64 {
	// LookupRating auto-binds without a manual review stage, so require strict
	// edition-signature equality per title field to avoid binding sequel/FD/Plus
	// ratings (e.g. "白色相簿" <- "白色相簿2", "甜蜜女友2" <- "甜蜜女友2+") to base titles.
	qEd := EditionSignature(query)
	titleScore := 0.0
	if EditionSignature(name) == qEd {
		if s := Similarity(query, name); s > titleScore {
			titleScore = s
		}
	}
	if EditionSignature(nameCN) == qEd {
		if s := Similarity(query, nameCN); s > titleScore {
			titleScore = s
		}
	}
	if titleScore == 0 {
		return 0
	}
	nq := NormalizeSearchText(query)
	exact := nq != "" && ((EditionSignature(name) == qEd && NormalizeSearchText(name) == nq) || (EditionSignature(nameCN) == qEd && NormalizeSearchText(nameCN) == nq))
	conf := titleScore
	if exact {
		conf += 0.45
	}
	if scoreCount >= 20 {
		conf += 0.12
	}
	return conf
}

// SearchWeb queries Bangumi HTML search page as an additional recall path,
// falling back to bangumi.tv if default bgm.tv is blocked or unreachable.
func (c *BangumiClient) SearchWeb(ctx context.Context, query string) ([]BangumiSearchItem, netclient.Outcome) {
	reqURL := fmt.Sprintf("%s/subject_search/%s?cat=4", c.webBase(), url.PathEscape(query))
	body, _, out := c.Client.FetchText(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 12000})
	if !out.OK() && strings.TrimSpace(c.WebBaseURL) == "" && ctx.Err() == nil {
		mirrorURL := fmt.Sprintf("https://bangumi.tv/subject_search/%s?cat=4", url.PathEscape(query))
		if mBody, _, mOut := c.Client.FetchText(ctx, http.MethodGet, mirrorURL, nil, domain.NetRequestOptions{TimeoutMs: 12000}); mOut.OK() {
			return ParseBangumiSearchHTML(mBody, query), mOut
		}
	}
	if !out.OK() {
		return nil, out
	}
	return ParseBangumiSearchHTML(body, query), out
}

// SearchLegacyItems queries Bangumi's classic subject search endpoint
// (GET /search/subject/{query}?type=4&responseGroup=large), which retains CJK
// and NSFW subjects that /v0/search/subjects misses or omits unauthenticated.
func (c *BangumiClient) SearchLegacyItems(ctx context.Context, query string) ([]BangumiSearchItem, netclient.Outcome) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}
	}
	reqURL := fmt.Sprintf("%s/search/subject/%s?type=4&responseGroup=large&max_results=%d", c.apiBase(), url.PathEscape(q), bangumiLegacyMaxResults)
	var resp struct {
		Results int `json:"results"`
		List    []struct {
			ID      int    `json:"id"`
			Name    string `json:"name"`
			NameCN  string `json:"name_cn"`
			AirDate string `json:"air_date"`
			Summary string `json:"summary"`
			Rank    int    `json:"rank"`
			Images  struct {
				Large  string `json:"large"`
				Common string `json:"common"`
			} `json:"images"`
			Rating struct {
				Score float64 `json:"score"`
				Total int     `json:"total"`
			} `json:"rating"`
		} `json:"list"`
	}
	out := c.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 10000}, &resp)
	if !out.OK() {
		if out.HTTPStatus == http.StatusNotFound || out.Status == domain.NetStatusParseError {
			return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}
		}
		return nil, out
	}
	items := make([]BangumiSearchItem, 0, len(resp.List))
	for _, s := range resp.List {
		if s.ID <= 0 {
			continue
		}
		cover := CleanText(s.Images.Large)
		if cover == "" {
			cover = CleanText(s.Images.Common)
		}
		title := CleanText(s.NameCN)
		if title == "" {
			title = CleanText(s.Name)
		}
		items = append(items, BangumiSearchItem{
			ID:         s.ID,
			Title:      title,
			Subtitle:   CleanText(s.Name),
			Info:       CleanText(s.AirDate),
			Summary:    CleanText(s.Summary),
			Score:      s.Rating.Score,
			ScoreCount: s.Rating.Total,
			Rank:       s.Rank,
			CoverURL:   cover,
			Confidence: scoreBangumiMatch(q, s.Name, s.NameCN, s.Rating.Total),
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Confidence != items[j].Confidence {
			return items[i].Confidence > items[j].Confidence
		}
		return items[i].ScoreCount > items[j].ScoreCount
	})
	return items, out
}

// SearchAPIItems queries Bangumi API and converts subjects to scored search items.
func (c *BangumiClient) SearchAPIItems(ctx context.Context, query string) ([]BangumiSearchItem, netclient.Outcome) {
	subjects, out := c.SearchSubjects(ctx, query)
	if !out.OK() {
		return nil, out
	}
	items := make([]BangumiSearchItem, 0, len(subjects))
	for _, s := range subjects {
		rank := s.Rating.Rank
		if rank == 0 {
			rank = s.Rank
		}
		cover := CleanText(s.Images.Large)
		if cover == "" {
			cover = CleanText(s.Images.Common)
		}
		title := CleanText(s.NameCN)
		if title == "" {
			title = CleanText(s.Name)
		}
		items = append(items, BangumiSearchItem{
			ID:         s.ID,
			Title:      title,
			Subtitle:   CleanText(s.Name),
			Info:       CleanText(s.Date),
			Score:      s.Rating.Score,
			ScoreCount: s.Rating.Total,
			Rank:       rank,
			CoverURL:   cover,
			Confidence: scoreBangumiMatch(query, s.Name, s.NameCN, s.Rating.Total),
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Confidence != items[j].Confidence {
			return items[i].Confidence > items[j].Confidence
		}
		return items[i].ScoreCount > items[j].ScoreCount
	})
	return items, out
}
