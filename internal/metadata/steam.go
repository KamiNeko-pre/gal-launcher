package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const (
	defaultSteamStoreBase = "https://store.steampowered.com"
	defaultSteamCDNBase   = "https://cdn.cloudflare.steamstatic.com"
)

// SteamSearchItem represents a storesearch result item.
type SteamSearchItem struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// SteamAppDetail holds metadata returned by Steam's /api/appdetails endpoint.
type SteamAppDetail struct {
	AppID            int      `json:"steam_appid"`
	Type             string   `json:"type"`
	Name             string   `json:"name"`
	ShortDescription string   `json:"short_description"`
	AboutTheGame     string   `json:"about_the_game"`
	HeaderImage      string   `json:"header_image"`
	BackgroundRaw    string   `json:"background_raw"`
	Developers       []string `json:"developers"`
	ReleaseDate      struct {
		Date string `json:"date"`
	} `json:"release_date"`
	Genres []struct {
		Description string `json:"description"`
	} `json:"genres"`
}

// SteamClient queries Steam Store public APIs for metadata and localized titles.
type SteamClient struct {
	Client       *netclient.Client
	StoreBaseURL string
	CDNBaseURL   string
}

func (s *SteamClient) storeBase() string {
	b := strings.TrimRight(strings.TrimSpace(s.StoreBaseURL), "/")
	if b == "" {
		return defaultSteamStoreBase
	}
	return b
}

func (s *SteamClient) cdnBase() string {
	b := strings.TrimRight(strings.TrimSpace(s.CDNBaseURL), "/")
	if b == "" {
		return defaultSteamCDNBase
	}
	return b
}

// SteamSearchLocale picks the best Steam store locale for query script.
func SteamSearchLocale(query string) (lang, cc string) {
	hasKana := false
	hasHan := false
	for _, r := range query {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			hasKana = true
		} else if unicode.In(r, unicode.Han) {
			hasHan = true
		}
	}
	if hasKana {
		return "japanese", "jp"
	}
	if hasHan {
		return "schinese", "cn"
	}
	return "english", "us"
}

// Search queries Steam storesearch with script-appropriate locale.
func (s *SteamClient) Search(ctx context.Context, query string) ([]SteamSearchItem, netclient.Outcome) {
	if s == nil || s.Client == nil {
		return nil, netclient.Outcome{Status: domain.NetStatusNetworkErr}
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}
	}
	lang, cc := SteamSearchLocale(q)
	reqURL := fmt.Sprintf("%s/api/storesearch/?term=%s&l=%s&cc=%s", s.storeBase(), url.QueryEscape(q), lang, cc)
	var resp struct {
		Items []SteamSearchItem `json:"items"`
	}
	out := s.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 7000}, &resp)
	if !out.OK() {
		return nil, out
	}
	return resp.Items, out
}

// GetAppDetails fetches localized Steam store metadata for an AppID.
func (s *SteamClient) GetAppDetails(ctx context.Context, appID int) (*SteamAppDetail, netclient.Outcome) {
	if s == nil || s.Client == nil || appID <= 0 {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}
	}
	reqURL := fmt.Sprintf("%s/api/appdetails?appids=%d&l=schinese", s.storeBase(), appID)
	var rawMap map[string]struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	out := s.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 8000}, &rawMap)
	if !out.OK() {
		return nil, out
	}
	entry, ok := rawMap[strconv.Itoa(appID)]
	if !ok || !entry.Success || len(entry.Data) == 0 {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}
	}
	var detail SteamAppDetail
	if err := json.Unmarshal(entry.Data, &detail); err != nil {
		return nil, netclient.Outcome{Status: domain.NetStatusParseError, Err: err}
	}
	if detail.AppID == 0 {
		detail.AppID = appID
	}
	return &detail, out
}

