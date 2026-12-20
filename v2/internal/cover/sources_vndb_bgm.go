package cover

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

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

// VNDBCoverSource searches VNDB screenshots, cover images, and official extlinks.
type VNDBCoverSource struct {
	Client *netclient.Client
	VNDB   *metadata.VNDBClient
	Steam  *SteamCoverSource
}

type vndbMatchedVN struct {
	vn   metadata.VNDBVisualNovel
	conf float64
}

func scoreVNDBCoverCandidate(query string, vn metadata.VNDBVisualNovel) float64 {
	best := 0.0
	check := func(v string) {
		if v == "" {
			return
		}
		if s := coverTitleSimilarity(query, v); s > best {
			best = s
		}
	}
	check(vn.Title)
	check(vn.AltTitle)
	for _, t := range vn.Titles {
		check(t.Title)
		check(t.Latin)
	}
	return best
}

func (v *VNDBCoverSource) searchMatches(
	ctx context.Context,
	game domain.Game,
	minConf float64,
	maxQueries int,
	record func(AttemptRecord),
) []vndbMatchedVN {
	if v == nil || v.VNDB == nil || ctx.Err() != nil {
		return nil
	}
	if game.MetadataSource == "vndb" && strings.TrimSpace(game.MetadataSourceID) != "" {
		vn, out := v.VNDB.GetByID(ctx, game.MetadataSourceID)
		record(attemptFromOutcome(out))
		if out.OK() && vn != nil {
			return []vndbMatchedVN{{vn: *vn, conf: 1.0}}
		}
	}
	queries := coverTitleQueries(game, maxQueries)
	perQuery := fanOutQueries(ctx, queries, 4, func(qCtx context.Context, q string) []vndbMatchedVN {
		list, out := v.VNDB.Search(qCtx, q)
		record(attemptFromOutcome(out))
		if !out.OK() {
			return nil
		}
		limit := len(list)
		if limit > 5 {
			limit = 5
		}
		var outMatches []vndbMatchedVN
		for _, vn := range list[:limit] {
			if game.MetadataSource == "vndb" && game.MetadataSourceID != "" && vn.ID != game.MetadataSourceID {
				continue
			}
			conf := scoreVNDBCoverCandidate(q, vn)
			if conf < minConf {
				continue
			}
			outMatches = append(outMatches, vndbMatchedVN{vn: vn, conf: conf})
		}
		return outMatches
	})

	bestByID := make(map[string]vndbMatchedVN)
	for _, list := range perQuery {
		for _, m := range list {
			if prev, ok := bestByID[m.vn.ID]; !ok || m.conf > prev.conf {
				bestByID[m.vn.ID] = m
			}
		}
	}
	out := make([]vndbMatchedVN, 0, len(bestByID))
	for _, m := range bestByID {
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].conf > out[j].conf })
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

func (v *VNDBCoverSource) downloadScreenshots(ctx context.Context, matches []vndbMatchedVN, download DownloadFunc) []domain.CoverCandidate {
	seen := make(map[string]struct{})
	var tasks []downloadTask
	for _, m := range matches {
		title := m.vn.Title
		if title == "" {
			title = m.vn.ID
		}
		for _, ss := range m.vn.Screenshots {
			if ss.URL == "" {
				continue
			}
			if _, dup := seen[ss.URL]; dup {
				continue
			}
			seen[ss.URL] = struct{}{}
			tasks = append(tasks, downloadTask{
				url:          ss.URL,
				source:       "VNDB截图",
				sourceWeight: 82 + m.conf*14,
				reason:       title + " / " + m.vn.ID,
			})
			if len(tasks) >= 8 {
				break
			}
		}
		if len(tasks) >= 8 {
			break
		}
	}
	return downloadParallel(ctx, 4, 6, tasks, download)
}

func (v *VNDBCoverSource) downloadPrimaryImages(ctx context.Context, matches []vndbMatchedVN, download DownloadFunc) []domain.CoverCandidate {
	seen := make(map[string]struct{})
	var tasks []downloadTask
	for _, m := range matches {
		if m.vn.Image == nil || m.vn.Image.URL == "" {
			continue
		}
		if _, dup := seen[m.vn.Image.URL]; dup {
			continue
		}
		seen[m.vn.Image.URL] = struct{}{}
		title := m.vn.Title
		if title == "" {
			title = m.vn.ID
		}
		tasks = append(tasks, downloadTask{
			url:          m.vn.Image.URL,
			source:       "VNDB封面",
			sourceWeight: 62 + m.conf*12,
			reason:       title + " / " + m.vn.ID,
		})
		if len(tasks) >= 6 {
			break
		}
	}
	return downloadParallel(ctx, 3, 4, tasks, download)
}

