package cover

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
)

var (
	reDLsiteTag    = regexp.MustCompile(`(?is)<(?:a|thumb-with-ng-filter-block)\b[^>]*>`)
	reDLsiteLink   = regexp.MustCompile(`(?i)(?:href|link)=["']((?:https?://[^"']+)?/[^"']*/work/=/product_id/[^"'\s]+?)(?:\.html)?["']`)
	reDLsiteTitle  = regexp.MustCompile(`(?i)(?:title|alt)=["']([^"']+)["']`)
	reDLsiteImg    = regexp.MustCompile(`(?i)(?:src|data-src)=["']((?:https?:)?//img\.dlsite\.jp[^"']+)["']`)
	reDLsiteResize = regexp.MustCompile(`(?i)(https?:)?//img\.dlsite\.jp/resize/images2/`)
	reDLsiteDim    = regexp.MustCompile(`(?i)_(\d{2,4})x(\d{2,4})(\.(?:png|jpe?g|webp))`)
	reDLsiteThumb  = regexp.MustCompile(`(?i)_(?:sam|thumb|small|mini|sq)(\.)`)
)

func parseDLsiteArticles(htmlDoc, baseURL, query string) []communityArticle {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []communityArticle
	for _, tag := range reDLsiteTag.FindAllString(htmlDoc, -1) {
		lm := reDLsiteLink.FindStringSubmatch(tag)
		if len(lm) < 2 || strings.Contains(strings.ToLower(lm[1]), "reviewlist") {
			continue
		}
		tm := reDLsiteTitle.FindStringSubmatch(tag)
		if len(tm) < 2 {
			continue
		}
		title := strings.TrimSpace(tm[1])
		if len([]rune(title)) < 2 {
			continue
		}
		score := maxSimilarity(query, title)
		if !IsReliableCommunityTitleMatch(score) {
			continue
		}
		ref, err := url.Parse(lm[1])
		if err != nil {
			continue
		}
		abs := base.ResolveReference(ref).String()
		if _, dup := seen[abs]; dup {
			continue
		}
		seen[abs] = struct{}{}
		out = append(out, communityArticle{url: abs, title: title, score: score})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

func extractDLsiteImages(htmlDoc, pageURL string) []string {
	var rawURLs []string
	if m := reMetaOGImg1.FindStringSubmatch(htmlDoc); len(m) >= 2 {
		rawURLs = append(rawURLs, m[1])
	} else if m := reMetaOGImg2.FindStringSubmatch(htmlDoc); len(m) >= 2 {
		rawURLs = append(rawURLs, m[1])
	}
	for _, m := range reDLsiteImg.FindAllStringSubmatch(htmlDoc, -1) {
		rawURLs = append(rawURLs, m[1])
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var scored []struct {
		u     string
		score float64
	}
	for _, raw := range rawURLs {
		u := strings.ReplaceAll(raw, "&amp;", "&")
		u = reDLsiteResize.ReplaceAllString(u, "https://img.dlsite.jp/modpub/images2/")
		u = reDLsiteDim.ReplaceAllString(u, "$3")
		u = reDLsiteThumb.ReplaceAllString(u, "$1")
		ref, err := url.Parse(u)
		if err != nil {
			continue
		}
		abs := base.ResolveReference(ref).String()
		if _, dup := seen[abs]; dup {
			continue
		}
		seen[abs] = struct{}{}
		sc := URLHintScore(abs)
		if sc > -50 {
			scored = append(scored, struct {
				u     string
				score float64
			}{u: abs, score: sc})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].score > scored[j].score })
	out := make([]string, len(scored))
	for i, s := range scored {
		out[i] = s.u
	}
	return out
}

// FindDLsiteCandidates searches DLsite product pages for landscape cover images.
func (c *CommunityCoverSource) FindDLsiteCandidates(
	ctx context.Context,
	game domain.Game,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if c == nil || c.Client == nil {
		return nil
	}
	var candidates []domain.CoverCandidate
	if game.MetadataSource == "dlsite" && strings.TrimSpace(game.MetadataSourceID) != "" && c.DLsite != nil {
		prod, out := c.DLsite.GetByWorkID(ctx, game.MetadataSourceID)
		record(attemptFromOutcome(out))
		if out.OK() && prod != nil {
			var directURLs []string
			if prod.ImageMain != "" {
				directURLs = append(directURLs, prod.ImageMain)
			}
			directURLs = append(directURLs, prod.SampleImage...)
			if len(directURLs) > 6 {
				directURLs = directURLs[:6]
			}
			tasks := make([]downloadTask, 0, len(directURLs))
			for idx, imgURL := range directURLs {
				weight := 150 - float64(idx*5)
				tasks = append(tasks, downloadTask{
					url:          imgURL,
					source:       "DLsite",
					sourceWeight: weight,
					reason:       prod.WorkName + " / " + prod.WorkNo,
				})
			}
			candidates = append(candidates, downloadParallel(ctx, 4, 4, tasks, download)...)
			if len(candidates) > 0 {
				return candidates
			}
		}
	}
	queries := coverTitleQueries(game, 2)
	seenArt := make(map[string]struct{})
	var articles []communityArticle
	for _, q := range queries {
		if ctx.Err() != nil || len(articles) >= 2 {
			break
		}
		searchURLs := []string{
			fmt.Sprintf("%s/soft/search/?keyword=%s", c.dlsiteBase(), url.QueryEscape(q)),
			fmt.Sprintf("%s/maniax/fsr/=/keyword/%s/", c.dlsiteBase(), url.PathEscape(q)),
		}
		type dlsiteSearchOut struct {
			arts          []communityArticle
			transportFail bool
		}
		resList := fanOutQueries(ctx, searchURLs, 2, func(sCtx context.Context, su string) dlsiteSearchOut {
			htmlDoc, _, out := c.Client.FetchText(sCtx, http.MethodGet, su, nil, domain.NetRequestOptions{TimeoutMs: 4000})
			record(attemptFromOutcome(out))
			if !out.OK() {
				return dlsiteSearchOut{transportFail: out.HTTPStatus == 0}
			}
			return dlsiteSearchOut{arts: parseDLsiteArticles(htmlDoc, c.dlsiteBase(), q)}
		})
		transportFails := 0
		for _, res := range resList {
			if res.transportFail {
				transportFails++
			}
			for _, art := range res.arts {
				if _, dup := seenArt[art.url]; !dup {
					seenArt[art.url] = struct{}{}
					articles = append(articles, art)
				}
			}
		}
		if transportFails == len(searchURLs) {
			break
		}
	}
	sort.SliceStable(articles, func(i, j int) bool { return articles[i].score > articles[j].score })
	if len(articles) > 2 {
		articles = articles[:2]
	}

	for _, art := range articles {
		if ctx.Err() != nil || len(candidates) >= 4 {
			break
		}
		htmlDoc, _, out := c.Client.FetchText(ctx, http.MethodGet, art.url, nil, domain.NetRequestOptions{TimeoutMs: 4500})
		record(attemptFromOutcome(out))
		if !out.OK() {
			continue
		}
		imgs := extractDLsiteImages(htmlDoc, art.url)
		if len(imgs) > 6 {
			imgs = imgs[:6]
		}
		tasks := make([]downloadTask, 0, len(imgs))
		for idx, imgURL := range imgs {
			weight := 126 + art.score*24 - float64(idx*6)
			tasks = append(tasks, downloadTask{
				url:          imgURL,
				source:       "DLsite",
				sourceWeight: weight,
				reason:       art.title + " / DLsite",
			})
		}
		candidates = append(candidates, downloadParallel(ctx, 4, 4-len(candidates), tasks, download)...)
	}
	return candidates
}

var (
	re2DFanAnchor = regexp.MustCompile(`(?is)<a[^>]+href=["'](/subjects/\d+[^"']*)["'][^>]*>(.*?)</a>`)
	re2DFanResize = regexp.MustCompile(`[!?](?:large|medium|small)|_\d+x\d+\.`)
)

func parse2DFanSubjectsHTML(htmlDoc, baseURL, query string) []communityArticle {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []communityArticle
	for _, m := range re2DFanAnchor.FindAllStringSubmatch(htmlDoc, -1) {
		title := metadata.StripHTML(m[2])
		if title == "" {
			continue
		}
		score := maxSimilarity(query, title)
		if !IsReliableCommunityTitleMatch(score) {
			continue
		}
		ref, err := url.Parse(m[1])
		if err != nil {
			continue
		}
		abs := base.ResolveReference(ref).String()
		if _, dup := seen[abs]; dup {
			continue
		}
		seen[abs] = struct{}{}
		out = append(out, communityArticle{url: abs, title: title, score: score})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

func parse2DFanSubjectsJSON(data []byte, baseURL, query string) []communityArticle {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	if obj, ok := raw.(map[string]any); ok {
		if htmlSub, ok := obj["subjects"].(string); ok {
			return parse2DFanSubjectsHTML(htmlSub, baseURL, query)
		}
		for _, key := range []string{"subjects", "data", "results", "items"} {
			if arr, ok := obj[key].([]any); ok {
				return parse2DFanArray(arr, baseURL, query)
			}
		}
	}
	if arr, ok := raw.([]any); ok {
		return parse2DFanArray(arr, baseURL, query)
	}
	return nil
}

func parse2DFanArray(items []any, baseURL, query string) []communityArticle {
	base := strings.TrimRight(baseURL, "/")
	var out []communityArticle
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id := fmt.Sprintf("%v", m["id"])
		if id == "" || id == "<nil>" {
			id = fmt.Sprintf("%v", m["slug"])
		}
		name := ""
		for _, k := range []string{"name", "title", "name_cn"} {
			if s, ok := m[k].(string); ok && s != "" {
				name = s
				break
			}
		}
		if id == "" || id == "<nil>" || name == "" {
			continue
		}
		score := maxSimilarity(query, name)
		if !IsReliableCommunityTitleMatch(score) {
			continue
		}
		out = append(out, communityArticle{
			url:   fmt.Sprintf("%s/subjects/%s", base, id),
			title: name,
			score: score,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

// Find2DFanCandidates searches 2DFan for landscape cover images.
func (c *CommunityCoverSource) Find2DFanCandidates(
	ctx context.Context,
	game domain.Game,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if c == nil || c.Client == nil {
		return nil
	}
	queries := coverTitleQueries(game, 3)
	perQuery := fanOutQueries(ctx, queries, 3, func(qCtx context.Context, q string) []communityArticle {
		enc := url.QueryEscape(q)
		jsonURL := fmt.Sprintf("%s/subjects/search.json?keyword=%s", c.twoDFanBase(), enc)
		rawBody, _, outJ := c.Client.FetchBytes(qCtx, http.MethodGet, jsonURL, nil, domain.NetRequestOptions{
			TimeoutMs: 7000,
			Headers:   map[string]string{"Accept": "application/json, text/html, */*"},
		})
		record(attemptFromOutcome(outJ))
		if outJ.OK() {
			trimmed := bytes.TrimSpace(rawBody)
			if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
				return parse2DFanSubjectsJSON(rawBody, c.twoDFanBase(), q)
			}
			return parse2DFanSubjectsHTML(string(rawBody), c.twoDFanBase(), q)
		}
		if qCtx.Err() != nil {
			return nil
		}
		htmlURL := fmt.Sprintf("%s/subjects/search?keyword=%s", c.twoDFanBase(), enc)
		rawHTML, _, outH := c.Client.FetchText(qCtx, http.MethodGet, htmlURL, nil, domain.NetRequestOptions{
			TimeoutMs: 7000,
			Headers:   map[string]string{"Accept": "text/html, */*"},
		})
		record(attemptFromOutcome(outH))
		if outH.OK() {
			return parse2DFanSubjectsHTML(rawHTML, c.twoDFanBase(), q)
		}
		return nil
	})
	seenSubj := make(map[string]struct{})
	var subjects []communityArticle
	for _, list := range perQuery {
		for _, subj := range list {
			if _, dup := seenSubj[subj.url]; !dup {
				seenSubj[subj.url] = struct{}{}
				subjects = append(subjects, subj)
			}
		}
	}
	sort.SliceStable(subjects, func(i, j int) bool { return subjects[i].score > subjects[j].score })
	if len(subjects) > 2 {
		subjects = subjects[:2]
	}

	subjURLs := make([]string, len(subjects))
	for i, s := range subjects {
		subjURLs[i] = s.url
	}
	perSubj := fanOutQueries(ctx, subjURLs, 2, func(pCtx context.Context, pageURL string) []downloadTask {
		var subj communityArticle
		for _, s := range subjects {
			if s.url == pageURL {
				subj = s
				break
			}
		}
		htmlDoc, _, out := c.Client.FetchText(pCtx, http.MethodGet, subj.url, nil, domain.NetRequestOptions{TimeoutMs: 7000})
		record(attemptFromOutcome(out))
		if !out.OK() {
			return nil
		}
		imgs := ExtractHTMLImageURLs(htmlDoc, subj.url)
		if len(imgs) > 6 {
			imgs = imgs[:6]
		}
		tasks := make([]downloadTask, 0, len(imgs))
		for idx, rawImg := range imgs {
			u := re2DFanResize.ReplaceAllStringFunc(rawImg, func(m string) string {
				if strings.HasSuffix(m, ".") {
					return "."
				}
				return ""
			})
			weight := 118 + subj.score*22 - float64(idx*4)
			tasks = append(tasks, downloadTask{
				url:          u,
				source:       "2DFan",
				sourceWeight: weight,
				reason:       subj.title + " / 2DFan",
			})
		}
		return tasks
	})

	var allTasks []downloadTask
	seenImg := make(map[string]struct{})
	for _, list := range perSubj {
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
