package metadata

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const (
	defaultYmGalBaseURL      = "https://www.ymgal.games"
	defaultYmGalClientID     = "ymgal"
	defaultYmGalClientSecret = "luna0327"
)

// YmGalWebsite represents an external link recorded on a YmGal game archive.
type YmGalWebsite struct {
	Title string `json:"title"`
	Link  string `json:"link"`
}

// YmGalExtensionName represents an alternate/localized title on YmGal.
type YmGalExtensionName struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Desc string `json:"desc"`
}

// YmGalSearchItem is a single entry returned by /open/archive/search-game.
type YmGalSearchItem struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	ChineseName string `json:"chineseName"`
	MainImg     string `json:"mainImg"`
	OrgName     string `json:"orgName"`
	ReleaseDate string `json:"releaseDate"`
	HaveChinese *bool  `json:"haveChinese"`
	Weights     int    `json:"weights"`
	Score       string `json:"score"`
}

// YmGalGameDetail is the full archive payload returned by /open/archive?gid=.
type YmGalGameDetail struct {
	GID           int64                `json:"gid"`
	Name          string               `json:"name"`
	ChineseName   string               `json:"chineseName"`
	MainImg       string               `json:"mainImg"`
	ReleaseDate   string               `json:"releaseDate"`
	Introduction  string               `json:"introduction"`
	DeveloperID   int64                `json:"developerId"`
	DeveloperName string               `json:"-"`
	ExtensionName []YmGalExtensionName `json:"extensionName"`
	Websites      []YmGalWebsite       `json:"website"`
}

// YmGalClient queries the official YmGal Open API (OAuth2 client credentials).
type YmGalClient struct {
	Client       *netclient.Client
	BaseURL      string
	ClientID     string
	ClientSecret string

	tokMu      sync.Mutex
	token      string
	tokenUntil time.Time
}

func (y *YmGalClient) baseURL() string {
	b := strings.TrimRight(strings.TrimSpace(y.BaseURL), "/")
	if b == "" {
		return defaultYmGalBaseURL
	}
	return b
}

func (y *YmGalClient) credentials() (string, string) {
	id := strings.TrimSpace(y.ClientID)
	sec := strings.TrimSpace(y.ClientSecret)
	if id == "" {
		id = defaultYmGalClientID
	}
	if sec == "" {
		sec = defaultYmGalClientSecret
	}
	return id, sec
}

func (y *YmGalClient) accessToken(ctx context.Context) (string, netclient.Outcome) {
	y.tokMu.Lock()
	if y.token != "" && time.Now().Before(y.tokenUntil) {
		tok := y.token
		y.tokMu.Unlock()
		return tok, netclient.Outcome{Status: domain.NetStatusSuccess}
	}
	y.tokMu.Unlock()

	cid, csec := y.credentials()
	tokURL := fmt.Sprintf(
		"%s/oauth/token?grant_type=client_credentials&client_id=%s&client_secret=%s&scope=public",
		y.baseURL(),
		url.QueryEscape(cid),
		url.QueryEscape(csec),
	)
	var resp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	out := y.Client.RequestJSON(ctx, http.MethodGet, tokURL, nil, domain.NetRequestOptions{
		TimeoutMs: 7000,
	}, &resp)
	if !out.OK() {
		return "", out
	}
	if strings.TrimSpace(resp.AccessToken) == "" {
		return "", netclient.Outcome{
			Status:     domain.NetStatusParseError,
			HTTPStatus: out.HTTPStatus,
			Err:        fmt.Errorf("ymgal oauth returned empty access_token"),
		}
	}
	ttl := resp.ExpiresIn
	if ttl <= 120 {
		ttl = 1800
	} else {
		ttl -= 60
	}
	y.tokMu.Lock()
	y.token = resp.AccessToken
	y.tokenUntil = time.Now().Add(time.Duration(ttl) * time.Second)
	y.tokMu.Unlock()
	return resp.AccessToken, out
}

func (y *YmGalClient) authHeaders(tok string) map[string]string {
	return map[string]string{
		"Authorization": "Bearer " + tok,
		"Accept":        "application/json",
		"version":       "1",
	}
}

// Search queries YmGal's archive list endpoint for games matching keyword.
func (y *YmGalClient) Search(ctx context.Context, keyword string) ([]YmGalSearchItem, netclient.Outcome) {
	if y == nil || y.Client == nil {
		return nil, netclient.Outcome{Status: domain.NetStatusNetworkErr}
	}
	q := strings.TrimSpace(keyword)
	if q == "" {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}
	}
	tok, out := y.accessToken(ctx)
	if !out.OK() {
		return nil, out
	}
	reqURL := fmt.Sprintf(
		"%s/open/archive/search-game?mode=list&keyword=%s&pageNum=1&pageSize=10",
		y.baseURL(),
		url.QueryEscape(q),
	)
	var resp struct {
		Success bool   `json:"success"`
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
		Data    struct {
			Result []YmGalSearchItem `json:"result"`
		} `json:"data"`
	}
	out = y.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{
		TimeoutMs: 8000,
		Headers:   y.authHeaders(tok),
	}, &resp)
	if !out.OK() {
		return nil, out
	}
	if !resp.Success || resp.Code != 0 {
		msg := strings.TrimSpace(resp.Msg)
		if msg == "" {
			msg = fmt.Sprintf("ymgal search failed (success=%v, code=%d)", resp.Success, resp.Code)
		}
		return nil, netclient.Outcome{
			Status:     domain.NetStatusNetworkErr,
			HTTPStatus: out.HTTPStatus,
			Err:        fmt.Errorf("%s", msg),
		}
	}
	return resp.Data.Result, out
}

