package metadata

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const (
	defaultVNDBBaseURL = "https://api.vndb.org"

	// vndbSearchResultsLimit aligns VNDB /kana/vn page size with Service's
	// candidate pool cap (maxSearchCandidates = 12) so multi-volume series
	// (e.g. 7+ entries) are not truncated before title scoring.
	vndbSearchResultsLimit = maxSearchCandidates
)

const vndbDefaultFields = "id,title,alttitle,titles.title,titles.latin,titles.lang,titles.main,description,image.url,screenshots.url,screenshots.thumbnail,released,developers.name,tags.name,tags.rating,tags.spoiler,tags.category,extlinks.url,extlinks.label,extlinks.name"

// VNDBTitle represents one entry in VNDB's titles array.
type VNDBTitle struct {
	Title string `json:"title"`
	Latin string `json:"latin"`
	Lang  string `json:"lang"`
	Main  bool   `json:"main"`
}

// VNDBImage holds a VNDB cover image URL.
type VNDBImage struct {
	URL string `json:"url"`
}

// VNDBScreenshot holds a VNDB screenshot URL and thumbnail.
type VNDBScreenshot struct {
	URL       string `json:"url"`
	Thumbnail string `json:"thumbnail"`
}

// VNDBDeveloper holds a developer credit.
type VNDBDeveloper struct {
	Name string `json:"name"`
}

// VNDBTag holds a VNDB tag with spoiler and rating metadata.
type VNDBTag struct {
	Name     string  `json:"name"`
	Category string  `json:"category"`
	Rating   float64 `json:"rating"`
	Spoiler  int     `json:"spoiler"`
}

// VNDBExtLink holds an external link associated with a VNDB entry.
type VNDBExtLink struct {
	URL   string `json:"url"`
	Label string `json:"label"`
	Name  string `json:"name"`
}

// VNDBVisualNovel models the VNDB Kana API /vn result object.
type VNDBVisualNovel struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	AltTitle    string           `json:"alttitle"`
	Titles      []VNDBTitle      `json:"titles"`
	Description string           `json:"description"`
	Image       *VNDBImage       `json:"image"`
	Screenshots []VNDBScreenshot `json:"screenshots"`
	Released    string           `json:"released"`
	Developers  []VNDBDeveloper  `json:"developers"`
	Tags        []VNDBTag        `json:"tags"`
	ExtLinks    []VNDBExtLink    `json:"extlinks"`
}

type vndbQueryRequest struct {
	Filters []string `json:"filters"`
	Fields  string   `json:"fields"`
	Results int      `json:"results"`
}

type vndbQueryResponse struct {
	Results []VNDBVisualNovel `json:"results"`
}

// VNDBClient queries the VNDB Kana API using netclient.
type VNDBClient struct {
	Client  *netclient.Client
	BaseURL string
}

func (c *VNDBClient) baseURL() string {
	b := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if b == "" {
		return defaultVNDBBaseURL
	}
	return b
}

// Search queries VNDB /kana/vn by title search string.
func (c *VNDBClient) Search(ctx context.Context, query string) ([]VNDBVisualNovel, netclient.Outcome) {
	req := vndbQueryRequest{
		Filters: []string{"search", "=", query},
		Fields:  vndbDefaultFields,
		Results: vndbSearchResultsLimit,
	}
	var resp vndbQueryResponse
	out := c.Client.RequestJSON(ctx, http.MethodPost, c.baseURL()+"/kana/vn", req, domain.NetRequestOptions{TimeoutMs: 7000}, &resp)
	if !out.OK() {
		return nil, out
	}
	return resp.Results, out
}

