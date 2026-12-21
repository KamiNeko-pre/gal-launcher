package cover

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const (
	defaultTwitchAuthURL  = "https://id.twitch.tv/oauth2/token"
	defaultIGDBAPIBaseURL = "https://api.igdb.com/v4"
	defaultIGDBImageBase  = "https://images.igdb.com/igdb/image/upload/t_1080p"
)

// IGDBCoverSource fetches 1080p official artworks and screenshots from IGDB v4
// using Twitch OAuth2 client-credentials authentication.
type IGDBCoverSource struct {
	Client       *netclient.Client
	AuthURL      string
	APIBaseURL   string
	ImageBaseURL string

	mu           sync.Mutex
	token        string
	tokenKey     string
	tokenExpires time.Time
}

func (s *IGDBCoverSource) authURL() string {
	if b := strings.TrimSpace(s.AuthURL); b != "" {
		return b
	}
	return defaultTwitchAuthURL
}

func (s *IGDBCoverSource) apiBaseURL() string {
	if b := strings.TrimRight(strings.TrimSpace(s.APIBaseURL), "/"); b != "" {
		return b
	}
	return defaultIGDBAPIBaseURL
}

func (s *IGDBCoverSource) imageBaseURL() string {
	if b := strings.TrimRight(strings.TrimSpace(s.ImageBaseURL), "/"); b != "" {
		return b
	}
	return defaultIGDBImageBase
}

func (s *IGDBCoverSource) getAccessToken(ctx context.Context, clientID, clientSecret string, record func(AttemptRecord)) string {
	key := clientID + ":" + clientSecret
	s.mu.Lock()
	if s.token != "" && s.tokenKey == key && time.Now().Add(60*time.Second).Before(s.tokenExpires) {
		tok := s.token
		s.mu.Unlock()
		return tok
	}
	s.mu.Unlock()

	form := url.Values{
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"grant_type":    {"client_credentials"},
	}
	var resp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	out := s.Client.RequestJSON(ctx, http.MethodPost, s.authURL()+"?"+form.Encode(), nil, domain.NetRequestOptions{
		TimeoutMs: 7000,
		Headers:   map[string]string{"Accept": "application/json"},
	}, &resp)
	record(attemptFromOutcome(out))
	if !out.OK() || strings.TrimSpace(resp.AccessToken) == "" {
		return ""
	}
	ttl := time.Duration(resp.ExpiresIn) * time.Second
	if ttl <= 2*time.Minute {
		ttl = 30 * time.Minute
	}
	s.mu.Lock()
	s.token = resp.AccessToken
	s.tokenKey = key
	s.tokenExpires = time.Now().Add(ttl)
	s.mu.Unlock()
	return resp.AccessToken
}

type igdbImage struct {
	ImageID string `json:"image_id"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

type igdbGame struct {
	ID               int    `json:"id"`
	Name             string `json:"name"`
	AlternativeNames []struct {
		Name string `json:"name"`
	} `json:"alternative_names"`
	Artworks    []igdbImage `json:"artworks"`
	Screenshots []igdbImage `json:"screenshots"`
}

func escapeIGDBQuery(q string) string {
	q = strings.ReplaceAll(q, `\`, `\\`)
	q = strings.ReplaceAll(q, `"`, `\"`)
	return strings.TrimSpace(q)
}