// GetByID fetches full archive details for a YmGal gid (e.g. "22374" or "GA22374").
func (y *YmGalClient) GetByID(ctx context.Context, rawID string) (*YmGalGameDetail, netclient.Outcome) {
	if y == nil || y.Client == nil {
		return nil, netclient.Outcome{Status: domain.NetStatusNetworkErr}
	}
	gidStr := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(rawID)), "GA")
	gid, err := strconv.ParseInt(gidStr, 10, 64)
	if err != nil || gid <= 0 {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}
	}
	tok, out := y.accessToken(ctx)
	if !out.OK() {
		return nil, out
	}
	reqURL := fmt.Sprintf("%s/open/archive?gid=%d", y.baseURL(), gid)
	var resp struct {
		Success bool   `json:"success"`
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
		Data    struct {
			Game *YmGalGameDetail `json:"game"`
		} `json:"data"`
	}
	out = y.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{
		TimeoutMs: 8000,
		Headers:   y.authHeaders(tok),
	}, &resp)
	if !out.OK() {
		return nil, out
	}
	if !resp.Success || resp.Code != 0 {
		msg := strings.TrimSpace(resp.Msg)
		if msg == "" {
			msg = fmt.Sprintf("ymgal archive fetch failed (success=%v, code=%d)", resp.Success, resp.Code)
		}
		return nil, netclient.Outcome{
			Status:     domain.NetStatusNetworkErr,
			HTTPStatus: out.HTTPStatus,
			Err:        fmt.Errorf("%s", msg),
		}
	}
	if resp.Data.Game == nil {
		return nil, netclient.Outcome{
			Status:     domain.NetStatusNoMatch,
			HTTPStatus: out.HTTPStatus,
			Err:        fmt.Errorf("ymgal archive returned empty game data"),
		}
	}
	detail := resp.Data.Game
	if detail.GID == 0 {
		detail.GID = gid
	}
	if detail.DeveloperID > 0 {
		detail.DeveloperName = y.fetchOrgName(ctx, tok, detail.DeveloperID)
	}
	return detail, out
}

func (y *YmGalClient) fetchOrgName(ctx context.Context, tok string, orgID int64) string {
	reqURL := fmt.Sprintf("%s/open/archive?orgId=%d", y.baseURL(), orgID)
	var resp struct {
		Data struct {
			Org *struct {
				Name        string `json:"name"`
				ChineseName string `json:"chineseName"`
			} `json:"org"`
		} `json:"data"`
	}
	out := y.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{
		TimeoutMs: 5000,
		Headers:   y.authHeaders(tok),
	}, &resp)
	if !out.OK() || resp.Data.Org == nil {
		return ""
	}
	if s := strings.TrimSpace(resp.Data.Org.ChineseName); s != "" {
		return s
	}
	return strings.TrimSpace(resp.Data.Org.Name)
}

var reSteamAppURL = regexp.MustCompile(`(?i)store\.steampowered\.com/app/(\d+)`)

// ExtractSteamAppIDFromYmGalLinks extracts a Steam AppID from YmGal external links.
func ExtractSteamAppIDFromYmGalLinks(links []YmGalWebsite) int {
	for _, w := range links {
		if m := reSteamAppURL.FindStringSubmatch(w.Link); len(m) >= 2 {
			if id, err := strconv.Atoi(m[1]); err == nil && id > 0 {
				return id
			}
		}
	}
	return 0
}

// ScoreYmGalItem computes similarity between query and a YmGal search item.
func ScoreYmGalItem(query string, item YmGalSearchItem) float64 {
	best := 0.0
	for _, candidate := range []string{item.ChineseName, item.Name} {
		if c := strings.TrimSpace(candidate); c != "" {
			if sc := Similarity(query, c); sc > best {
				best = sc
			}
		}
	}
	return best
}

