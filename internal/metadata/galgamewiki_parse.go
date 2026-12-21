package metadata

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gal-launcher-v2/internal/domain"
)

var (
	reWikiRow       = regexp.MustCompile(`(?is)<tr\b[^>]*>(.*?)</tr>`)
	reWikiCell      = regexp.MustCompile(`(?is)<t[dh]\b[^>]*>(.*?)</t[dh]>`)
	reWikiP         = regexp.MustCompile(`(?is)<p\b[^>]*>(.*?)</p>`)
	reWikiDate      = regexp.MustCompile(`((?:19|20)\d{2})\s*[年/.\-]\s*(\d{1,2})\s*[月/.\-]\s*(\d{1,2})`)
	reWikiPrefixTag = regexp.MustCompile(`^【[^】]{1,80}】\s*`)
	reWikiBilingual = regexp.MustCompile(`^([^（(]+)[（(]([^）)]+)[）)]$`)
)

func hasKana(s string) bool {
	for _, r := range s {
		if r >= 0x3041 && r <= 0x30FF {
			return true
		}
	}
	return false
}

func isCJKOrKana(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r)
}

func splitWikiTitle(value string) (title, alternate string, aliases []string) {
	clean := reWikiPrefixTag.ReplaceAllString(StripHTML(value), "")
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return "", "", nil
	}

	runes := []rune(clean)
	var segments []string
	start := 0
	for i := 0; i < len(runes); i++ {
		if runes[i] != '/' && runes[i] != '／' {
			continue
		}
		if i > 0 && i+1 < len(runes) && unicode.IsSpace(runes[i-1]) && unicode.IsSpace(runes[i+1]) {
			segments = append(segments, strings.TrimSpace(string(runes[start:i])))
			start = i + 1
			continue
		}
		prevCJK := i > 0 && isCJKOrKana(runes[i-1])
		nextCJK := i+1 < len(runes) && isCJKOrKana(runes[i+1])
		if prevCJK || nextCJK {
			segments = append(segments, strings.TrimSpace(string(runes[start:i])))
			start = i + 1
		}
	}
	segments = append(segments, strings.TrimSpace(string(runes[start:])))

	for _, part := range segments {
		if part == "" {
			continue
		}
		if m := reWikiBilingual.FindStringSubmatch(part); len(m) == 3 && !hasKana(m[1]) && hasKana(m[2]) {
			aliases = append(aliases, strings.TrimSpace(m[1]), strings.TrimSpace(m[2]))
		} else {
			aliases = append(aliases, part)
		}
	}
	if len(aliases) > 0 {
		title = aliases[0]
	} else {
		title = clean
	}
	if len(aliases) > 1 {
		alternate = aliases[1]
	}
	return title, alternate, aliases
}

func wikiTitleScore(query string, values []string) float64 {
	left := CompactTitle(query)
	if left == "" {
		return 0
	}
	qEd := EditionSignature(query)
	best := 0.0
	for _, val := range values {
		right := CompactTitle(val)
		if right == "" {
			continue
		}
		vEd := EditionSignature(val)
		if !isEditionCompatible(qEd, vEd) {
			continue
		}
		compact := 0.0
		if left == right {
			compact = 1
		} else if strings.Contains(left, right) || strings.Contains(right, left) {
			compact = 0.86
		}
		compact = applySeriesEditionScoreCap(compact, qEd, vEd)
		if compact > best {
			best = compact
		}
		if sim := Similarity(query, val); sim > best {
			best = sim
		}
	}
	return best
}

func normalizeWikiDate(val string) string {
	m := reWikiDate.FindStringSubmatch(val)
	if len(m) != 4 {
		return ""
	}
	month, _ := strconv.Atoi(m[2])
	day, _ := strconv.Atoi(m[3])
	return fmt.Sprintf("%s-%02d-%02d", m[1], month, day)
}

func wikiTableFields(contentHTML string) map[string]string {
	fields := make(map[string]string)
	for _, row := range reWikiRow.FindAllStringSubmatch(contentHTML, -1) {
		cells := reWikiCell.FindAllStringSubmatch(row[1], -1)
		if len(cells) >= 2 {
			k := strings.TrimRight(strings.TrimSpace(StripHTML(cells[0][1])), "：:")
			v := strings.TrimSpace(StripHTML(cells[1][1]))
			if k != "" && v != "" {
				fields[k] = v
			}
		}
	}
	return fields
}

func firstMapField(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := m[k]; v != "" {
			return v
		}
	}
	return ""
}