// FindFromMatches reuses pre-resolved VNDB matches to download screenshots (and cover fallback)
// without repeating VNDB search requests.
func (v *VNDBCoverSource) FindFromMatches(
	ctx context.Context,
	matches []vndbMatchedVN,
	download DownloadFunc,
) []domain.CoverCandidate {
	if v == nil || len(matches) == 0 || ctx.Err() != nil {
		return nil
	}
	out := v.downloadScreenshots(ctx, matches, download)
	if len(out) < 2 && ctx.Err() == nil {
		out = append(out, v.downloadPrimaryImages(ctx, matches, download)...)
	}
	return out
}

// FindPhase1Candidates performs a single VNDB search pass and fetches screenshots
// concurrently, falling back to primary cover images only when screenshots are scarce.
func (v *VNDBCoverSource) FindPhase1Candidates(
	ctx context.Context,
	game domain.Game,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	matches := v.searchMatches(ctx, game, 0.58, 4, record)
	return v.FindFromMatches(ctx, matches, download)
}

// FindScreenshotCandidates fetches VNDB screenshot candidates.
func (v *VNDBCoverSource) FindScreenshotCandidates(
	ctx context.Context,
	game domain.Game,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	matches := v.searchMatches(ctx, game, 0.58, 4, record)
	return v.downloadScreenshots(ctx, matches, download)
}

// FindImageCandidates fetches VNDB primary cover image candidates.
func (v *VNDBCoverSource) FindImageCandidates(
	ctx context.Context,
	game domain.Game,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	matches := v.searchMatches(ctx, game, 0.60, 4, record)
	return v.downloadPrimaryImages(ctx, matches, download)
}

var (
	reOfficialExtLabel = regexp.MustCompile(`(?i)official|website|homepage|公式|官网|product|steam`)
	reOfficialExtURL   = regexp.MustCompile(`(?i)steam|dlsite|fanza|dmm|yuzu|key|august|sprite|citrus`)
	reSteamExtAppID    = regexp.MustCompile(`(?i)store\.steampowered\.com/app/(\d+)`)
	reMetaOGImg1       = regexp.MustCompile(`(?i)<meta[^>]+(?:property|name)=["'](?:og:image|twitter:image|twitter:image:src)["'][^>]+content=["']([^"']+)["'][^>]*>`)
	reMetaOGImg2       = regexp.MustCompile(`(?i)<meta[^>]+content=["']([^"']+)["'][^>]+(?:property|name)=["'](?:og:image|twitter:image|twitter:image:src)["'][^>]*>`)
	reImgSrcAttr       = regexp.MustCompile(`(?i)<(?:img|source)[^>]+(?:src|data-src|data-original|data-lazy|srcset)=["']([^"']+)["'][^>]*>`)
	reCSSUrl           = regexp.MustCompile(`(?i)url\(\s*["']?([^"')]+?)["']?\s*\)`)
	reImgExt           = regexp.MustCompile(`(?i)\.(?:png|jpe?g|webp)(?:[?#].*)?$`)
)

// ExtractHTMLImageURLs extracts and ranks candidate image URLs from an HTML page.
func ExtractHTMLImageURLs(htmlDoc, pageURL string) []string {
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var scored []struct {
		u     string
		score float64
	}
	addRaw := func(raw string) {
		for _, part := range strings.Split(raw, ",") {
			fields := strings.Fields(strings.TrimSpace(part))
			if len(fields) == 0 {
				continue
			}
			cand := strings.Trim(fields[0], `"'`)
			if cand == "" || strings.HasPrefix(strings.ToLower(cand), "data:") || !reImgExt.MatchString(cand) {
				continue
			}
			cand = strings.ReplaceAll(cand, "&amp;", "&")
			ref, err := url.Parse(cand)
			if err != nil {
				continue
			}
			abs := base.ResolveReference(ref).String()
			if _, dup := seen[abs]; dup {
				continue
			}
			seen[abs] = struct{}{}
			sc := URLHintScore(abs)
			if sc > -40 {
				scored = append(scored, struct {
					u     string
					score float64
				}{u: abs, score: sc})
			}
		}
	}

	for _, re := range []*regexp.Regexp{reMetaOGImg1, reMetaOGImg2, reImgSrcAttr} {
		for _, m := range re.FindAllStringSubmatch(htmlDoc, -1) {
			addRaw(m[1])
		}
	}
	for _, m := range reCSSUrl.FindAllStringSubmatch(htmlDoc, -1) {
		addRaw(m[1])
	}

	sort.SliceStable(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})
	out := make([]string, len(scored))
	for i, s := range scored {
		out[i] = s.u
	}
	return out
}

