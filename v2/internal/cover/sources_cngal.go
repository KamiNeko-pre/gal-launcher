package cover

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const defaultCnGalBaseURL = "https://api.cngal.org"

// CnGalCoverSource fetches main visuals, widescreen backgrounds, and gallery artwork
// from the public zero-key CnGal Open API (api.cngal.org).
type CnGalCoverSource struct {
	Client  *netclient.Client
	BaseURL string
}

func (c *CnGalCoverSource) baseURL() string {
	b := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if b == "" {
		return defaultCnGalBaseURL
	}
	return b
}

type cngalSearchResp struct {
	PagedResultDto struct {
		Data []struct {
			Entry struct {
				ID          int    `json:"id"`
				Name        string `json:"name"`
				DisplayName string `json:"displayName"`
				AnotherName string `json:"anotherName"`
				MainImage   string `json:"mainImage"`
			} `json:"entry"`
		} `json:"data"`
	} `json:"pagedResultDto"`
}

type cngalEntryView struct {
	ID                     int    `json:"id"`
	Name                   string `json:"name"`
	AnotherName            string `json:"anotherName"`
	MainPicture            string `json:"mainPicture"`
	BackgroundPicture      string `json:"backgroundPicture"`
	SmallBackgroundPicture string `json:"smallBackgroundPicture"`
	Pictures               []struct {
		Modifier string `json:"modifier"`
		Values   []struct {
			URL  string `json:"url"`
			Note string `json:"note"`
		} `json:"values"`
	} `json:"pictures"`
}

// FindCandidates searches CnGal concurrently across Chinese/original title queries,
// fetches matched entry details in parallel, and downloads eligible landscape visuals.
func (c *CnGalCoverSource) FindCandidates(
	ctx context.Context,
	game domain.Game,
	queries []string,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if c == nil || c.Client == nil || ctx.Err() != nil {
		return nil
	}
	if len(queries) == 0 {
		queries = coverTitleQueries(game, 3)
	}
	if len(queries) > 3 {
		queries = queries[:3]
	}
	if len(queries) == 0 {
		return nil
	}

	type matchItem struct {
		id        int
		name      string
		mainImage string
		conf      float64
	}

	searchResults := fanOutQueries(ctx, queries, 3, func(qCtx context.Context, q string) []matchItem {
		reqURL := fmt.Sprintf("%s/api/home/Search?Types=Game&Text=%s", c.baseURL(), url.QueryEscape(q))
		var resp cngalSearchResp
		out := c.Client.RequestJSON(qCtx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{
			TimeoutMs: 6500,
			Headers:   map[string]string{"Accept": "application/json"},
		}, &resp)
		record(attemptFromOutcome(out))
		if !out.OK() {
			return nil
		}
		var outMatches []matchItem
		for _, row := range resp.PagedResultDto.Data {
			e := row.Entry
			if e.ID <= 0 {
				continue
			}
			conf := maxVariantSimilarity(game, e.Name, e.DisplayName, e.AnotherName)
			if conf < 0.58 {
				continue
			}
			title := strings.TrimSpace(e.DisplayName)
			if title == "" {
				title = strings.TrimSpace(e.Name)
			}
			outMatches = append(outMatches, matchItem{
				id:        e.ID,
				name:      title,
				mainImage: strings.TrimSpace(e.MainImage),
				conf:      conf,
			})
		}
		return outMatches
	})

	bestByID := make(map[int]matchItem)
	for _, list := range searchResults {
		for _, m := range list {
			if prev, ok := bestByID[m.id]; !ok || m.conf > prev.conf {
				bestByID[m.id] = m
			}
		}
	}
	if len(bestByID) == 0 {
		return nil
	}

	matches := make([]matchItem, 0, len(bestByID))
	for _, m := range bestByID {
		matches = append(matches, m)
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].conf > matches[j].conf })
	if len(matches) > 2 {
		matches = matches[:2]
	}

	// Fetch entry details concurrently.
	idStrings := make([]string, len(matches))
	for i, m := range matches {
		idStrings[i] = fmt.Sprintf("%d", m.id)
	}
	views := fanOutQueries(ctx, idStrings, 2, func(vCtx context.Context, idStr string) *cngalEntryView {
		reqURL := fmt.Sprintf("%s/api/entries/GetEntryView/%s", c.baseURL(), idStr)
		var view cngalEntryView
		out := c.Client.RequestJSON(vCtx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{
			TimeoutMs: 6500,
			Headers:   map[string]string{"Accept": "application/json"},
		}, &view)
		record(attemptFromOutcome(out))
		if !out.OK() || view.ID <= 0 {
			return nil
		}
		return &view
	})

	seenURL := make(map[string]struct{})
	var tasks []downloadTask
	queue := func(rawURL string, weight float64, reason string) {
		u := strings.TrimSpace(rawURL)
		if u == "" || !strings.HasPrefix(strings.ToLower(u), "http") {
			return
		}
		if _, dup := seenURL[u]; dup {
			return
		}
		seenURL[u] = struct{}{}
		tasks = append(tasks, downloadTask{
			url:          u,
			source:       "CnGal 资料站",
			sourceWeight: weight,
			reason:       reason,
		})
	}

	for i, m := range matches {
		reasonBase := fmt.Sprintf("%s / CnGal %d", m.name, m.id)
		view := views[i]
		if view != nil {
			queue(view.BackgroundPicture, 152+m.conf*16, reasonBase+" 背景")
			queue(view.SmallBackgroundPicture, 146+m.conf*14, reasonBase+" 横版图")
			queue(view.MainPicture, 140+m.conf*14, reasonBase+" 主图")
			galleryCount := 0
			for _, grp := range view.Pictures {
				for _, pic := range grp.Values {
					if galleryCount >= 6 {
						break
					}
					if strings.TrimSpace(pic.URL) == "" {
						continue
					}
					queue(pic.URL, 134+m.conf*10-float64(galleryCount), reasonBase+" 相册")
					galleryCount++
				}
			}
		} else {
			queue(m.mainImage, 138+m.conf*14, reasonBase+" 主图")
		}
	}

	got := downloadParallel(ctx, 4, 6, tasks, download)
	for i := range got {
		got[i].ProviderID = "cngal"
	}
	return got
}
