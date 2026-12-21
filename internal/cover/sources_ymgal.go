package cover

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

// YmGalCoverSource fetches main visual artwork from YmGal Open API and cross-links
// official websites and Steam AppIDs recorded on YmGal game archives.
type YmGalCoverSource struct {
	Client *netclient.Client
	YmGal  *metadata.YmGalClient
	Steam  *SteamCoverSource
}

// resolveMatches searches YmGal concurrently across title queries and loads the
// top match's full archive detail so identity resolution and cover fetching reuse it once.
func (y *YmGalCoverSource) resolveMatches(
	ctx context.Context,
	game domain.Game,
	record func(AttemptRecord),
) ([]ymgalMatchedItem, *metadata.YmGalGameDetail) {
	if y == nil || y.YmGal == nil || ctx.Err() != nil {
		return nil, nil
	}
	if game.MetadataSource == "ymgal" && strings.TrimSpace(game.MetadataSourceID) != "" {
		detail, out := y.YmGal.GetByID(ctx, game.MetadataSourceID)
		record(attemptFromOutcome(out))
		if out.OK() && detail != nil {
			return nil, detail
		}
	}

	queries := coverTitleQueries(game, 4)
	perQuery := fanOutQueries(ctx, queries, 4, func(qCtx context.Context, q string) []ymgalMatchedItem {
		items, out := y.YmGal.Search(qCtx, q)
		record(attemptFromOutcome(out))
		if !out.OK() {
			return nil
		}
		var outMatches []ymgalMatchedItem
		for _, item := range items {
			conf := maxVariantSimilarity(game, item.ChineseName, item.Name)
			if conf < 0.55 {
				continue
			}
			outMatches = append(outMatches, ymgalMatchedItem{item: item, conf: conf})
		}
		return outMatches
	})

	bestByID := make(map[int64]ymgalMatchedItem)
	for _, list := range perQuery {
		for _, m := range list {
			if prev, ok := bestByID[m.item.ID]; !ok || m.conf > prev.conf {
				bestByID[m.item.ID] = m
			}
		}
	}
	matches := make([]ymgalMatchedItem, 0, len(bestByID))
	for _, m := range bestByID {
		matches = append(matches, m)
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].conf > matches[j].conf })
	if len(matches) > 2 {
		matches = matches[:2]
	}

	var topDetail *metadata.YmGalGameDetail
	if len(matches) > 0 && ctx.Err() == nil {
		detail, out := y.YmGal.GetByID(ctx, fmt.Sprintf("%d", matches[0].item.ID))
		record(attemptFromOutcome(out))
		if out.OK() && detail != nil {
			topDetail = detail
		}
	}
	return matches, topDetail
}

// FindCandidates searches YmGal archives for landscape hero covers.
func (y *YmGalCoverSource) FindCandidates(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	matches, topDetail := y.resolveMatches(ctx, game, record)
	return y.FindFromResolved(ctx, game, matches, topDetail, settings, download, record, true)
}

// FindFromResolved downloads YmGal artwork using pre-resolved search matches and archive detail
// without repeating YmGal API queries.
func (y *YmGalCoverSource) FindFromResolved(
	ctx context.Context,
	game domain.Game,
	matches []ymgalMatchedItem,
	topDetail *metadata.YmGalGameDetail,
	settings domain.ProviderSettings,
	download DownloadFunc,
	record func(AttemptRecord),
	scrapeWebsites bool,
) []domain.CoverCandidate {
	if y == nil || ctx.Err() != nil {
		return nil
	}

	var candidates []domain.CoverCandidate
	seenURL := make(map[string]struct{})
	var tasks []downloadTask
	queueImage := func(rawURL, source string, weight float64, reason string) {
		u := strings.TrimSpace(rawURL)
		if u == "" {
			return
		}
		if _, dup := seenURL[u]; dup {
			return
		}
		seenURL[u] = struct{}{}
		tasks = append(tasks, downloadTask{
			url:          u,
			source:       source,
			sourceWeight: weight,
			reason:       reason,
		})
	}
	flushTasks := func(maxNew int) {
		if len(tasks) == 0 {
			return
		}
		got := downloadParallel(ctx, 4, maxNew, tasks, download)
		for i := range got {
			got[i].ProviderID = "ymgal"
		}
		candidates = append(candidates, got...)
		tasks = nil
	}

	for _, m := range matches {
		title := strings.TrimSpace(m.item.ChineseName)
		if title == "" {
			title = strings.TrimSpace(m.item.Name)
		}
		queueImage(m.item.MainImg, "月幕主图", 136+m.conf*30, fmt.Sprintf("%s / GA%d", title, m.item.ID))
	}

	if topDetail != nil {
		title := strings.TrimSpace(topDetail.ChineseName)
		if title == "" {
			title = strings.TrimSpace(topDetail.Name)
		}
		queueImage(topDetail.MainImg, "月幕主图", 162, fmt.Sprintf("%s / GA%d", title, topDetail.GID))
	}
	flushTasks(3)

	if !scrapeWebsites || topDetail == nil || ctx.Err() != nil {
		return candidates
	}

	title := strings.TrimSpace(topDetail.ChineseName)
	if title == "" {
		title = strings.TrimSpace(topDetail.Name)
	}

	// Scrape official website links when called standalone (when invoked via Orchestrator,
	// ResolvedIdentity already feeds these URLs to the concurrent Official Homepage worker).
	for _, w := range topDetail.Websites {
		if ctx.Err() != nil {
			break
		}
		link := strings.TrimSpace(w.Link)
		if !strings.HasPrefix(strings.ToLower(link), "http") {
			continue
		}
		if sm := reSteamExtAppID.FindStringSubmatch(link); len(sm) >= 2 &&
			y.Steam != nil &&
			domain.CanProviderServe(settings, "steam", domain.CapabilityImage) {
			var appID int
			if _, err := fmt.Sscanf(sm[1], "%d", &appID); err == nil && appID > 0 {
				for _, sc := range y.Steam.FindByAppID(ctx, appID, title, download, record) {
					sc.ProviderID = "steam"
					candidates = append(candidates, sc)
				}
			}
			continue
		}
		if y.Client == nil || !isExtLinkAllowed(settings, link, w.Title) {
			continue
		}
		htmlDoc, _, out := y.Client.FetchText(ctx, http.MethodGet, link, nil, domain.NetRequestOptions{TimeoutMs: 4500})
		record(attemptFromOutcome(out))
		if !out.OK() {
			continue
		}
		urls := ExtractHTMLImageURLs(htmlDoc, link)
		if len(urls) > 6 {
			urls = urls[:6]
		}
		for idx, u := range urls {
			queueImage(u, "官网主视觉", 150-float64(idx*3), link)
		}
		flushTasks(3)
		break
	}

	return candidates
}