func isExtLinkAllowed(settings domain.ProviderSettings, rawURL, label string) bool {
	lowerURL := strings.ToLower(rawURL)
	lowerLabel := strings.ToLower(label)
	if strings.Contains(lowerURL, "steampowered.com") || strings.Contains(lowerURL, "steamcommunity.com") || strings.Contains(lowerLabel, "steam") {
		return domain.CanProviderServe(settings, "steam", domain.CapabilityImage)
	}
	if strings.Contains(lowerURL, "dlsite.") || strings.Contains(lowerURL, "2dfan.") || strings.Contains(lowerURL, "lzacg.") || strings.Contains(lowerURL, "galgamewiki.") {
		return domain.CanProviderServe(settings, "community", domain.CapabilityImage)
	}
	return true
}

// FindOfficialFromURLs concurrently fetches up to 3 official homepage URLs and extracts
// clean key visuals / og:image hero banners in the main search wave.
func (v *VNDBCoverSource) FindOfficialFromURLs(
	ctx context.Context,
	officialURLs []string,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if v == nil || v.Client == nil || len(officialURLs) == 0 || ctx.Err() != nil {
		return nil
	}
	links := officialURLs
	if len(links) > 3 {
		links = links[:3]
	}

	perPage := fanOutQueries(ctx, links, 3, func(pCtx context.Context, pageURL string) []downloadTask {
		htmlDoc, _, outcome := v.Client.FetchText(pCtx, http.MethodGet, pageURL, nil, domain.NetRequestOptions{TimeoutMs: 5000})
		record(attemptFromOutcome(outcome))
		if !outcome.OK() {
			return nil
		}
		urls := ExtractHTMLImageURLs(htmlDoc, pageURL)
		if len(urls) > 6 {
			urls = urls[:6]
		}
		tasks := make([]downloadTask, 0, len(urls))
		for idx, imgURL := range urls {
			tasks = append(tasks, downloadTask{
				url:          imgURL,
				source:       "官网主视觉",
				sourceWeight: 152 - float64(idx*3),
				reason:       pageURL,
			})
		}
		return tasks
	})

	seen := make(map[string]struct{})
	var allTasks []downloadTask
	for _, list := range perPage {
		for _, t := range list {
			if _, dup := seen[t.url]; dup {
				continue
			}
			seen[t.url] = struct{}{}
			allTasks = append(allTasks, t)
		}
	}
	return downloadParallel(ctx, 4, 4, allTasks, download)
}

// FindOfficialCandidates scrapes official homepage extlinks discovered via VNDB.
func (v *VNDBCoverSource) FindOfficialCandidates(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if v == nil || v.Client == nil {
		return nil
	}
	matches := v.searchMatches(ctx, game, 0.72, 3, record)
	seenLinks := make(map[string]struct{})
	var officialLinks []string
	var steamIDs []int
	for _, m := range matches {
		for _, ext := range m.vn.ExtLinks {
			if !strings.HasPrefix(strings.ToLower(ext.URL), "http") {
				continue
			}
			label := ext.Label + " " + ext.Name
			if !isExtLinkAllowed(settings, ext.URL, label) {
				continue
			}
			if sm := reSteamExtAppID.FindStringSubmatch(ext.URL); len(sm) >= 2 {
				if appID, err := strconv.Atoi(sm[1]); err == nil && appID > 0 {
					steamIDs = append(steamIDs, appID)
				}
				continue
			}
			if reOfficialExtLabel.MatchString(label) || reOfficialExtURL.MatchString(ext.URL) {
				if _, dup := seenLinks[ext.URL]; !dup {
					seenLinks[ext.URL] = struct{}{}
					officialLinks = append(officialLinks, ext.URL)
				}
			}
		}
	}

	var (
		wg          sync.WaitGroup
		steamOut    []domain.CoverCandidate
		officialOut []domain.CoverCandidate
	)
	if len(steamIDs) > 0 && v.Steam != nil && domain.CanProviderServe(settings, "steam", domain.CapabilityImage) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, sc := range v.Steam.FindByAppID(ctx, steamIDs[0], game.Title, download, record) {
				sc.ProviderID = "steam"
				steamOut = append(steamOut, sc)
			}
		}()
	}
	if len(officialLinks) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			officialOut = v.FindOfficialFromURLs(ctx, officialLinks, download, record)
		}()
	}
	wg.Wait()
	return append(steamOut, officialOut...)
}

