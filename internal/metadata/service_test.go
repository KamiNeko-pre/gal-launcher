package metadata

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestBangumiRatingStateAndRetryPreservation(t *testing.T) {
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)

	if st := GetRatingLookupState(domain.Game{BgmRatingCheckedAt: "2026-07-14T00:00:00Z"}, now); st != "stale" {
		t.Fatalf("expected stale for legacy zero rating, got %s", st)
	}

	var mode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
		case 1:
			if strings.HasPrefix(r.URL.Path, "/v0/subjects/") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.URL.Path == "/v0/search/subjects" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{{
						"id":      555,
						"name":    "CLANNAD",
						"name_cn": "CLANNAD",
						"rating":  map[string]any{"score": 8.9, "total": 1200, "rank": 12},
					}},
				})
				return
			}
			_, _ = w.Write([]byte("<html></html>"))
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	bgm := &BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL}

	oldID := 99
	oldScore := 8.5
	game := domain.Game{ID: "g1", Title: "CLANNAD", BgmID: &oldID, BgmScore: &oldScore}

	patchFail, _ := bgm.LookupRating(context.Background(), game, domain.DefaultProviderSettings(), now)
	if patchFail.BgmRatingStatus == nil || *patchFail.BgmRatingStatus != domain.BgmRatingRateLimited {
		t.Fatalf("expected rate_limited status, got %+v", patchFail)
	}
	if patchFail.BgmScore != nil || patchFail.BgmRatingCheckedAt != nil {
		t.Fatalf("expected failure patch not to overwrite score or checkedAt, got %+v", patchFail)
	}
	appliedFail, _ := domain.ApplyPatch(game, patchFail)
	if appliedFail.BgmScore == nil || *appliedFail.BgmScore != 8.5 || GetRatingLookupState(appliedFail, now.Add(time.Minute)) != "backoff" {
		t.Fatalf("expected score preserved and state=backoff, got %+v", appliedFail)
	}

	mode.Store(1)
	patchOK, _ := bgm.LookupRating(context.Background(), game, domain.DefaultProviderSettings(), now)
	if patchOK.BgmID == nil || *patchOK.BgmID != 555 || patchOK.BgmScore == nil || *patchOK.BgmScore != 8.9 {
		t.Fatalf("expected stale ID fallback to match 555, got %+v", patchOK)
	}
}

func TestGalgameWikiClientAndServiceSearch(t *testing.T) {
	var detailCalls atomic.Int32
	var activeDetails atomic.Int32
	var peakDetails atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/wp-json/wp/v2/search"):
			q := r.URL.Query().Get("search")
			if q == "作品2－副标题" {
				_ = json.NewEncoder(w).Encode([]any{})
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 1, "title": "无关百科"},
				{"id": 2, "title": "无关百科2"},
				{"id": 3, "title": "无关百科3"},
				{"id": 90, "title": "【Key社】" + q},
			})
		case strings.HasPrefix(r.URL.Path, "/wp-json/galgame-launcher/v1/games/"):
			detailCalls.Add(1)
			cur := activeDetails.Add(1)
			for {
				p := peakDetails.Load()
				if cur <= p || peakDetails.CompareAndSwap(p, cur) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			activeDetails.Add(-1)
			idStr := strings.TrimPrefix(r.URL.Path, "/wp-json/galgame-launcher/v1/games/")
			cats := []string{"游戏", "百科"}
			if idStr != "90" {
				cats = []string{"工具", "百科"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"post_id":      90,
				"title":        "大图书馆的牧羊人（大図書館の羊飼い）",
				"cover_url":    "https://img.example.test/cover.jpg",
				"content_html": `<p>一段足够长的中文游戏简介，用于测试全文解析。</p><table><tr><td>开发商</td><td>August</td></tr><tr><td>发行日期</td><td>2013年1月25日</td></tr></table><script>alert(1)</script>`,
				"categories":   cats,
				"tags":         []string{"校园", "恋爱"},
			})
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	wiki := &GalgameWikiClient{Client: nc, BaseURL: srv.URL}

	if _, _, err := wiki.GetByID(context.Background(), "25/../../etc"); err == nil || detailCalls.Load() != 0 {
		t.Fatalf("expected malformed ID rejected without HTTP call, err=%v calls=%d", err, detailCalls.Load())
	}

	details, _, err := wiki.Search(context.Background(), "作品2－副标题")
	if err != nil {
		t.Fatalf("wiki search failed: %v", err)
	}
	if len(details) != 1 || details[0].Developer != "August" || details[0].ReleaseDate != "2013-01-25" {
		t.Fatalf("unexpected wiki detail: %+v", details)
	}
	if strings.Contains(details[0].Description, "alert") || details[0].OriginalTitle != "大図書館の羊飼い" {
		t.Fatalf("unexpected sanitization/bilingual split: %+v", details[0])
	}
	if detailCalls.Load() > 3 || peakDetails.Load() > 2 {
		t.Fatalf("detail budget/concurrency exceeded: calls=%d peak=%d", detailCalls.Load(), peakDetails.Load())
	}
}

