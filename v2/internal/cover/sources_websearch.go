package cover

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const (
	defaultBraveImageSearchURL = "https://api.search.brave.com/res/v1/images/search"
	defaultGoogleCSEURL        = "https://www.googleapis.com/customsearch/v1"
)

// WebSearchCoverSource uses official documented search APIs (Brave Search Image API
// and/or Google Custom Search JSON API) purely as an on-demand fallback when structured
// game databases return insufficient high-resolution landscape candidates.
type WebSearchCoverSource struct {
	Client        *netclient.Client
	BraveEndpoint string
	GoogleCSEURL  string
}

func (w *WebSearchCoverSource) braveEndpoint() string {
	if b := strings.TrimSpace(w.BraveEndpoint); b != "" {
		return b
	}
	return defaultBraveImageSearchURL
}

func (w *WebSearchCoverSource) googleCSEEndpoint() string {
	if b := strings.TrimSpace(w.GoogleCSEURL); b != "" {
		return b
	}
	return defaultGoogleCSEURL
}

// HasConfiguredAPI reports whether any official image search API credential is present.
func HasConfiguredWebSearchAPI(settings domain.ProviderSettings) bool {
	if strings.TrimSpace(settings.BraveSearchAPIKey) != "" {
		return true
	}
	return strings.TrimSpace(settings.GoogleCSEAPIKey) != "" && strings.TrimSpace(settings.GoogleCSECX) != ""
}

// FindCandidates queries configured official search APIs concurrently for widescreen
// key visuals / wallpapers of the resolved game title.
func (w *WebSearchCoverSource) FindCandidates(
	ctx context.Context,
	id ResolvedIdentity,
	settings domain.ProviderSettings,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if w == nil || w.Client == nil || ctx.Err() != nil || !HasConfiguredWebSearchAPI(settings) {
		return nil
	}

	baseTitle := strings.TrimSpace(id.EnrichedGame.OriginalTitle)
	if baseTitle == "" {
		baseTitle = strings.TrimSpace(id.EnrichedGame.Title)
	}
	if baseTitle == "" && len(id.EnglishQueries) > 0 {
		baseTitle = id.EnglishQueries[0]
	}
	if baseTitle == "" {
		return nil
	}

	searchTerms := []string{
		fmt.Sprintf(`"%s" wallpaper`, baseTitle),
		fmt.Sprintf(`"%s" key visual`, baseTitle),
	}
	if len(id.EnglishQueries) > 0 && !strings.EqualFold(id.EnglishQueries[0], baseTitle) {
		searchTerms = append(searchTerms, fmt.Sprintf(`"%s" wallpaper`, id.EnglishQueries[0]))
	}

	var (
		mu      sync.Mutex
		seenURL = make(map[string]struct{})
		tasks   []downloadTask
	)
	addTask := func(rawURL, source, reason string, width, height int, weight float64) {
		u := strings.TrimSpace(rawURL)
		if u == "" || !strings.HasPrefix(strings.ToLower(u), "http") {
			return
		}
		if width > 0 && height > 0 && !IsLandscapeCoverDimensions(width, height) {
			return
		}
		if URLHintScore(u) <= -40 {
			return
		}
		mu.Lock()
		defer mu.Unlock()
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

	var wg sync.WaitGroup
	braveKey := strings.TrimSpace(settings.BraveSearchAPIKey)
	if braveKey != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fanOutQueries(ctx, searchTerms, len(searchTerms), func(qCtx context.Context, term string) struct{} {
				u := fmt.Sprintf("%s?q=%s&count=10&safesearch=moderate", w.braveEndpoint(), url.QueryEscape(term))
				var resp struct {
					Results []struct {
						Title      string `json:"title"`
						Properties struct {
							URL    string `json:"url"`
							Width  int    `json:"width"`
							Height int    `json:"height"`
						} `json:"properties"`
					} `json:"results"`
				}
				out := w.Client.RequestJSON(qCtx, http.MethodGet, u, nil, domain.NetRequestOptions{
					TimeoutMs: 6500,
					Headers: map[string]string{
						"Accept":               "application/json",
						"X-Subscription-Token": braveKey,
					},
				}, &resp)
				record(attemptFromOutcome(out))
				if !out.OK() {
					return struct{}{}
				}
				for idx, r := range resp.Results {
					addTask(r.Properties.URL, "官方图搜", fmt.Sprintf("%s / Brave", baseTitle), r.Properties.Width, r.Properties.Height, 134-float64(idx*2))
				}
				return struct{}{}
			})
		}()
	}

	googleKey := strings.TrimSpace(settings.GoogleCSEAPIKey)
	googleCX := strings.TrimSpace(settings.GoogleCSECX)
	if googleKey != "" && googleCX != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fanOutQueries(ctx, searchTerms[:min(2, len(searchTerms))], 2, func(qCtx context.Context, term string) struct{} {
				u := fmt.Sprintf("%s?key=%s&cx=%s&searchType=image&imgSize=xlarge&num=8&q=%s",
					w.googleCSEEndpoint(),
					url.QueryEscape(googleKey),
					url.QueryEscape(googleCX),
					url.QueryEscape(term),
				)
				var resp struct {
					Items []struct {
						Link  string `json:"link"`
						Title string `json:"title"`
						Image struct {
							Width  int `json:"width"`
							Height int `json:"height"`
						} `json:"image"`
					} `json:"items"`
				}
				out := w.Client.RequestJSON(qCtx, http.MethodGet, u, nil, domain.NetRequestOptions{
					TimeoutMs: 6500,
					Headers:   map[string]string{"Accept": "application/json"},
				}, &resp)
				record(attemptFromOutcome(out))
				if !out.OK() {
					return struct{}{}
				}
				for idx, item := range resp.Items {
					addTask(item.Link, "官方图搜", fmt.Sprintf("%s / Google CSE", baseTitle), item.Image.Width, item.Image.Height, 134-float64(idx*2))
				}
				return struct{}{}
			})
		}()
	}

	wg.Wait()
	if len(tasks) == 0 {
		return nil
	}
	if len(tasks) > 12 {
		tasks = tasks[:12]
	}

	got := downloadParallel(ctx, 4, 5, tasks, download)
	for i := range got {
		got[i].ProviderID = "community"
	}
	return got
}
