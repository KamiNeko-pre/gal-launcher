package metadata

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const defaultDLsiteBase = "https://www.dlsite.com"

// DLsiteProduct holds structured metadata from DLsite's official product.json API.
type DLsiteProduct struct {
	WorkNo      string   `json:"workno"`
	WorkName    string   `json:"work_name"`
	MakerName   string   `json:"maker_name"`
	RegistDate  string   `json:"regist_date"`
	IntroS      string   `json:"intro_s"`
	ImageMain   string   `json:"-"`
	SampleImage []string `json:"-"`
}

// DLsiteClient queries DLsite's public product JSON API for direct work IDs (RJ/VJ/BJ).
type DLsiteClient struct {
	Client  *netclient.Client
	BaseURL string
}

func (d *DLsiteClient) baseURL() string {
	b := strings.TrimRight(strings.TrimSpace(d.BaseURL), "/")
	if b == "" {
		return defaultDLsiteBase
	}
	return b
}

func dlsiteSiteForWorkID(workID string) string {
	upper := strings.ToUpper(strings.TrimSpace(workID))
	switch {
	case strings.HasPrefix(upper, "VJ"):
		return "pro"
	case strings.HasPrefix(upper, "BJ"):
		return "books"
	default:
		return "maniax"
	}
}

func normalizeDLsiteURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "//") {
		return "https:" + trimmed
	}
	return trimmed
}

// GetByWorkID fetches exact DLsite product metadata for RJ/VJ/BJ work IDs.
func (d *DLsiteClient) GetByWorkID(ctx context.Context, rawWorkID string) (*DLsiteProduct, netclient.Outcome) {
	if d == nil || d.Client == nil {
		return nil, netclient.Outcome{Status: domain.NetStatusNetworkErr}
	}
	workID := strings.ToUpper(strings.TrimSpace(rawWorkID))
	if len(workID) < 4 {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}
	}
	site := dlsiteSiteForWorkID(workID)
	reqURL := fmt.Sprintf("%s/%s/api/=/product.json?workno=%s", d.baseURL(), site, url.QueryEscape(workID))
	var list []struct {
		WorkNo     string `json:"workno"`
		WorkName   string `json:"work_name"`
		MakerName  string `json:"maker_name"`
		RegistDate string `json:"regist_date"`
		IntroS     string `json:"intro_s"`
		ImageMain  struct {
			URL string `json:"url"`
		} `json:"image_main"`
		ImageSamples []struct {
			URL string `json:"url"`
		} `json:"image_samples"`
	}
	out := d.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 8000}, &list)
	if !out.OK() || len(list) == 0 {
		return nil, out
	}
	first := list[0]
	prod := &DLsiteProduct{
		WorkNo:     strings.ToUpper(strings.TrimSpace(first.WorkNo)),
		WorkName:   strings.TrimSpace(first.WorkName),
		MakerName:  strings.TrimSpace(first.MakerName),
		RegistDate: strings.TrimSpace(first.RegistDate),
		IntroS:     CleanText(StripMarkup(first.IntroS)),
		ImageMain:  normalizeDLsiteURL(first.ImageMain.URL),
	}
	if prod.WorkNo == "" {
		prod.WorkNo = workID
	}
	for _, s := range first.ImageSamples {
		if u := normalizeDLsiteURL(s.URL); u != "" {
			prod.SampleImage = append(prod.SampleImage, u)
		}
	}
	return prod, out
}

// ToDLsiteCandidate builds a MetadataCandidate from DLsiteProduct.
func ToDLsiteCandidate(query string, prod DLsiteProduct, conf float64, includeImage bool) domain.MetadataCandidate {
	cover := ""
	if includeImage {
		cover = prod.ImageMain
	}
	preview := prod.IntroS
	if runes := []rune(preview); len(runes) > 220 {
		preview = string(runes[:220])
	}
	return domain.MetadataCandidate{
		Source:             "dlsite",
		ProviderID:         "community",
		SourceID:           prod.WorkNo,
		Confidence:         conf,
		MatchedQuery:       query,
		Title:              prod.WorkName,
		OriginalTitle:      prod.WorkName,
		Developer:          prod.MakerName,
		ReleaseDate:        prod.RegistDate,
		DescriptionPreview: preview,
		CoverURL:           cover,
	}
}

// ToDLsitePatch builds a MetadataRebind GamePatch from DLsiteProduct.
func ToDLsitePatch(
	game domain.Game,
	prod DLsiteProduct,
	confidence float64,
	settings domain.ProviderSettings,
	now time.Time,
) domain.GamePatch {
	src := "dlsite"
	srcID := prod.WorkNo
	updatedAt := now.UTC().Format(time.RFC3339)
	patch := domain.GamePatch{
		Mode:               domain.PatchModeMetadataRebind,
		Title:              strPtrIfNonEmpty(prod.WorkName),
		OriginalTitle:      strPtrIfNonEmpty(prod.WorkName),
		Developer:          strPtrIfNonEmpty(prod.MakerName),
		ReleaseDate:        strPtrIfNonEmpty(prod.RegistDate),
		MetadataSource:     &src,
		MetadataSourceID:   &srcID,
		MetadataConfidence: &confidence,
		UpdatedAt:          &updatedAt,
	}
	if prod.IntroS != "" {
		descHash := HashDescription(prod.IntroS)
		patch.Description = &prod.IntroS
		patch.DescriptionOriginal = &prod.IntroS
		patch.DescriptionSourceHash = &descHash
		if IsAlreadyChinese(prod.IntroS) {
			patch.DescriptionZh = &prod.IntroS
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
	if domain.CanProviderServe(settings, "community", domain.CapabilityImage) {
		coverTarget := strings.TrimSpace(game.CoverPath)
		if prod.ImageMain != "" && coverTarget == "" {
			img := prod.ImageMain
			patch.CoverPath = &img
			coverTarget = img
		}
		if strings.TrimSpace(game.BackgroundPath) == "" {
			for _, s := range prod.SampleImage {
				sample := strings.TrimSpace(s)
				if sample != "" && sample != prod.ImageMain && sample != coverTarget {
					bg := sample
					patch.BackgroundPath = &bg
					break
				}
			}
		}
	}
	return patch
}
