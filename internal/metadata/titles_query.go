package metadata

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"gal-launcher-v2/internal/domain"
)

var (
	reSubtitleSep   = regexp.MustCompile(`\s+[-–—]|[:：]|[~～]|「|／|\s+/\s+`)
	reTrailingPunct = regexp.MustCompile(`^[\s\-–—~～:：「」/／]+|[\s\-–—~～:：「」/／]+$`)
)

type aliasExpansionRule struct {
	re     *regexp.Regexp
	values []string
}

var aliasExpansionRules = []aliasExpansionRule{
	{regexp.MustCompile(`(?i)sakuranotoki|sakura\s*no\s*toki|sakura\s*toki`), []string{"Sakura no Toki", "サクラノ刻", "樱之刻", "櫻之刻"}},
	{regexp.MustCompile(`(?i)hokejyo|hokejo|hokenshitsu|joshu`), []string{"Hokenshitsu no Sensei to Shabondama Chuudoku no Joshu", "保健室のセンセーとシャボン玉中毒の助手", "保健室的老师与肥皂泡中毒的助手"}},
	{regexp.MustCompile(`(?i)hungry\s+lamb|the\s+hungry\s+lamb`), []string{"饿殍", "明末千里行", "Hungry Lamb"}},
	{regexp.MustCompile(`(?i)tenshi\s+sz|tenshi|angelic\s+chaos`), []string{"天使骚骚", "天使☆騒々", "Tenshi Souzou", "Angel Chaos"}},
	{regexp.MustCompile(`(?i)nine\s+yukiiro|9\s+nine|yukiiro`), []string{"9-nine", "雪色雪花雪余痕"}},
	{regexp.MustCompile(`(?i)dracu`), []string{"DRACU-RIOT", "德拉库里奥特"}},
	{regexp.MustCompile(`(?i)hamidashi|creative`), []string{"常轨脱离Creative", "ハミダシクリエイティブ"}},
	{regexp.MustCompile(`(?i)otome\s*domain`), []string{"少女领域", "オトメドメイン"}},
	{regexp.MustCompile(`(?i)haison`), []string{"废村少女", "廃村少女"}},
	{regexp.MustCompile(`(?i)limelight`), []string{"聚光灯下的青柠恋曲", "ライムライト"}},
	{regexp.MustCompile(`(?i)nekonin|neko\s*nin`), []string{"猫忍之心", "NEKO-NIN"}},
	{regexp.MustCompile(`(?i)amakano2plus|amakano2\s*plus`), []string{"甜蜜女友2+", "アマカノ2+"}},
	{regexp.MustCompile(`(?i)amakano3`), []string{"甜蜜女友3", "アマカノ3"}},
	{regexp.MustCompile(`(?i)amakano2pe|amakanop[e]?|amakano2`), []string{"甜蜜女友2", "アマカノ2"}},
	{regexp.MustCompile(`(?i)anemoi`), []string{"anemoi"}},
	{regexp.MustCompile(`(?i)\bwa\s*2\b|white\s*album\s*2|white\s*album2|bum2`), []string{"WHITE ALBUM2", "白色相簿2", "白色相簿 2"}},
	{regexp.MustCompile(`(?i)tsukiniyori|tsuki\s*ni\s*yori|otome\s*no\s*sahou|近月|キンゲツ|つきに?より|tukiniyori`), []string{"Tsuki ni Yori Sou Otome no Sahou", "Tsuki ni Yorisou Otome no Sahou", "月に寄りそう乙女の作法", "近月少女的礼仪", "近月少女"}},
}

// ExpandSearchAlias appends known cross-language aliases for search recall.
func ExpandSearchAlias(query string) []string {
	out := []string{query}
	for _, rule := range aliasExpansionRules {
		if rule.re.MatchString(query) {
			out = append(out, rule.values...)
		}
	}
	return out
}

// CollectTitleVariants collects distinct non-empty titles from a Game, falling
// back to filesystem names only when no explicit title exists.
func CollectTitleVariants(game domain.Game) []string {
	var raw []string
	if t := CleanText(game.Title); t != "" {
		raw = append(raw, t)
	}
	if t := CleanText(game.OriginalTitle); t != "" {
		raw = append(raw, t)
	}
	if game.LocalizedTitles != nil {
		for _, t := range []string{game.LocalizedTitles.Zh, game.LocalizedTitles.Ja, game.LocalizedTitles.En} {
			if c := CleanText(t); c != "" {
				raw = append(raw, c)
			}
		}
	}
	for _, alias := range game.TitleAliases {
		if c := CleanText(alias.Title); c != "" {
			raw = append(raw, c)
		}
	}
	hasUsable := false
	for _, v := range raw {
		if !IsGenericSearchText(v) {
			hasUsable = true
			break
		}
	}
	if !hasUsable {
		var fallback []string
		if cleaned := filepath.Clean(CleanText(game.InstallPath)); cleaned != "" && cleaned != "." && filepath.Dir(cleaned) != cleaned {
			if base := CleanText(filepath.Base(cleaned)); base != "" && base != "." && base != string(filepath.Separator) {
				fallback = append(fallback, base)
			}
		}
		if exe := CleanText(game.ExecutablePath); exe != "" {
			base := filepath.Base(exe)
			ext := filepath.Ext(base)
			stem := CleanText(strings.TrimSuffix(base, ext))
			if stem != "" {
				fallback = append(fallback, stem)
			}
		}
		if len(raw) == 0 {
			raw = fallback
		} else {
			raw = append(fallback, raw...)
		}
	}
	return dedupeStrings(raw)
}