// ToYmGalCandidate converts a YmGal search result into a MetadataCandidate.
func ToYmGalCandidate(query string, item YmGalSearchItem, conf float64, includeImage bool) domain.MetadataCandidate {
	title := strings.TrimSpace(item.ChineseName)
	if title == "" {
		title = strings.TrimSpace(item.Name)
	}
	cover := ""
	if includeImage {
		cover = strings.TrimSpace(item.MainImg)
	}
	return domain.MetadataCandidate{
		Source:        "ymgal",
		ProviderID:    "ymgal",
		SourceID:      strconv.FormatInt(item.ID, 10),
		Confidence:    conf,
		MatchedQuery:  query,
		Title:         title,
		OriginalTitle: strings.TrimSpace(item.Name),
		Developer:     strings.TrimSpace(item.OrgName),
		ReleaseDate:   strings.TrimSpace(item.ReleaseDate),
		CoverURL:      cover,
	}
}

// ToYmGalDetailCandidate converts a fetched YmGalGameDetail into a direct MetadataCandidate.
func ToYmGalDetailCandidate(query string, detail YmGalGameDetail, conf float64, includeImage bool) domain.MetadataCandidate {
	title := strings.TrimSpace(detail.ChineseName)
	if title == "" {
		title = strings.TrimSpace(detail.Name)
	}
	cover := ""
	if includeImage {
		cover = strings.TrimSpace(detail.MainImg)
	}
	intro := CleanText(StripMarkup(detail.Introduction))
	if runes := []rune(intro); len(runes) > 220 {
		intro = string(runes[:220])
	}
	return domain.MetadataCandidate{
		Source:             "ymgal",
		ProviderID:         "ymgal",
		SourceID:           strconv.FormatInt(detail.GID, 10),
		Confidence:         conf,
		MatchedQuery:       query,
		Title:              title,
		OriginalTitle:      strings.TrimSpace(detail.Name),
		Developer:          strings.TrimSpace(detail.DeveloperName),
		ReleaseDate:        strings.TrimSpace(detail.ReleaseDate),
		DescriptionPreview: intro,
		CoverURL:           cover,
	}
}

// ToYmGalPatch builds a MetadataRebind GamePatch from YmGal archive details.
func ToYmGalPatch(
	game domain.Game,
	detail YmGalGameDetail,
	confidence float64,
	settings domain.ProviderSettings,
	now time.Time,
) domain.GamePatch {
	title := strings.TrimSpace(detail.ChineseName)
	if title == "" {
		title = strings.TrimSpace(detail.Name)
	}
	orig := strings.TrimSpace(detail.Name)
	if orig == "" {
		orig = title
	}
	localized := &domain.LocalizedTitles{
		Zh: strings.TrimSpace(detail.ChineseName),
		Ja: strings.TrimSpace(detail.Name),
	}
	var aliases []domain.TitleAlias
	seen := make(map[string]struct{})
	addAlias := func(t, lang string) {
		trimmed := strings.TrimSpace(t)
		if trimmed == "" {
			return
		}
		key := strings.ToLower(trimmed)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		aliases = append(aliases, domain.TitleAlias{Title: trimmed, Language: lang})
	}
	addAlias(detail.ChineseName, "zh")
	addAlias(detail.Name, "ja")
	for _, ext := range detail.ExtensionName {
		addAlias(ext.Name, "")
	}

	intro := CleanText(StripMarkup(detail.Introduction))
	src := "ymgal"
	srcID := strconv.FormatInt(detail.GID, 10)
	updatedAt := now.UTC().Format(time.RFC3339)
	patch := domain.GamePatch{
		Mode:               domain.PatchModeMetadataRebind,
		Title:              strPtrIfNonEmpty(title),
		OriginalTitle:      strPtrIfNonEmpty(orig),
		LocalizedTitles:    localized,
		TitleAliases:       &aliases,
		Developer:          strPtrIfNonEmpty(detail.DeveloperName),
		ReleaseDate:        strPtrIfNonEmpty(detail.ReleaseDate),
		MetadataSource:     &src,
		MetadataSourceID:   &srcID,
		MetadataConfidence: &confidence,
		UpdatedAt:          &updatedAt,
	}
	if intro != "" {
		descHash := HashDescription(intro)
		patch.Description = &intro
		patch.DescriptionOriginal = &intro
		patch.DescriptionSourceHash = &descHash
		if IsAlreadyChinese(intro) {
			patch.DescriptionZh = &intro
			st := domain.TranslationAlreadyZh
			patch.TranslationStatus = &st
			patch.TranslationUpdatedAt = &updatedAt
		} else if isDifferentMetadataWork(game, src, srcID) {
			empty := ""
			patch.DescriptionZh = &empty
		}
	} else if isDifferentMetadataWork(game, src, srcID) && game.DescriptionZh != "" {
		empty := ""
		patch.DescriptionZh = &empty
	}
	if domain.CanProviderServe(settings, "ymgal", domain.CapabilityImage) {
		if img := strings.TrimSpace(detail.MainImg); img != "" {
			coverTarget := strings.TrimSpace(game.CoverPath)
			if coverTarget == "" {
				patch.CoverPath = &img
				coverTarget = img
			}
			if strings.TrimSpace(game.BackgroundPath) == "" && coverTarget != "" && coverTarget != img {
				patch.BackgroundPath = &img
			}
		}
	}
	return patch
}