// BangumiCoverSource fetches landscape cover candidates from Bangumi search.
type BangumiCoverSource struct {
	Bangumi *metadata.BangumiClient
}

// FindCandidates searches Bangumi web & API items concurrently for cover images.
func (b *BangumiCoverSource) FindCandidates(
	ctx context.Context,
	game domain.Game,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if b == nil || b.Bangumi == nil || ctx.Err() != nil {
		return nil
	}
	queries := coverTitleQueries(game, 3)

	var (
		wg        sync.WaitGroup
		directOut []domain.CoverCandidate
		searchTks [][]downloadTask
	)

	directBgmID := 0
	if game.BgmID != nil && *game.BgmID > 0 {
		directBgmID = *game.BgmID
	} else if game.MetadataSource == "bangumi" && strings.TrimSpace(game.MetadataSourceID) != "" {
		if parsed, err := strconv.Atoi(strings.TrimSpace(game.MetadataSourceID)); err == nil && parsed > 0 {
			directBgmID = parsed
		}
	}
	if directBgmID > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			subj, netOut := b.Bangumi.GetSubject(ctx, directBgmID)
			record(attemptFromOutcome(netOut))
			if netOut.OK() && subj != nil {
				imgURL := strings.TrimSpace(subj.Images.Large)
				if imgURL == "" {
					imgURL = strings.TrimSpace(subj.Images.Common)
				}
				if imgURL != "" {
					title := subj.NameCN
					if title == "" {
						title = subj.Name
					}
					if cand := download(ctx, imgURL, "Bangumi", 114, fmt.Sprintf("%s / bgm %d", title, subj.ID)); cand != nil {
						directOut = append(directOut, *cand)
					}
				}
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		searchTks = fanOutQueries(ctx, queries, 3, func(qCtx context.Context, q string) []downloadTask {
			var (
				subWG    sync.WaitGroup
				webItems []metadata.BangumiSearchItem
				webOut   netclient.Outcome
				apiItems []metadata.BangumiSearchItem
				apiOut   netclient.Outcome
			)
			subWG.Add(2)
			go func() {
				defer subWG.Done()
				webItems, webOut = b.Bangumi.SearchWeb(qCtx, q)
				record(attemptFromOutcome(webOut))
			}()
			go func() {
				defer subWG.Done()
				apiItems, apiOut = b.Bangumi.SearchAPIItems(qCtx, q)
				record(attemptFromOutcome(apiOut))
			}()
			subWG.Wait()

			items := webItems
			if len(items) == 0 {
				items = apiItems
			} else if len(apiItems) > 0 {
				items = append(items, apiItems...)
			}
			var localTasks []downloadTask
			for _, item := range items {
				if item.Confidence < 0.55 || item.CoverURL == "" {
					continue
				}
				variantConf := maxVariantSimilarity(game, item.Title, item.Subtitle)
				if variantConf < 0.62 {
					continue
				}
				title := item.Title
				if title == "" {
					title = item.Subtitle
				}
				localTasks = append(localTasks, downloadTask{
					url:          item.CoverURL,
					source:       "Bangumi",
					sourceWeight: 82 + variantConf*20,
					reason:       fmt.Sprintf("%s / bgm %d", title, item.ID),
				})
				if len(localTasks) >= 4 {
					break
				}
			}
			return localTasks
		})
	}()

	wg.Wait()

	seenURL := make(map[string]struct{})
	var tasks []downloadTask
	for _, list := range searchTks {
		for _, t := range list {
			if _, dup := seenURL[t.url]; dup {
				continue
			}
			seenURL[t.url] = struct{}{}
			tasks = append(tasks, t)
			if len(tasks) >= 6 {
				break
			}
		}
		if len(tasks) >= 6 {
			break
		}
	}

	out := directOut
	out = append(out, downloadParallel(ctx, 3, 4, tasks, download)...)
	return out
}