// TitleQueriesFor builds normalized/expanded search queries for a Game.
func TitleQueriesFor(game domain.Game) []string {
	variants := CollectTitleVariants(game)
	var out []string
	for i, v := range variants {
		if i < 2 {
			for _, q := range ExpandSearchAlias(v) {
				if !IsGenericSearchText(q) {
					out = append(out, q)
				}
			}
		} else {
			if normQ := NormalizeSearchText(v); !IsGenericSearchText(normQ) {
				out = append(out, normQ)
			}
		}
	}
	out = dedupeStrings(out)
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

// stripTitleSubtitle extracts the main title before a subtitle separator when
// the resulting prefix is long enough to be meaningful on its own.
func stripTitleSubtitle(raw string) string {
	loc := reSubtitleSep.FindStringIndex(raw)
	if loc == nil {
		return ""
	}
	mainPart := strings.TrimSpace(reTrailingPunct.ReplaceAllString(raw[:loc[0]], ""))
	if mainPart == "" {
		return ""
	}
	runes := []rune(mainPart)
	hasCJK := false
	for _, r := range runes {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			hasCJK = true
			break
		}
	}
	if hasCJK && len(runes) >= 2 {
		return mainPart
	}
	if len(runes) >= 4 {
		return mainPart
	}
	return ""
}

// RawTitleQueriesFor builds raw + normalized search queries for a Game.
func RawTitleQueriesFor(game domain.Game) []string {
	variants := CollectTitleVariants(game)
	var out []string
	for i, v := range variants {
		raw := reLaunchExt.ReplaceAllString(CleanText(v), "")
		if i < 2 {
			for _, q := range ExpandSearchAlias(raw) {
				if !IsGenericSearchText(q) {
					out = append(out, q)
				}
				if nq := NormalizeSearchText(q); !IsGenericSearchText(nq) {
					out = append(out, nq)
				}
			}
		} else {
			if nq := NormalizeSearchText(raw); !IsGenericSearchText(nq) {
				out = append(out, nq)
			}
		}
	}
	// Append subtitle-stripped base titles as secondary recall queries (after full titles).
	for i, v := range variants {
		if i >= 2 {
			break
		}
		raw := reLaunchExt.ReplaceAllString(CleanText(v), "")
		if mainPart := stripTitleSubtitle(raw); mainPart != "" {
			if !IsGenericSearchText(mainPart) || isValidShortCJKQuery(mainPart) {
				out = append(out, mainPart)
			}
			for _, q := range ExpandSearchAlias(mainPart) {
				if !IsGenericSearchText(q) {
					out = append(out, q)
				}
			}
		}
	}
	out = dedupeStrings(out)
	if len(out) > 16 {
		out = out[:16]
	}
	return out
}

func isValidShortCJKQuery(s string) bool {
	norm := NormalizeSearchText(s)
	runes := []rune(norm)
	if len(runes) != 2 {
		return false
	}
	if _, bad := normalizedGenericSearchTerms[norm]; bad {
		return false
	}
	for _, r := range runes {
		if !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) {
			return false
		}
	}
	return true
}

// ExtractVNDBTitleFields extracts originalTitle, explicit localizedTitles (never
// guessing Chinese vs Japanese from Hanzi), and language-tagged titleAliases.
func ExtractVNDBTitleFields(vn VNDBVisualNovel) (string, *domain.LocalizedTitles, []domain.TitleAlias) {
	loc := &domain.LocalizedTitles{}
	hasLoc := false

	for _, t := range vn.Titles {
		val := CleanText(t.Title)
		if val == "" {
			continue
		}
		switch t.Lang {
		case "zh-Hans", "zh-Hant":
			if loc.Zh == "" {
				loc.Zh = val
				hasLoc = true
			}
		case "ja":
			if loc.Ja == "" {
				loc.Ja = val
				hasLoc = true
			}
		case "en":
			if loc.En == "" {
				loc.En = val
				hasLoc = true
			}
		}
	}
	if !hasLoc {
		loc = nil
	}

	originalTitle := ""
	for _, t := range vn.Titles {
		if t.Main && CleanText(t.Title) != "" {
			originalTitle = CleanText(t.Title)
			break
		}
	}
	if originalTitle == "" {
		originalTitle = CleanText(vn.AltTitle)
	}
	if originalTitle == "" {
		originalTitle = CleanText(vn.Title)
	}

	seen := make(map[string]struct{})
	var aliases []domain.TitleAlias
	addAlias := func(title, lang string) {
		clean := CleanText(title)
		if clean == "" {
			return
		}
		key := clean + "\x00" + lang
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		aliases = append(aliases, domain.TitleAlias{Title: clean, Language: lang})
	}

	addAlias(vn.Title, "")
	addAlias(vn.AltTitle, "")
	for _, t := range vn.Titles {
		addAlias(t.Title, CleanText(t.Lang))
		if latin := CleanText(t.Latin); latin != "" {
			lang := ""
			if t.Lang != "" {
				lang = t.Lang + "-Latn"
			}
			addAlias(latin, lang)
		}
	}

	return originalTitle, loc, aliases
}

// PickPreferredVNDBTitle selects zh-Hans > zh-Hant > main > vn.Title.
func PickPreferredVNDBTitle(vn VNDBVisualNovel) string {
	for _, lang := range []string{"zh-Hans", "zh-Hant"} {
		for _, t := range vn.Titles {
			if t.Lang == lang && CleanText(t.Title) != "" {
				return CleanText(t.Title)
			}
		}
	}
	for _, t := range vn.Titles {
		if t.Main && CleanText(t.Title) != "" {
			return CleanText(t.Title)
		}
	}
	return CleanText(vn.Title)
}

func dedupeStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