// NormalizeGalgameWikiDetail converts a raw API response into a safe GalgameWikiDetail.
func NormalizeGalgameWikiDetail(raw GalgameWikiRawDetail) GalgameWikiDetail {
	fields := wikiTableFields(raw.ContentHTML)
	title, alt, aliases := splitWikiTitle(raw.Title)
	orig := firstMapField(fields, "原始名称", "原版名称", "日文原名", "原名")
	if orig == "" {
		orig = alt
	}
	if orig == "" {
		orig = title
	}

	var paragraphs []string
	for _, m := range reWikiP.FindAllStringSubmatch(raw.ContentHTML, -1) {
		txt := StripHTML(m[1])
		if len([]rune(txt)) >= 12 {
			paragraphs = append(paragraphs, txt)
		}
	}
	desc := strings.TrimSpace(strings.Join(paragraphs, "\n\n"))
	if desc == "" {
		desc = strings.TrimSpace(StripHTML(raw.Excerpt))
	}

	cover := ""
	if strings.HasPrefix(strings.ToLower(raw.CoverURL), "https://") {
		cover = raw.CoverURL
	}
	permalink := ""
	if strings.HasPrefix(strings.ToLower(raw.Permalink), "https://") {
		permalink = raw.Permalink
	}

	var cats []string
	for _, c := range raw.Categories {
		if clean := StripHTML(c); clean != "" {
			cats = append(cats, clean)
		}
	}
	var tags []string
	for _, t := range raw.Tags {
		if clean := StripHTML(t); clean != "" {
			tags = append(tags, clean)
			if len(tags) >= 8 {
				break
			}
		}
	}

	idStr := ""
	if raw.PostID > 0 {
		idStr = strconv.Itoa(raw.PostID)
	}

	return GalgameWikiDetail{
		ID:            idStr,
		Title:         title,
		OriginalTitle: orig,
		TitleAliases:  aliases,
		Developer:     firstMapField(fields, "开发商", "制作公司", "制作会社", "游戏品牌", "品牌"),
		ReleaseDate:   normalizeWikiDate(firstMapField(fields, "发行日期", "发售日期", "初版发行日期")),
		Description:   desc,
		CoverURL:      cover,
		Permalink:     permalink,
		Categories:    cats,
		Tags:          tags,
	}
}

func isWikiGameDetail(item GalgameWikiDetail) bool {
	for _, c := range item.Categories {
		if c == "游戏" {
			return true
		}
	}
	return false
}

// ToGalgameWikiCandidate maps a GalgameWikiDetail to a MetadataCandidate.
func ToGalgameWikiCandidate(query string, item GalgameWikiDetail, includeImage bool) domain.MetadataCandidate {
	values := make([]string, 0, 2+len(item.TitleAliases))
	if item.Title != "" {
		values = append(values, item.Title)
	}
	if item.OriginalTitle != "" {
		values = append(values, item.OriginalTitle)
	}
	values = append(values, item.TitleAliases...)
	conf := wikiTitleScore(query, values)
	cover := ""
	if includeImage {
		cover = item.CoverURL
	}
	return domain.MetadataCandidate{
		Source:             "galgamewiki",
		ProviderID:         "community",
		SourceID:           item.ID,
		Confidence:         conf,
		MatchedQuery:       query,
		Title:              item.Title,
		OriginalTitle:      item.OriginalTitle,
		Developer:          item.Developer,
		ReleaseDate:        item.ReleaseDate,
		DescriptionPreview: truncateRunes(item.Description, 220),
		CoverURL:           cover,
	}
}

// ToGalgameWikiPatch converts a GalgameWikiDetail into a MetadataRebind GamePatch.
func ToGalgameWikiPatch(game domain.Game, item GalgameWikiDetail, confidence float64, settings domain.ProviderSettings, now time.Time) domain.GamePatch {
	desc := item.Description
	descHash := HashDescription(desc)
	status := domain.TranslationEmpty
	if desc != "" {
		status = domain.TranslationAlreadyZh
	}
	updatedAt := now.UTC().Format(time.RFC3339)
	src := "galgamewiki"
	srcID := item.ID
	conf := confidence

	aliases := make([]domain.TitleAlias, 0, len(item.TitleAliases))
	for _, a := range item.TitleAliases {
		if a != "" {
			aliases = append(aliases, domain.TitleAlias{Title: a})
		}
	}

	patch := domain.GamePatch{
		Mode:                  domain.PatchModeMetadataRebind,
		Title:                 strPtrIfNonEmpty(item.Title),
		OriginalTitle:         strPtrIfNonEmpty(item.OriginalTitle),
		Developer:             strPtrIfNonEmpty(item.Developer),
		ReleaseDate:           strPtrIfNonEmpty(item.ReleaseDate),
		Description:           &desc,
		DescriptionOriginal:   &desc,
		DescriptionZh:         &desc,
		TranslationStatus:     &status,
		TranslationUpdatedAt:  &updatedAt,
		DescriptionSourceHash: &descHash,
		MetadataSource:        &src,
		MetadataSourceID:      &srcID,
		MetadataConfidence:    &conf,
		UpdatedAt:             &updatedAt,
	}
	if len(aliases) > 0 {
		patch.TitleAliases = &aliases
	}
	if len(item.Tags) > 0 {
		tags := append([]string(nil), item.Tags...)
		patch.Tags = &tags
	}
	if domain.CanProviderServe(settings, "community", domain.CapabilityImage) && item.CoverURL != "" && game.CoverPath == "" {
		cover := item.CoverURL
		patch.CoverPath = &cover
	}
	return patch
}