// ToSteamCandidate builds a MetadataCandidate from a SteamSearchItem.
func ToSteamCandidate(query string, item SteamSearchItem, conf float64, includeImage bool, cdnBase string) domain.MetadataCandidate {
	cover := ""
	if includeImage {
		base := strings.TrimRight(strings.TrimSpace(cdnBase), "/")
		if base == "" {
			base = defaultSteamCDNBase
		}
		cover = fmt.Sprintf("%s/steam/apps/%d/header.jpg", base, item.ID)
	}
	return domain.MetadataCandidate{
		Source:       "steam",
		ProviderID:   "steam",
		SourceID:     strconv.Itoa(item.ID),
		Confidence:   conf,
		MatchedQuery: query,
		Title:        strings.TrimSpace(item.Name),
		CoverURL:     cover,
	}
}

// ToSteamDetailCandidate builds a direct MetadataCandidate from SteamAppDetail.
func ToSteamDetailCandidate(query string, detail SteamAppDetail, conf float64, includeImage bool) domain.MetadataCandidate {
	desc := CleanText(StripMarkup(detail.ShortDescription))
	if runes := []rune(desc); len(runes) > 220 {
		desc = string(runes[:220])
	}
	cover := ""
	if includeImage {
		cover = strings.TrimSpace(detail.HeaderImage)
	}
	return domain.MetadataCandidate{
		Source:             "steam",
		ProviderID:         "steam",
		SourceID:           strconv.Itoa(detail.AppID),
		Confidence:         conf,
		MatchedQuery:       query,
		Title:              strings.TrimSpace(detail.Name),
		Developer:          strings.Join(detail.Developers, ", "),
		ReleaseDate:        strings.TrimSpace(detail.ReleaseDate.Date),
		DescriptionPreview: desc,
		CoverURL:           cover,
	}
}

// ToSteamPatch builds a MetadataRebind GamePatch from SteamAppDetail.
func ToSteamPatch(
	game domain.Game,
	detail SteamAppDetail,
	confidence float64,
	settings domain.ProviderSettings,
	now time.Time,
) domain.GamePatch {
	src := "steam"
	srcID := strconv.Itoa(detail.AppID)
	title := strings.TrimSpace(detail.Name)
	dev := strings.Join(detail.Developers, ", ")
	desc := CleanText(StripMarkup(detail.ShortDescription))
	if desc == "" {
		desc = CleanText(StripMarkup(detail.AboutTheGame))
	}

	updatedAt := now.UTC().Format(time.RFC3339)
	patch := domain.GamePatch{
		Mode:               domain.PatchModeMetadataRebind,
		Title:              strPtrIfNonEmpty(title),
		Developer:          strPtrIfNonEmpty(dev),
		ReleaseDate:        strPtrIfNonEmpty(detail.ReleaseDate.Date),
		MetadataSource:     &src,
		MetadataSourceID:   &srcID,
		MetadataConfidence: &confidence,
		UpdatedAt:          &updatedAt,
	}
	if desc != "" {
		descHash := HashDescription(desc)
		patch.Description = &desc
		patch.DescriptionOriginal = &desc
		patch.DescriptionSourceHash = &descHash
		if IsAlreadyChinese(desc) {
			patch.DescriptionZh = &desc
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
	if len(detail.Genres) > 0 {
		tags := append([]string(nil), game.Tags...)
		seen := make(map[string]struct{}, len(tags))
		for _, t := range tags {
			seen[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
		}
		for _, g := range detail.Genres {
			name := strings.TrimSpace(g.Description)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if _, ok := seen[key]; !ok {
				seen[key] = struct{}{}
				tags = append(tags, name)
			}
		}
		patch.Tags = &tags
	}
	if domain.CanProviderServe(settings, "steam", domain.CapabilityImage) {
		heroURL := strings.TrimSpace(detail.BackgroundRaw)
		if heroURL == "" && detail.AppID > 0 {
			heroURL = fmt.Sprintf("%s/steam/apps/%d/library_hero.jpg", defaultSteamCDNBase, detail.AppID)
		}
		coverURL := strings.TrimSpace(detail.HeaderImage)
		if coverURL == "" {
			coverURL = heroURL
		}
		if strings.TrimSpace(game.CoverPath) == "" && coverURL != "" {
			patch.CoverPath = &coverURL
		}
		if strings.TrimSpace(game.BackgroundPath) == "" && heroURL != "" {
			patch.BackgroundPath = &heroURL
		}
	}
	return patch
}