func TestServiceSearchHydrateAndRetranslate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/kana/vn":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{{
					"id":          "v17",
					"title":       "CLANNAD",
					"alttitle":    "クラナド",
					"released":    "2004-04-28",
					"description": "English story description.",
					"image":       map[string]string{"url": "https://img.example.test/v17.jpg"},
					"developers":  []map[string]string{{"name": "Key"}},
					"titles": []map[string]any{
						{"lang": "ja", "main": true, "title": "クラナド"},
						{"lang": "zh-Hans", "title": "CLANNAD"},
					},
					"tags": []map[string]any{{"name": "Drama", "category": "cont", "rating": 2.8, "spoiler": 0}},
				}},
			})
		case r.URL.Path == "/translate_a/single":
			q := r.URL.Query().Get("q")
			_ = json.NewEncoder(w).Encode([]any{[]any{[]any{"中文:" + q, q}}, nil, "en"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	svc := &Service{
		VNDB:       &VNDBClient{Client: nc, BaseURL: srv.URL},
		Translator: &Translator{Primary: &GoogleTranslateProvider{Client: nc, BaseURL: srv.URL}, Cache: NewMemoryTranslationCache()},
	}

	bgmID := 100
	bgmScore := 9.1
	game := domain.Game{
		ID:                   "g1",
		Title:                "CLANNAD",
		Developer:            "User Locked Dev",
		MetadataManualFields: []string{"developer"},
		BgmID:                &bgmID,
		BgmScore:             &bgmScore,
		BgmRatingStatus:      domain.BgmRatingSuccess,
	}

	cands, err := svc.SearchCandidates(context.Background(), game, "", domain.DefaultProviderSettings())
	if err != nil || len(cands) != 1 || cands[0].SourceID != "v17" {
		t.Fatalf("expected VNDB candidate v17, got %+v err=%v", cands, err)
	}

	patch, err := svc.HydrateCandidate(context.Background(), game, cands[0], domain.DefaultProviderSettings(), false)
	if err != nil {
		t.Fatalf("HydrateCandidate failed: %v", err)
	}
	rebound, err := domain.ApplyPatch(game, patch)
	if err != nil {
		t.Fatalf("ApplyPatch failed: %v", err)
	}
	if rebound.Developer != "User Locked Dev" {
		t.Fatalf("expected manual developer locked, got %q", rebound.Developer)
	}
	if rebound.LocalizedTitles == nil || rebound.LocalizedTitles.Ja != "クラナド" || rebound.LocalizedTitles.Zh != "CLANNAD" {
		t.Fatalf("expected localizedTitles populated, got %+v", rebound.LocalizedTitles)
	}
	if rebound.DescriptionZh != "中文:English story description." {
		t.Fatalf("unexpected translated description: %q", rebound.DescriptionZh)
	}

	rebound.BgmID = &bgmID
	rebound.BgmScore = &bgmScore
	rebound.BgmRatingStatus = domain.BgmRatingSuccess
	retransPatch, err := svc.RefreshTranslation(context.Background(), rebound, domain.DefaultProviderSettings())
	if err != nil {
		t.Fatalf("RefreshTranslation failed: %v", err)
	}
	retranslated, err := domain.ApplyPatch(rebound, retransPatch)
	if err != nil {
		t.Fatalf("ApplyPatch retranslate failed: %v", err)
	}
	if retranslated.BgmScore == nil || *retranslated.BgmScore != 9.1 || retranslated.Developer != "User Locked Dev" {
		t.Fatalf("RefreshTranslation lost bgmScore or manualFields: %+v", retranslated)
	}
}

func TestBangumiRebindUpdatesAndInvalidatesStaleRating(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v0/subjects/222" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      222,
				"name":    "New Game",
				"name_cn": "新作品",
				"summary": "中文简介已超过二十个汉字，所以不需要外部翻译请求即可直接识别为中文。",
				"rating":  map[string]any{"score": 7.2, "total": 88, "rank": 500},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	nc := newTestNetClient()
	svc := &Service{Bangumi: &BangumiClient{Client: nc, APIBaseURL: srv.URL}}

	oldID := 111
	oldScore := 9.5
	game := domain.Game{
		ID:               "g1",
		MetadataSource:   "bangumi",
		MetadataSourceID: "111",
		BgmID:            &oldID,
		BgmScore:         &oldScore,
		BgmRatingStatus:  domain.BgmRatingSuccess,
	}

	cand := domain.MetadataCandidate{Source: "bangumi", ProviderID: "bangumi", SourceID: "222", Confidence: 0.95}
	patch, err := svc.HydrateCandidate(context.Background(), game, cand, domain.DefaultProviderSettings(), false)
	if err != nil {
		t.Fatalf("HydrateCandidate bangumi failed: %v", err)
	}
	rebound, _ := domain.ApplyPatch(game, patch)
	if rebound.BgmID == nil || *rebound.BgmID != 222 || rebound.BgmScore == nil || *rebound.BgmScore != 7.2 {
		t.Fatalf("expected BgmID=222 and BgmScore=7.2 on rebind, got id=%v score=%v", rebound.BgmID, rebound.BgmScore)
	}

	ratingOff := domain.ProviderSettings{CapabilityOff: map[string][]domain.MetadataCapability{"bangumi": {domain.CapabilityRating}}}
	patchOff, err := svc.HydrateCandidate(context.Background(), game, cand, ratingOff, false)
	if err != nil {
		t.Fatalf("HydrateCandidate bangumi rating-off failed: %v", err)
	}
	reboundOff, _ := domain.ApplyPatch(game, patchOff)
	if reboundOff.BgmID == nil || *reboundOff.BgmID != 0 || reboundOff.BgmScore == nil || *reboundOff.BgmScore != 0 {
		t.Fatalf("expected stale rating cleared when rating capability off on new subject, got id=%v score=%v", reboundOff.BgmID, reboundOff.BgmScore)
	}
}

func TestSearchCandidatesCancelledReturnsErrCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	nc := newTestNetClient()
	svc := &Service{VNDB: &VNDBClient{Client: nc, BaseURL: srv.URL}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := svc.SearchCandidates(ctx, domain.Game{Title: "CLANNAD"}, "", domain.DefaultProviderSettings())
	code, ok := domain.ErrorCodeOf(err)
	if !ok || code != domain.ErrCancelled {
		t.Fatalf("expected ErrCancelled on cancelled search, got err=%v code=%v", err, code)
	}
}
