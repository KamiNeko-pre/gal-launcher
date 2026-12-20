package metadata

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestSimilarityKanjiDiacriticsAndCJKHybrid(t *testing.T) {
	// Cross-script kanji/simplified/traditional equivalence.
	if s := Similarity("月姬 -A piece of blue glass moon-", "月姫 -A piece of blue glass moon-"); s != 1 {
		t.Fatalf("expected 月姬 vs 月姫 = 1.0, got %.3f", s)
	}
	if s := Similarity("装甲恶鬼村正", "装甲悪鬼村正"); s != 1 {
		t.Fatalf("expected 装甲恶鬼村正 vs 装甲悪鬼村正 = 1.0, got %.3f", s)
	}
	if s := Similarity("樱之诗", "櫻之詩"); s != 1 {
		t.Fatalf("expected 樱之诗 vs 櫻之詩 = 1.0, got %.3f", s)
	}

	// Single-character translation variance in space-less CJK title must still match,
	// while unrelated CJK titles sharing only 1-2 characters must stay low.
	if s := Similarity("宝石心学院", "宝石心学园"); s < 0.72 {
		t.Fatalf("expected 宝石心学院 vs 宝石心学园 >= 0.72, got %.3f", s)
	}
	if s := Similarity("宝石心学院", "宝石大乱斗"); s >= 0.50 {
		t.Fatalf("expected unrelated 宝石大乱斗 < 0.50, got %.3f", s)
	}

	// Mixed CJK + Latin subtitle with diacritics vs wrong subtitle counterexample.
	if s := Similarity("少女理论及其周边 -Ecole de Paris-", "乙女理論とその周辺 -École de Paris-"); s < 0.72 {
		t.Fatalf("expected Ecole vs École match >= 0.72, got %.3f", s)
	}
	if s := Similarity("少女理论及其周边 -Ecole de Paris-", "乙女理論とその後の周辺 -Belle Epoque-"); s >= 0.50 {
		t.Fatalf("expected wrong subtitle Belle Epoque < 0.50, got %.3f", s)
	}

	// Short substring ("月姬", "少女") must NOT hijack full-subtitle titles.
	if s := Similarity("月姬 -A piece of blue glass moon-", "月姫"); s >= 0.55 {
		t.Fatalf("short base title 月姫 must not falsely score high against full remake title, got %.3f", s)
	}
	if s := Similarity("少女理论及其周边 -Ecole de Paris-", "少女"); s >= 0.55 {
		t.Fatalf("generic 2-char substring 少女 must not match full title, got %.3f", s)
	}

	// Edition guard remains strict.
	if s := Similarity("近月少女的礼仪2", "近月少女的礼仪3"); s != 0 {
		t.Fatalf("expected sequel mismatch = 0, got %.3f", s)
	}
}