// FindCandidates queries IGDB v4 concurrently using normalized English/Romaji/Japanese queries.
// When IGDB credentials are not configured, it returns nil immediately without network calls.
func (s *IGDBCoverSource) FindCandidates(
	ctx context.Context,
	id ResolvedIdentity,
	settings domain.ProviderSettings,
	download DownloadFunc,
	record func(AttemptRecord),
) []domain.CoverCandidate {
	if s == nil || s.Client == nil || ctx.Err() != nil {
		return nil
	}
	clientID := strings.TrimSpace(settings.IGDBClientID)
	clientSecret := strings.TrimSpace(settings.IGDBClientSecret)
	if clientID == "" || clientSecret == "" {
		return nil
	}

	token := s.getAccessToken(ctx, clientID, clientSecret, record)
	if token == "" {
		return nil
	}

	queries := id.EnglishQueries
	if len(queries) == 0 {
		queries = coverTitleQueries(id.EnrichedGame, 3)
	}
	if len(queries) > 3 {
		queries = queries[:3]
	}
	if len(queries) == 0 {
		return nil
	}

	headers := map[string]string{
		"Client-ID":     clientID,
		"Authorization": "Bearer " + token,
		"Accept":        "application/json",
		"Content-Type":  "text/plain",
	}

	type matchedGame struct {
		game igdbGame
		conf float64
	}

	perQuery := fanOutQueries(ctx, queries, 3, func(qCtx context.Context, q string) []matchedGame {
		escaped := escapeIGDBQuery(q)
		if escaped == "" {
			return nil
		}
		body := fmt.Sprintf(`search "%s"; fields name,alternative_names.name,artworks.image_id,artworks.width,artworks.height,screenshots.image_id,screenshots.width,screenshots.height; limit 6;`, escaped)
		var rows []igdbGame
		out := s.Client.RequestJSON(qCtx, http.MethodPost, s.apiBaseURL()+"/games", []byte(body), domain.NetRequestOptions{
			TimeoutMs: 7000,
			Headers:   headers,
		}, &rows)
		record(attemptFromOutcome(out))
		if !out.OK() {
			return nil
		}
		var outMatches []matchedGame
		for _, g := range rows {
			titles := make([]string, 0, 1+len(g.AlternativeNames))
			titles = append(titles, g.Name)
			for _, alt := range g.AlternativeNames {
				if alt.Name != "" {
					titles = append(titles, alt.Name)
				}
			}
			conf := maxVariantSimilarity(id.EnrichedGame, titles...)
			if conf < 0.58 {
				continue
			}
			outMatches = append(outMatches, matchedGame{game: g, conf: conf})
		}
		return outMatches
	})

	bestByID := make(map[int]matchedGame)
	for _, list := range perQuery {
		for _, m := range list {
			if prev, ok := bestByID[m.game.ID]; !ok || m.conf > prev.conf {
				bestByID[m.game.ID] = m
			}
		}
	}
	if len(bestByID) == 0 {
		return nil
	}

	matches := make([]matchedGame, 0, len(bestByID))
	for _, m := range bestByID {
		matches = append(matches, m)
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].conf > matches[j].conf })
	if len(matches) > 2 {
		matches = matches[:2]
	}

	seen := make(map[string]struct{})
	var tasks []downloadTask
	queueImg := func(img igdbImage, source string, weight float64, reason string) {
		if strings.TrimSpace(img.ImageID) == "" {
			return
		}
		if img.Width > 0 && img.Height > 0 && !IsLandscapeCoverDimensions(img.Width, img.Height) {
			return
		}
		rawURL := fmt.Sprintf("%s/%s.jpg", s.imageBaseURL(), img.ImageID)
		if _, dup := seen[rawURL]; dup {
			return
		}
		seen[rawURL] = struct{}{}
		tasks = append(tasks, downloadTask{
			url:          rawURL,
			source:       source,
			sourceWeight: weight,
			reason:       reason,
		})
	}

	// Queue clean official artworks first, then landscape screenshots as secondary candidates.
	for _, m := range matches {
		for idx, art := range m.game.Artworks {
			if idx >= 4 {
				break
			}
			queueImg(art, "IGDB 原画", 156+m.conf*14-float64(idx*2), fmt.Sprintf("%s / IGDB %d", m.game.Name, m.game.ID))
		}
	}
	for _, m := range matches {
		for idx, ss := range m.game.Screenshots {
			if idx >= 4 {
				break
			}
			queueImg(ss, "IGDB 截图", 118+m.conf*10-float64(idx*2), fmt.Sprintf("%s / IGDB %d", m.game.Name, m.game.ID))
		}
	}

	got := downloadParallel(ctx, 4, 6, tasks, download)
	for i := range got {
		got[i].ProviderID = "igdb"
	}
	return got
}
