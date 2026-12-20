package cover

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

// CommunityCoverSource searches Lzacg, DLsite, and 2DFan for landscape covers
// while enforcing IsReliableCommunityTitleMatch on every match.
type CommunityCoverSource struct {
	Client         *netclient.Client
	VNDB           *metadata.VNDBClient
	DLsite         *metadata.DLsiteClient
	LzacgBaseURL   string
	DLsiteBaseURL  string
	TwoDFanBaseURL string
}

func (c *CommunityCoverSource) lzacgBase() string {
	b := strings.TrimRight(strings.TrimSpace(c.LzacgBaseURL), "/")
	if b == "" {
		return "https://lzacg.cc"
	}
	return b
}

func (c *CommunityCoverSource) dlsiteBase() string {
	b := strings.TrimRight(strings.TrimSpace(c.DLsiteBaseURL), "/")
	if b == "" {
		return "https://www.dlsite.com"
	}
	return b
}

func (c *CommunityCoverSource) twoDFanBase() string {
	b := strings.TrimRight(strings.TrimSpace(c.TwoDFanBaseURL), "/")
	if b == "" {
		return "https://2dfan.com"
	}
	return b
}

type communityArticle struct {
	url   string
	title string
	score float64
}

var (
	reLzacgAnchor     = regexp.MustCompile(`(?is)<a[^>]+href=["']([^"']+)["'][^>]*>(.{0,240}?)</a>`)
	reLzacgTitleAttr  = regexp.MustCompile(`(?i)href=["']([^"']+)["'][^>]*title=["']([^"']+)["']`)
	reLzacgPostPath   = regexp.MustCompile(`/\d+/?$`)
	reLzacgSpam       = regexp.MustCompile(`(?i)新人必读|广告|合作|友情链接|TG|群`)
	reLzacgScreenshot = regexp.MustCompile(`(?i)游戏截图|wp-block-heading["'][^>]*>\s*游戏截图`)
	reLzacgImg        = regexp.MustCompile(`(?i)<img[^>]+(?:src|data-src|data-original|data-lazy)=["']([^"']+)["'][^>]*>`)
	reLzacgBadImg     = regexp.MustCompile(`(?i)logo|log444o|avatar|emoji|150x150|icon|qrcode|wechat|qq|ads?|6735e10f1faf5|6687bf2ecf940`)
)

