package cover

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
)

// coverKanjiReplacer normalizes common Simplified Chinese, Traditional Chinese,
// and Japanese Shinjitai/Kyujitai character variants into one canonical form so
// cross-script title matching (e.g. "月姬" vs "月姫") succeeds without special cases.
var coverKanjiReplacer = strings.NewReplacer(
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
)

var (
	reCoverSubtitleSplit = regexp.MustCompile(`\s+[-–—]|[:：]|[~～]|「|／|\s+/\s+`)
	reCoverTrailingPunct = regexp.MustCompile(`^[\s\-–—~～:：「」/／]+|[\s\-–—~～:：「」/／]+$`)
	shortGenericCJK      = map[string]struct{}{
		"汉化": {}, "补丁": {}, "游戏": {}, "官网": {}, "封面": {}, "壁纸": {}, "测试": {}, "目录": {}, "新建": {},
	}
)

func foldCoverKanji(s string) string {
	if s == "" {
		return ""
	}
	return coverKanjiReplacer.Replace(s)
}

func coverTitleSimilarity(a, b string) float64 {
	s1 := metadata.Similarity(a, b)
	s2 := metadata.Similarity(foldCoverKanji(a), foldCoverKanji(b))
	if s2 > s1 {
		return s2
	}
	return s1
}

func maxVariantSimilarity(game domain.Game, candidates ...string) float64 {
	variants := metadata.CollectTitleVariants(game)
	best := 0.0
	for _, v := range variants {
		for _, cand := range candidates {
			if strings.TrimSpace(cand) == "" {
				continue
			}
			if s := coverTitleSimilarity(v, cand); s > best {
				best = s
			}
		}
	}
	return best
}

func coverQueryValid(q string) bool {
	norm := metadata.NormalizeSearchText(q)
	if norm == "" {
		return false
	}
	if !metadata.IsGenericSearchText(q) {
		return true
	}
	runes := []rune(norm)
	if len(runes) != 2 {
		return false
	}
	if _, bad := shortGenericCJK[norm]; bad {
		return false
	}
	for _, r := range runes {
		if !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) {
			return false
		}
	}
	return true
}

func splitTitleSubtitle(raw string) (mainTitle, subTitle string) {
	loc := reCoverSubtitleSplit.FindStringIndex(raw)
	if loc == nil {
		return "", ""
	}
	left := reCoverTrailingPunct.ReplaceAllString(raw[:loc[0]], "")
	right := reCoverTrailingPunct.ReplaceAllString(raw[loc[1]:], "")
	return strings.TrimSpace(left), strings.TrimSpace(right)
}

func coverTitleQueries(game domain.Game, limit int) []string {
	var raw []string
	variants := metadata.CollectTitleVariants(game)
	// 1. Highest priority: exact titles and known cross-language aliases.
	for i, v := range variants {
		raw = append(raw, v)
		if i < 2 {
			raw = append(raw, metadata.ExpandSearchAlias(v)...)
		}
	}
	// 2. Subtitle-stripped main titles (e.g. "月姬" from "月姬 -A piece of blue glass moon-").
	for _, v := range variants {
		if mainPart, _ := splitTitleSubtitle(v); mainPart != "" {
			raw = append(raw, mainPart)
			raw = append(raw, metadata.ExpandSearchAlias(mainPart)...)
		}
	}
	// 3. Meaningful subtitles and RawTitleQueriesFor normalized forms.
	for _, v := range variants {
		if _, subPart := splitTitleSubtitle(v); len([]rune(subPart)) >= 4 {
			raw = append(raw, subPart)
		}
	}
	raw = append(raw, metadata.RawTitleQueriesFor(game)...)

	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, q := range raw {
		q = metadata.CleanText(q)
		if !coverQueryValid(q) {
			continue
		}
		key := strings.ToLower(q)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, q)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

type downloadTask struct {
	url          string
	source       string
	sourceWeight float64
	reason       string
}

func downloadParallel(
	ctx context.Context,
	workers int,
	maxSuccess int,
	tasks []downloadTask,
	download DownloadFunc,
) []domain.CoverCandidate {
	if len(tasks) == 0 || download == nil || ctx.Err() != nil {
		return nil
	}
	if workers <= 0 {
		workers = 4
	}
	if workers > len(tasks) {
		workers = len(tasks)
	}

	dlCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	results := make([]*domain.CoverCandidate, len(tasks))
	var nextIdx atomic.Int64
	var okCount atomic.Int64

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				if dlCtx.Err() != nil {
					return
				}
				idx := int(nextIdx.Add(1) - 1)
				if idx >= len(tasks) {
					return
				}
				t := tasks[idx]
				if t.url == "" {
					continue
				}
				cand := download(dlCtx, t.url, t.source, t.sourceWeight, t.reason)
				if cand != nil {
					results[idx] = cand
					if maxSuccess > 0 && int(okCount.Add(1)) >= maxSuccess {
						cancel()
						return
					}
				}
			}
		}()
	}
	wg.Wait()

	out := make([]domain.CoverCandidate, 0, len(tasks))
	for _, c := range results {
		if c != nil {
			out = append(out, *c)
			if maxSuccess > 0 && len(out) >= maxSuccess {
				break
			}
		}
	}
	return out
}

// fanOutQueries executes fn concurrently across queries with bounded worker concurrency
// and returns results aligned with the input query order.
func fanOutQueries[T any](
	ctx context.Context,
	queries []string,
	workers int,
	fn func(context.Context, string) T,
) []T {
	results := make([]T, len(queries))
	if len(queries) == 0 || fn == nil || ctx.Err() != nil {
		return results
	}
	if workers <= 0 {
		workers = 4
	}
	if workers > len(queries) {
		workers = len(queries)
	}
	var nextIdx atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				idx := int(nextIdx.Add(1) - 1)
				if idx >= len(queries) {
					return
				}
				results[idx] = fn(ctx, queries[idx])
			}
		}()
	}
	wg.Wait()
	return results
}

func hasKana(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return true
		}
	}
	return false
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han) {
			return true
		}
	}
	return false
}

func hasLatinLetter(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Latin) {
			return true
		}
	}
	return false
}

func dedupeCoverQueries(raw []string, limit int) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, q := range raw {
		q = metadata.CleanText(q)
		if !coverQueryValid(q) {
			continue
		}
		key := strings.ToLower(q)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, q)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}
