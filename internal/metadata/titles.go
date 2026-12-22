package metadata

import (
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var (
	reBBCodeURL   = regexp.MustCompile(`(?i)\[url=[^\]]+\]|\[/url\]`)
	reBBCodeTag   = regexp.MustCompile(`(?i)\[/?(?:spoiler|quote|i|b|u)\]`)
	reHTMLTag     = regexp.MustCompile(`<[^>]+>`)
	reHTMLBreak   = regexp.MustCompile(`(?i)<br\s*/?\s*>`)
	reHTMLBlock   = regexp.MustCompile(`(?i)</(?:p|div|li|tr|h[1-6])\s*>`)
	reHTMLScript  = regexp.MustCompile(`(?is)<(script|style)\b[^>]*>.*?</(?:script|style)>`)
	reHTMLComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	reMultiSpace  = regexp.MustCompile(`[\t\r ]+`)
	reMultiNewln  = regexp.MustCompile(` *\n+ *`)
	reLaunchExt   = regexp.MustCompile(`(?i)\.(exe|bat|cmd|lnk)$`)
	reVerPhrase   = regexp.MustCompile(`(?i)\b(?:version|ver)\s*\d+(?:\.\d+)*\b`)
	reReleaseMark = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:chs|cn|zh|utf8|patch|translation|crack|uncensor|ai|gemini|claude|deepseek|v\d+(?:\.\d+)*)(?:$|[^\p{L}\p{N}])`)
	reBrackets    = regexp.MustCompile(`[【】\[\]（）()]`)
	reEditionTok  = regexp.MustCompile(`\d+(?:\.\d+)*|\+`)
	reDigitsTok   = regexp.MustCompile(`^\d+$`)
)

// kanjiVariantReplacer folds common Simplified Chinese, Traditional Chinese, and
// Japanese Shinjitai/Kyujitai character variants into one canonical form.
var kanjiVariantReplacer = strings.NewReplacer(
	"姬", "姫",
	"樱", "桜", "櫻", "桜",
	"恋", "恋", "戀", "恋",
	"剑", "剣", "劍", "剣",
	"龙", "竜", "龍", "竜",
	"学", "学", "學", "学",
	"园", "园", "園", "园",
	"国", "国", "國", "国",
	"恶", "悪", "惡", "悪",
	"书", "書", "書", "書",
	"图", "図", "圖", "図",
	"云", "雲", "雲", "雲",
	"梦", "夢", "夢", "夢",
	"时", "時", "時", "時",
	"爱", "愛", "愛", "愛",
	"华", "華", "華", "華",
	"战", "戦", "戰", "戦",
	"气", "気", "氣", "気",
	"绘", "絵", "繪", "絵",
	"声", "声", "聲", "声",
	"岁", "歳", "歲", "歳",
	"万", "万", "萬", "万",
	"双", "双", "雙", "双",
	"无", "無", "無", "無",
	"红", "紅", "紅", "紅",
	"绿", "緑", "綠", "緑",
	"蓝", "藍", "藍", "藍",
	"银", "銀", "銀", "銀",
	"铁", "鉄", "鐵", "鉄",
	"灵", "霊", "靈", "霊",
	"宝", "宝", "寶", "宝",
	"馆", "館", "館", "館",
	"会", "会", "會", "会",
	"号", "号", "號", "号",
	"线", "線", "線", "線",
	"绝", "絶", "絕", "絶",
	"对", "対", "對", "対",
	"乱", "乱", "亂", "乱",
	"归", "帰", "歸", "帰",
	"转", "転", "轉", "転",
	"轮", "輪", "輪", "輪",
	"忆", "憶", "憶", "憶",
	"觉", "覚", "覺", "覚",
	"见", "見", "見", "見",
	"观", "観", "觀", "観",
	"听", "聴", "聽", "聴",
	"话", "話", "話", "話",
	"说", "説", "說", "説",
	"读", "読", "讀", "読",
	"写", "写", "寫", "写",
	"画", "画", "畫", "画",
	"颜", "顔", "顏", "顔",
	"头", "頭", "頭", "頭",
	"发", "発", "發", "発",
	"体", "体", "體", "体",
	"点", "点", "點", "点",
	"边", "辺", "邊", "辺",
	"门", "門", "門", "門",
	"关", "関", "關", "関",
	"开", "開", "開", "開",
	"闭", "閉", "閉", "閉",
	"动", "動", "動", "動",
	"静", "静", "靜", "静",
	"昼", "昼", "晝", "昼",
	"实", "実", "實", "実",
	"传", "伝", "傳", "伝",
	"乐", "楽", "樂", "楽",
	"东", "東", "東", "東",
	"亚", "亜", "亞", "亜",
	"圣", "聖", "聖", "聖",
	"兽", "獣", "獸", "獣",
	"风", "風", "風", "風",
	"岛", "島", "島", "島",
	"飞", "飛", "飛", "飛",
	"响", "響", "響", "響",
	"诗", "詩", "詩", "詩",
	"语", "語", "語", "語",
	"记", "記", "記", "記",
	"录", "録", "錄", "録",
	"编", "編", "編", "編",
	"续", "続", "續", "続",
	"终", "終", "終", "終",
	"旧", "旧", "舊", "旧",
	"长", "長", "長", "長",
	"苍", "蒼", "蒼", "蒼",
	"团", "団", "團", "団",
	"错", "錯", "錯", "錯",
	"杂", "雑", "雜", "雑",
	"难", "難", "難", "難",
	"离", "離", "離", "離",
	"问", "問", "問", "問",
	"题", "題", "題", "題",
	"决", "決", "決", "決",
	"变", "変", "變", "変",
	"间", "間", "間", "間",
	"丝", "糸", "絲", "糸",
	"纸", "紙", "紙", "紙",
	"黑", "黒", "黒", "黒",
	"步", "歩", "歩", "歩",
	"真", "真", "眞", "真",
	"与", "与", "與", "与",
	"为", "為", "為", "為",
	"仪", "儀", "儀", "儀",
	"礼", "礼", "禮", "礼",
	"伪", "偽", "偽", "偽",
	"侦", "偵", "偵", "偵",
	"优", "優", "優", "優",
	"伤", "傷", "傷", "傷",
	"纯", "純", "純", "純",
	"绯", "緋", "緋", "緋",
	"骑", "騎", "騎", "騎",
	"师", "師", "師", "師",
	"历", "歴", "曆", "歴", "歷", "歴",
	"纪", "紀", "紀", "紀",
	"约", "約", "約", "約",
	"结", "結", "結", "結",
	"缘", "縁", "緣", "縁",
	"阳", "陽", "陽", "陽",
	"阴", "陰", "陰", "陰",
	"际", "際", "際", "際",
	"阶", "階", "階", "階",
	"隐", "隠", "隱", "隠",
	"险", "険", "險", "険",
	"随", "随", "隨", "随",
	"雾", "霧", "霧", "霧",
	"饲", "飼", "飼", "飼",
	"马", "馬", "馬", "馬",
	"驱", "駆", "驅", "駆",
	"骏", "駿", "駿", "駿",
	"鱼", "魚", "魚", "魚",
	"鸟", "鳥", "鳥", "鳥",
	"鸣", "鳴", "鳴", "鳴",
	"凤", "鳳", "鳳", "鳳",
	"鹰", "鷹", "鷹", "鷹",
	"丽", "麗", "麗", "麗",
	"黄", "黄", "黃", "黄",
	"默", "黙", "默", "黙",
	"齐", "斉", "齊", "斉",
	"龄", "齢", "齡", "齢",
	"论", "論", "論", "論",
	"装", "装", "裝", "装",
	"书", "書", "書", "書",
	"现", "現", "現", "現",
	"遗", "遺", "遺", "遺",
	"织", "織", "織", "織",
	"穗", "穂", "穗", "穂",
	"恋", "恋", "戀", "恋",
)

func foldLatinDiacritics(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.In(r, unicode.Latin) {
			for _, dr := range norm.NFD.String(string(r)) {
				if !unicode.Is(unicode.Mn, dr) {
					b.WriteRune(dr)
				}
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// CleanText trims surrounding whitespace.
func CleanText(value string) string {
	return strings.TrimSpace(value)
}

// StripMarkup removes VNDB BBCode tags and normalizes carriage returns.
func StripMarkup(text string) string {
	s := CleanText(text)
	s = reBBCodeURL.ReplaceAllString(s, "")
	s = reBBCodeTag.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r", "")
	return strings.TrimSpace(s)
}

// StripHTML strips scripts, styles, comments, and HTML tags into clean text.
func StripHTML(value string) string {
	s := reHTMLScript.ReplaceAllString(value, " ")
	s = reHTMLComment.ReplaceAllString(s, " ")
	s = reHTMLBreak.ReplaceAllString(s, "\n")
	s = reHTMLBlock.ReplaceAllString(s, "\n")
	s = reHTMLTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = reMultiSpace.ReplaceAllString(s, " ")
	s = reMultiNewln.ReplaceAllString(s, "\n")
	return strings.TrimSpace(s)
}

// NormalizeSearchText normalizes a game title for search and matching without
// discarding embedded words or edition numbers.
func NormalizeSearchText(value string) string {
	s := norm.NFKC.String(CleanText(value))
	s = foldLatinDiacritics(s)
	s = kanjiVariantReplacer.Replace(s)
	s = reLaunchExt.ReplaceAllString(s, "")
	for i := 0; i < 2; i++ {
		s = reReleaseMark.ReplaceAllStringFunc(s, func(match string) string {
			runes := []rune(match)
			if len(runes) > 0 && !unicode.IsLetter(runes[0]) && !unicode.IsDigit(runes[0]) {
				return string(runes[0]) + " "
			}
			return " "
		})
	}
	s = reVerPhrase.ReplaceAllString(s, " ")
	s = reBrackets.ReplaceAllString(s, " ")

	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// CompactTitle folds a title to lowercase NFKC letters, digits, and '+'.
func CompactTitle(value string) string {
	s := strings.ToLower(norm.NFKC.String(CleanText(value)))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// EditionSignature extracts edition/sequel numbers and '+' tokens after NFKC.
func EditionSignature(value string) string {
	nfkc := norm.NFKC.String(value)
	return strings.Join(reEditionTok.FindAllString(nfkc, -1), ",")
}

var genericSearchTerms = map[string]struct{}{
	"galgame": {}, "game": {}, "games": {}, "visual novel": {}, "visual novels": {},
	"新建文件夹": {}, "汉化": {}, "汉化补丁": {}, "补丁": {}, "patch": {}, "crack": {},
	"setup": {}, "start": {}, "launcher": {}, "launch": {}, "boot": {}, "config": {},
	"update": {}, "siglusengine": {}, "siglusengine chs": {}, "siglusengine cn": {}, "data": {},
	"游戏": {}, "启动": {}, "起動": {}, "啟動": {}, "安装": {}, "设置": {}, "设定": {}, "設定": {}, "配置": {}, "本体": {},
	"更新": {}, "升级": {}, "说明": {}, "攻略": {}, "存档": {}, "工具": {},
}

var normalizedGenericSearchTerms map[string]struct{}

func init() {
	normalizedGenericSearchTerms = make(map[string]struct{}, len(genericSearchTerms))
	for term := range genericSearchTerms {
		if norm := NormalizeSearchText(term); norm != "" {
			normalizedGenericSearchTerms[norm] = struct{}{}
		}
	}
}

// IsGenericSearchText reports whether value is too generic or short to search.
// Valid 2-character CJK titles (e.g., "月姬", "沙耶") are allowed while generic
// 2-character utility words (e.g., "游戏", "启动", "补丁") are rejected.
func IsGenericSearchText(value string) bool {
	text := NormalizeSearchText(value)
	if text == "" {
		return true
	}
	if _, ok := normalizedGenericSearchTerms[text]; ok {
		return true
	}
	if len([]rune(text)) < 3 {
		return !isValidShortCJKQuery(text)
	}
	return false
}

const (
	// seriesEditionMatchCap keeps an unnumbered series query (e.g. "NEKOPARA")
	// below AutoApplyConfidence (0.85) when matching a numbered installment
	// (e.g. "NEKOPARA Vol. 1"), while leaving >= ClearLeadMargin (0.12) below
	// an exact 1.0 unnumbered title match.
	seriesEditionMatchCap = 0.82
)

// isEditionCompatible reports whether query edition signature queryEd can
// match candidate edition signature candEd:
//   - identical signatures always match;
//   - an empty queryEd allows generic series matching against numbered titles;
//   - a strict comma-token prefix (e.g. "9" vs "9,1" for "9-nine-") allows
//     series expansion matching;
//   - conflicting or missing required query editions are rejected.
func isEditionCompatible(queryEd, candEd string) bool {
	if queryEd == candEd || queryEd == "" {
		return true
	}
	return strings.HasPrefix(candEd, queryEd+",")
}

func applySeriesEditionScoreCap(score float64, queryEd, candEd string) float64 {
	if queryEd != candEd && score > seriesEditionMatchCap {
		return seriesEditionMatchCap
	}
	return score
}

// Similarity computes a [0, 1] title match score preserving sequel/edition numbers.
func Similarity(a, b string) float64 {
	left := NormalizeSearchText(a)
	right := NormalizeSearchText(b)
	if left == "" || right == "" {
		return 0
	}
	edA := EditionSignature(a)
	edB := EditionSignature(b)
	if !isEditionCompatible(edA, edB) {
		return 0
	}
	if left == right {
		return applySeriesEditionScoreCap(1, edA, edB)
	}
	if strings.Contains(left, right) || strings.Contains(right, left) {
		shorter := utf8.RuneCountInString(left)
		longer := utf8.RuneCountInString(right)
		if shorter > longer {
			shorter, longer = longer, shorter
		}
		ratio := float64(shorter) / float64(longer)
		score := 0.25 + 0.61*(ratio/0.45)
		if ratio >= 0.45 {
			score = 0.86
		}
		return applySeriesEditionScoreCap(score, edA, edB)
	}

	tokenSet := func(s string) map[string]struct{} {
		set := make(map[string]struct{})
		for _, p := range strings.Fields(s) {
			if len([]rune(p)) >= 2 || reDigitsTok.MatchString(p) {
				set[p] = struct{}{}
			}
		}
		return set
	}
	lp := tokenSet(left)
	rp := tokenSet(right)
	if len(lp) == 0 || len(rp) == 0 {
		return 0
	}
	hit := 0
	for p := range lp {
		if _, ok := rp[p]; ok {
			hit++
		}
	}
	denom := len(lp)
	if len(rp) > denom {
		denom = len(rp)
	}
	tokScore := float64(hit) / float64(denom)

	score := tokScore
	if hybrid := hybridCJKSimilarity(left, right); hybrid > score {
		score = hybrid
	}
	return applySeriesEditionScoreCap(score, edA, edB)
}

func isCJKRune(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func splitCJKAndLatin(normText string) (cjk []rune, latinTokens map[string]struct{}, latinRuneCount int) {
	latinTokens = make(map[string]struct{})
	for _, field := range strings.Fields(normText) {
		var latBuf []rune
		for _, r := range field {
			if isCJKRune(r) {
				cjk = append(cjk, r)
			} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
				latBuf = append(latBuf, r)
			}
		}
		if len(latBuf) >= 2 || (len(latBuf) == 1 && unicode.IsDigit(latBuf[0])) {
			latinTokens[string(latBuf)] = struct{}{}
			latinRuneCount += len(latBuf)
		}
	}
	return cjk, latinTokens, latinRuneCount
}

func runeUnigramAndBigramDice(a, b []rune) float64 {
	if len(a) < 3 || len(b) < 3 {
		return 0
	}
	ua := make(map[rune]int, len(a))
	for _, r := range a {
		ua[r]++
	}
	ub := make(map[rune]int, len(b))
	for _, r := range b {
		ub[r]++
	}
	uMatch := 0
	for r, ca := range ua {
		if cb := ub[r]; cb > 0 {
			if ca < cb {
				uMatch += ca
			} else {
				uMatch += cb
			}
		}
	}
	uDice := float64(2*uMatch) / float64(len(a)+len(b))

	type bg struct{ a, b rune }
	ba := make(map[bg]int, len(a)-1)
	for i := 0; i+1 < len(a); i++ {
		ba[bg{a[i], a[i+1]}]++
	}
	bb := make(map[bg]int, len(b)-1)
	for i := 0; i+1 < len(b); i++ {
		bb[bg{b[i], b[i+1]}]++
	}
	bMatch := 0
	for g, ca := range ba {
		if cb := bb[g]; cb > 0 {
			if ca < cb {
				bMatch += ca
			} else {
				bMatch += cb
			}
		}
	}
	bDice := float64(2*bMatch) / float64((len(a)-1)+(len(b)-1))
	return 0.65*bDice + 0.35*uDice
}

// hybridCJKSimilarity scores CJK-heavy or mixed CJK+Latin titles where single
// character/kanji variants or translated subtitles split space-less tokens.
func hybridCJKSimilarity(left, right string) float64 {
	cjkA, latA, latLenA := splitCJKAndLatin(left)
	cjkB, latB, latLenB := splitCJKAndLatin(right)
	if len(cjkA) < 3 || len(cjkB) < 3 {
		return 0
	}
	cjkScore := runeUnigramAndBigramDice(cjkA, cjkB)
	if len(latA) == 0 && len(latB) == 0 {
		return cjkScore
	}
	latScore := 0.0
	if len(latA) > 0 && len(latB) > 0 {
		hit := 0
		for t := range latA {
			if _, ok := latB[t]; ok {
				hit++
			}
		}
		denom := len(latA)
		if len(latB) > denom {
			denom = len(latB)
		}
		latScore = float64(hit) / float64(denom)
	}
	avgCJK := float64(len(cjkA)+len(cjkB)) / 2.0
	avgLat := float64(latLenA+latLenB) / 2.0
	total := avgCJK + avgLat
	if total <= 0 {
		return 0
	}
	return (avgCJK*cjkScore + avgLat*latScore) / total
}