// GetByID fetches a single VNDB visual novel by ID (e.g. "v17").
func (c *VNDBClient) GetByID(ctx context.Context, id string) (*VNDBVisualNovel, netclient.Outcome) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, netclient.Outcome{Status: domain.NetStatusNoMatch}
	}
	req := vndbQueryRequest{
		Filters: []string{"id", "=", id},
		Fields:  vndbDefaultFields,
		Results: 1,
	}
	var resp vndbQueryResponse
	out := c.Client.RequestJSON(ctx, http.MethodPost, c.baseURL()+"/kana/vn", req, domain.NetRequestOptions{TimeoutMs: 7000}, &resp)
	if !out.OK() {
		return nil, out
	}
	if len(resp.Results) == 0 {
		out.Status = domain.NetStatusNoMatch
		return nil, out
	}
	vn := resp.Results[0]
	return &vn, out
}

// ScoreVNDBCandidate computes the best similarity across all VNDB title variants.
func ScoreVNDBCandidate(query string, vn VNDBVisualNovel) float64 {
	best := 0.0
	check := func(v string) {
		if v == "" {
			return
		}
		if s := Similarity(query, v); s > best {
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

// ToVNDBCandidate maps a VNDB record to a normalized MetadataCandidate.
func ToVNDBCandidate(query string, vn VNDBVisualNovel, confidence float64, includeImage bool) domain.MetadataCandidate {
	devs := make([]string, 0, len(vn.Developers))
	for _, d := range vn.Developers {
		if name := CleanText(d.Name); name != "" {
			devs = append(devs, name)
		}
	}
	orig, _, _ := ExtractVNDBTitleFields(vn)
	coverURL := ""
	if includeImage && vn.Image != nil {
		coverURL = CleanText(vn.Image.URL)
	}
	return domain.MetadataCandidate{
		Source:             "vndb",
		ProviderID:         "vndb",
		SourceID:           vn.ID,
		Confidence:         confidence,
		MatchedQuery:       query,
		Title:              PickPreferredVNDBTitle(vn),
		OriginalTitle:      orig,
		Developer:          strings.Join(devs, ", "),
		ReleaseDate:        CleanText(vn.Released),
		DescriptionPreview: truncateRunes(StripMarkup(vn.Description), 220),
		CoverURL:           coverURL,
	}
}

var vndbTagTranslations = map[string]string{
	"ADV":                       "文字冒险",
	"High School":               "高中",
	"University":                "大学",
	"Drama":                     "剧情",
	"Romance":                   "恋爱",
	"Comedy":                    "喜剧",
	"Slice of Life":             "日常",
	"Nakige":                    "泣系",
	"Utsuge":                    "郁系",
	"Pure Love Story":           "纯爱",
	"Mystery":                   "悬疑",
	"Suspense":                  "悬念",
	"Supernatural":              "超自然",
	"Fantasy":                   "幻想",
	"Action":                    "动作",
	"Multiple Endings":          "多结局",
	"Male Protagonist":          "男主角",
	"Female Protagonist":        "女主角",
	"School Festival":           "学园祭",
	"Musical Environment":       "音乐",
	"Musician Heroine":          "音乐人女主",
	"Insert Songs":              "插入歌",
	"The Holiday Season":        "节日季",
	"Other Perspectives":        "多视角",
	"Childhood Friend Heroine":  "青梅竹马",
	"Student Council":           "学生会",
	"Club Activities":           "社团活动",
	"Countryside":               "乡村",
	"Urban":                     "都市",
	"Winter":                    "冬季",
	"Summer":                    "夏季",
}

// PickVNDBTags selects spoiler-free, non-ero, well-rated tags translated to Chinese.
func PickVNDBTags(vn VNDBVisualNovel) []string {
	var eligible []VNDBTag
	for _, tag := range vn.Tags {
		if tag.Spoiler == 0 && tag.Category != "ero" && tag.Rating >= 1.7 && CleanText(tag.Name) != "" {
			eligible = append(eligible, tag)
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		return eligible[i].Rating > eligible[j].Rating
	})
	var out []string
	seen := make(map[string]struct{})
	for _, tag := range eligible {
		name := tag.Name
		if zh, ok := vndbTagTranslations[name]; ok {
			name = zh
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

// ToVNDBPatch hydrates a VNDBVisualNovel into a MetadataRebind GamePatch.
func ToVNDBPatch(
	ctx context.Context,
	game domain.Game,
	vn VNDBVisualNovel,
	confidence float64,
	settings domain.ProviderSettings,
	translator *Translator,
	forceTranslation bool,
	now time.Time,
) domain.GamePatch {
	origTitle, locTitles, aliases := ExtractVNDBTitleFields(vn)
	title := PickPreferredVNDBTitle(vn)

	devs := make([]string, 0, len(vn.Developers))
	for _, d := range vn.Developers {
		if name := CleanText(d.Name); name != "" {
			devs = append(devs, name)
		}
	}
	dev := strings.Join(devs, ", ")
	release := CleanText(vn.Released)

	descOrig := StripMarkup(vn.Description)
	descHash := HashDescription(descOrig)

	var transOut TranslationOutcome
	if !domain.CanProviderServe(settings, "vndb", domain.CapabilityTranslation) {
		transOut = TranslationOutcome{
			Text:          descOrig,
			Original:      descOrig,
			DescriptionZh: game.DescriptionZh,
			SourceHash:    descHash,
			Status:        domain.TranslationEmpty,
			UpdatedAt:     now.UTC().Format(time.RFC3339),
		}
	} else if !forceTranslation && game.DescriptionSourceHash == descHash && game.DescriptionZh != "" {
		transOut = TranslationOutcome{
			Text:          game.DescriptionZh,
			Original:      descOrig,
			DescriptionZh: game.DescriptionZh,
			SourceHash:    descHash,
			Status:        domain.TranslationSuccess,
			UpdatedAt:     now.UTC().Format(time.RFC3339),
		}
	} else if translator != nil {
		transOut = translator.TranslateDescription(ctx, settings, "vndb", descOrig, game.DescriptionZh, forceTranslation)
	} else {
		transOut = TranslationOutcome{
			Text:          descOrig,
			Original:      descOrig,
			DescriptionZh: game.DescriptionZh,
			SourceHash:    descHash,
			Status:        domain.TranslationFailed,
			UpdatedAt:     now.UTC().Format(time.RFC3339),
		}
	}

	displayDesc := transOut.DescriptionZh
	if displayDesc == "" || transOut.Status == domain.TranslationEmpty || transOut.Status == domain.TranslationFailed {
		if transOut.Status == domain.TranslationFailed && game.DescriptionZh != "" {
			displayDesc = game.DescriptionZh
		} else {
			displayDesc = descOrig
		}
	}

	src := "vndb"
	srcID := vn.ID
	conf := confidence
	tags := PickVNDBTags(vn)
	updatedAt := now.UTC().Format(time.RFC3339)

	patch := domain.GamePatch{
		Mode:                  domain.PatchModeMetadataRebind,
		Title:                 strPtrIfNonEmpty(title),
		OriginalTitle:         strPtrIfNonEmpty(origTitle),
		LocalizedTitles:       locTitles,
		Developer:             strPtrIfNonEmpty(dev),
		ReleaseDate:           strPtrIfNonEmpty(release),
		Description:           &displayDesc,
		DescriptionOriginal:   &descOrig,
		DescriptionZh:         &transOut.DescriptionZh,
		TranslationStatus:     &transOut.Status,
		TranslationUpdatedAt:  &transOut.UpdatedAt,
		DescriptionSourceHash: &descHash,
		MetadataSource:        &src,
		MetadataSourceID:      &srcID,
		MetadataConfidence:    &conf,
		UpdatedAt:             &updatedAt,
	}
	if len(aliases) > 0 {
		patch.TitleAliases = &aliases
	}
	if len(tags) > 0 {
		patch.Tags = &tags
	}
	if domain.CanProviderServe(settings, "vndb", domain.CapabilityImage) && vn.Image != nil && CleanText(vn.Image.URL) != "" {
		img := CleanText(vn.Image.URL)
		if game.CoverPath == "" {
			patch.CoverPath = &img
		}
		if game.BackgroundPath == "" {
			patch.BackgroundPath = &img
		}
	}
	return patch
}

func truncateRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

func strPtrIfNonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	cp := s
	return &cp
}