func TestBangumiLookupRatingRescoresSubtitleQueriesUsesLegacyAndRespectsDisabledGate(t *testing.T) {
	var outbound atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outbound.Add(1)
		switch {
		case r.URL.Path == "/v0/search/subjects":
			// v0 search returns unrelated/wrong entries for these titles (matching live Bangumi behavior).
			var req struct {
				Keyword string `json:"keyword"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if strings.Contains(req.Keyword, "月姬") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{
						{"id": 385984, "name": "月姫 -The other side of red garden-", "name_cn": "月姬 -The other side of red garden-", "rating": map[string]any{"score": 8.0, "total": 4}},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})

		case strings.HasPrefix(r.URL.Path, "/search/subject/"):
			q, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/search/subject/"))
			switch q {
			case "月姬":
				// Legacy base-title query returns both original [1908] and remake [46874].
				// LookupRating must score against full title "月姬 -A piece of blue glass moon-" and pick 46874!
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": 2,
					"list": []map[string]any{
						{"id": 1908, "name": "月姫", "name_cn": "月姬", "rating": map[string]any{"score": 8.2, "total": 2619}},
						{"id": 46874, "name": "月姫 -A piece of blue glass moon-", "name_cn": "月姬 -A piece of blue glass moon-", "rating": map[string]any{"score": 8.2, "total": 2037}, "rank": 200},
					},
				})
			case "千恋＊万花":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": 1,
					"list": []map[string]any{
						{"id": 172612, "name": "千恋＊万花", "name_cn": "千恋＊万花", "rating": map[string]any{"score": 6.8, "total": 7560}, "rank": 4885},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"results": 0, "list": []any{}})
			}

		case strings.HasPrefix(r.URL.Path, "/subject_search/"):
			q, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/subject_search/"))
			switch q {
			case "宝石心学院":
				_, _ = w.Write([]byte(`<ul><li id="item_363763">
					<a href="/subject/363763" class="l">宝石心学园</a>
					<small class="grey">ジュエリー・ハーツ・アカデミア</small>
					<small class="fade">7.2</small> (1057人评分) <span class="rank"><small>Rank </small>2900</span>
				</li></ul>`))
			case "少女理论及其周边":
				_, _ = w.Write([]byte(`<ul>
					<li id="item_143835"><a href="/subject/143835" class="l">少女理论及其之后的周边 -美好年代篇-</a><small class="grey">乙女理論とその後の周辺 -Belle Epoque-</small><small class="fade">7.3</small> (1308人评分)</li>
					<li id="item_66760"><a href="/subject/66760" class="l">少女理论及其周边 -巴黎学院篇-</a><small class="grey">乙女理論とその周辺 -École de Paris-</small><small class="fade">7.9</small> (3187人评分)</li>
				</ul>`))
			default:
				_, _ = w.Write([]byte(`<html></html>`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	bgm := &BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	settings := domain.DefaultProviderSettings()

	// 1. Disabled rating capability must make zero outbound calls (Trap #8).
	disabled := domain.ProviderSettings{CapabilityOff: map[string][]domain.MetadataCapability{"bangumi": {domain.CapabilityRating}}}
	if p, _ := bgm.LookupRating(context.Background(), domain.Game{Title: "千恋＊万花"}, disabled, now); p.BgmRatingStatus != nil || outbound.Load() != 0 {
		t.Fatalf("disabled bangumi rating leaked outbound calls=%d patch=%+v", outbound.Load(), p)
	}

	// 2. 月姬 -A piece of blue glass moon- picks 46874 (NOT original 1908).
	pTsuki, _ := bgm.LookupRating(context.Background(), domain.Game{Title: "月姬 -A piece of blue glass moon-"}, settings, now)
	if pTsuki.BgmID == nil || *pTsuki.BgmID != 46874 {
		t.Fatalf("expected 46874 for 月姬 remake, got %+v", pTsuki)
	}

	// 3. 千恋＊万花 recalled via Legacy search.
	pSenren, _ := bgm.LookupRating(context.Background(), domain.Game{Title: "千恋＊万花"}, settings, now)
	if pSenren.BgmID == nil || *pSenren.BgmID != 172612 || pSenren.BgmScore == nil || *pSenren.BgmScore != 6.8 {
		t.Fatalf("expected 172612 for 千恋＊万花, got %+v", pSenren)
	}

	// 4. 宝石心学院 matches 宝石心学园 (363763) via Web + CJK similarity.
	pJewel, _ := bgm.LookupRating(context.Background(), domain.Game{Title: "宝石心学院"}, settings, now)
	if pJewel.BgmID == nil || *pJewel.BgmID != 363763 {
		t.Fatalf("expected 363763 for 宝石心学院, got %+v", pJewel)
	}

	// 5. 少女理论及其周边 -Ecole de Paris- picks 66760 over Belle Epoque 143835.
	pOtome, _ := bgm.LookupRating(context.Background(), domain.Game{Title: "少女理论及其周边 -Ecole de Paris-"}, settings, now)
	if pOtome.BgmID == nil || *pOtome.BgmID != 66760 {
		t.Fatalf("expected 66760 for 少女理论及其周边 -Ecole de Paris-, got %+v", pOtome)
	}

	// 6. Unrelated title must stay NoMatch.
	pNone, _ := bgm.LookupRating(context.Background(), domain.Game{Title: "完全不存在的虚构游戏标题XYZ"}, settings, now)
	if pNone.BgmRatingStatus == nil || *pNone.BgmRatingStatus != domain.BgmRatingNoMatch {
		t.Fatalf("expected NoMatch for unrelated title, got %+v", pNone)
	}
}