func parseLzacgArticles(htmlDoc, baseURL, query string) []communityArticle {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []communityArticle
	add := func(rawLink, rawTitle string) {
		ref, err := url.Parse(rawLink)
		if err != nil {
			return
		}
		resolved := base.ResolveReference(ref)
		if !strings.EqualFold(resolved.Host, base.Host) || !reLzacgPostPath.MatchString(resolved.Path) {
			return
		}
		title := metadata.StripHTML(rawTitle)
		if len([]rune(title)) < 4 || reLzacgSpam.MatchString(title) {
			return
		}
		score := maxSimilarity(query, title)
		if !IsReliableCommunityTitleMatch(score) {
			return
		}
		abs := resolved.String()
		if _, dup := seen[abs]; dup {
			return
		}
		seen[abs] = struct{}{}
		out = append(out, communityArticle{url: abs, title: title, score: score})
	}
	for _, m := range reLzacgAnchor.FindAllStringSubmatch(htmlDoc, -1) {
		add(m[1], m[2])
	}
	for _, m := range reLzacgTitleAttr.FindAllStringSubmatch(htmlDoc, -1) {
		add(m[1], m[2])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

func extractLzacgImages(htmlDoc, pageURL string) []string {
	content := htmlDoc
	if loc := reLzacgScreenshot.FindStringIndex(content); loc != nil {
		content = content[loc[0]:]
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, m := range reLzacgImg.FindAllStringSubmatch(content, -1) {
		raw := strings.TrimSpace(m[1])
		if raw == "" || strings.HasPrefix(strings.ToLower(raw), "data:") || reLzacgBadImg.MatchString(raw) {
			continue
		}
		ref, err := url.Parse(strings.ReplaceAll(raw, "&amp;", "&"))
		if err != nil {
			continue
		}
		abs := base.ResolveReference(ref).String()
		if _, dup := seen[abs]; dup {
			continue
		}
		seen[abs] = struct{}{}
		out = append(out, abs)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

// FindLzacgCandidates searches Lzacg articles and downloads eligible screenshots.
func (c *CommunityCoverSource) FindLzacgCandidates(
	ctx context.Context,
	game domain.Game,
	fast bool,
	settings domain.ProviderSettings,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if c == nil || c.Client == nil {
		return nil
	}
	maxQ := 3
	if !fast {
		maxQ = 6
	}
	queries := coverTitleQueries(game, maxQ)

	if !fast && c.VNDB != nil &&
		domain.CanProviderServe(settings, "vndb", domain.CapabilityImage) &&
		domain.CanProviderServe(settings, "vndb", domain.CapabilityBasic) {
		limit := len(queries)
		if limit > 2 {
			limit = 2
		}
		for _, q := range queries[:limit] {
			if ctx.Err() != nil {
				break
			}
			list, vOut := c.VNDB.Search(ctx, q)
			record(attemptFromOutcome(vOut))
			if !vOut.OK() {
				continue
			}
			for i := 0; i < len(list) && i < 2; i++ {
				vn := list[i]
				for _, t := range append([]string{vn.Title, vn.AltTitle}, collectVNDBTitleStrings(vn)...) {
					if t != "" && coverQueryValid(t) {
						queries = append(queries, metadata.ExpandSearchAlias(t)...)
					}
				}
			}
		}
	}

	seenQ := make(map[string]struct{})
	var uniqueQ []string
	maxTotal := 3
	if !fast {
		maxTotal = 6
	}
	for _, q := range queries {
		q = metadata.CleanText(q)
		if q == "" || !coverQueryValid(q) {
			continue
		}
		if _, dup := seenQ[q]; dup {
			continue
		}
		seenQ[q] = struct{}{}
		uniqueQ = append(uniqueQ, q)
		if len(uniqueQ) >= maxTotal {
			break
		}
	}

	perQ := fanOutQueries(ctx, uniqueQ, 3, func(qCtx context.Context, q string) []communityArticle {
		reqURL := fmt.Sprintf("%s/?s=%s", c.lzacgBase(), url.QueryEscape(q))
		htmlDoc, _, out := c.Client.FetchText(qCtx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 7000})
		record(attemptFromOutcome(out))
		if !out.OK() {
			return nil
		}
		return parseLzacgArticles(htmlDoc, c.lzacgBase(), q)
	})
	seenArt := make(map[string]struct{})
	var articles []communityArticle
	for _, list := range perQ {
		for _, art := range list {
			if _, dup := seenArt[art.url]; !dup {
				seenArt[art.url] = struct{}{}
				articles = append(articles, art)
			}
		}
	}

	sort.SliceStable(articles, func(i, j int) bool { return articles[i].score > articles[j].score })
	if len(articles) > 2 {
		articles = articles[:2]
	}

	artURLs := make([]string, len(articles))
	for i, art := range articles {
		artURLs[i] = art.url
	}
	perPage := fanOutQueries(ctx, artURLs, 2, func(pCtx context.Context, pageURL string) []downloadTask {
		var art communityArticle
		for _, a := range articles {
			if a.url == pageURL {
				art = a
				break
			}
		}
		htmlDoc, _, out := c.Client.FetchText(pCtx, http.MethodGet, art.url, nil, domain.NetRequestOptions{TimeoutMs: 7000})
		record(attemptFromOutcome(out))
		if !out.OK() {
			return nil
		}
		imgs := extractLzacgImages(htmlDoc, art.url)
		tasks := make([]downloadTask, 0, len(imgs))
		for idx, imgURL := range imgs {
			weight := 132 + art.score*26 - float64(idx*6)
			tasks = append(tasks, downloadTask{
				url:          imgURL,
				source:       "量子ACG",
				sourceWeight: weight,
				reason:       fmt.Sprintf("%s 第 %d 张图", art.title, idx+1),
			})
		}
		return tasks
	})

	var allTasks []downloadTask
	seenImg := make(map[string]struct{})
	for _, list := range perPage {
		for _, t := range list {
			if _, dup := seenImg[t.url]; dup {
				continue
			}
			seenImg[t.url] = struct{}{}
			allTasks = append(allTasks, t)
		}
	}
	return downloadParallel(ctx, 4, 4, allTasks, download)
}

func maxSimilarity(query, title string) float64 {
	s1 := coverTitleSimilarity(query, title)
	s2 := coverTitleSimilarity(metadata.NormalizeSearchText(query), metadata.NormalizeSearchText(title))
	if s2 > s1 {
		return s2
	}
	return s1
}

func collectVNDBTitleStrings(vn metadata.VNDBVisualNovel) []string {
	out := make([]string, 0, len(vn.Titles)*2)
	for _, t := range vn.Titles {
		out = append(out, t.Title, t.Latin)
	}
	return out
}
