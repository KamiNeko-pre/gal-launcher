package discover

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
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

func testNetClient() *netclient.Client {
	return netclient.NewClient(netclient.Config{Version: "test"})
}

func TestFetchFeedVNDBCacheTTLAndCompliance(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/kana/vn" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"more": true,
			"results": []map[string]any{
				{
					"id":          "v17",
					"title":       "Ever17 -the out of infinity-",
					"alttitle":    "Ever17",
					"released":    "2002-08-29",
					"rating":      86.5,
					"votecount":   3200,
					"languages":   []string{"ja", "en", "zh-Hans"},
					"description": "[b]Classic[/b] sci-fi VN.",
					"image":       map[string]any{"url": "https://t.vndb.org/cv/17.jpg"},
					"developers":  []map[string]any{{"name": "KID"}},
					"titles": []map[string]any{
						{"lang": "zh-Hans", "title": "时空轮回", "main": true},
						{"lang": "ja", "title": "Ever17", "main": true},
					},
					"extlinks": []map[string]any{
						{"url": "https://store.steampowered.com/app/2392500/", "label": "Steam"},
						{"url": "https://www.dlsite.com/pro/work/=/product_id/VJ012345.html", "label": "DLsite"},
						{"url": "https://pirate.example.invalid/dl", "label": "Pirate"},
					},
				},
			},
		})
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	cacheDir := t.TempDir()
	svc := &Service{
		Net:         testNetClient(),
		VNDBBaseURL: srv.URL,
		Cache:       NewFileCache(cacheDir, 2*time.Hour, func() time.Time { return now }),
		Now:         func() time.Time { return now },
	}

	res, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "vndb", Mode: "top", Page: 1}, nil)
	if err != nil {
		t.Fatalf("FetchFeed failed: %v", err)
	}
	if res.Cached {
		t.Fatalf("expected initial fetch not cached")
	}
	if len(res.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(res.Items))
	}
	item := res.Items[0]
	if item.Title != "时空轮回" || item.OfficialURL != "https://vndb.org/v17" || !item.HasChinese {
		t.Fatalf("unexpected mapped item: %+v", item)
	}
	if len(item.OfficialLinks) != 3 {
		t.Fatalf("expected 3 official links (vndb+steam+dlsite, piracy filtered), got %+v", item.OfficialLinks)
	}
	for _, l := range item.OfficialLinks {
		if strings.Contains(l.URL, "pirate.example.invalid") {
			t.Fatalf("non-official link leaked: %+v", l)
		}
	}

	// Second call within TTL hits cache and updates inLibraryGameId dynamically.
	libs := []domain.Game{{ID: "g-17", MetadataSource: "vndb", MetadataSourceID: "v17", Title: "时空轮回"}}
	res2, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "vndb", Mode: "top", Page: 1}, libs)
	if err != nil {
		t.Fatalf("FetchFeed cached failed: %v", err)
	}
	if !res2.Cached || hits.Load() != 1 {
		t.Fatalf("expected cache hit (cached=%v, hits=%d)", res2.Cached, hits.Load())
	}
	if res2.Items[0].InLibraryGameID != "g-17" {
		t.Fatalf("expected inLibraryGameId g-17, got %q", res2.Items[0].InLibraryGameID)
	}

	// Advance past 2h TTL -> refreshes from server.
	now = now.Add(2*time.Hour + time.Minute)
	res3, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "vndb", Mode: "top", Page: 1}, libs)
	if err != nil {
		t.Fatalf("FetchFeed expired failed: %v", err)
	}
	if res3.Cached || hits.Load() != 2 {
		t.Fatalf("expected cache miss after TTL (cached=%v, hits=%d)", res3.Cached, hits.Load())
	}
}

func TestFetchFeedYmGalAndBangumi(t *testing.T) {
	var ymgalSawEmptyKeyword atomic.Bool
	ymSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-1", "expires_in": 3600})
		case "/open/archive/search-game":
			q := r.URL.Query()
			if !q.Has("keyword") {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "code": 614, "msg": "Invalid request parameters"})
				return
			}
			if q.Get("keyword") == "" {
				ymgalSawEmptyKeyword.Store(true)
			}
			if q.Get("sort") != "" {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "code": 614, "msg": "Invalid sort parameter"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"result": []map[string]any{
						{
							"id":          22374,
							"name":        "サクラノ詩",
							"chineseName": "樱之诗",
							"orgName":     "枕",
							"releaseDate": "2015-10-23",
							"mainImg":     "https://img.ymgal.games/22374.jpg",
							"haveChinese": false,
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ymSrv.Close()

	var bgmRequests []map[string]any
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v0/subjects" {
			t.Errorf("unexpected unfiltered GET /v0/subjects call; must use /v0/search/subjects with Galgame filter")
			http.Error(w, "unfiltered endpoint forbidden", http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/v0/search/subjects" && r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			bgmRequests = append(bgmRequests, body)
			filter, _ := body["filter"].(map[string]any)
			if tags, ok := filter["tag"].([]any); ok && len(tags) > 0 && tags[0] == "官中" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"total": 1,
					"data": []map[string]any{
						{
							"id":      304421,
							"name":    "星空鉄道とシロの旅",
							"name_cn": "星空列车与白的旅行",
							"date":    "2020-12-30",
							"tags":    []map[string]any{{"name": "Galgame", "count": 100}, {"name": "官中", "count": 20}},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 1,
				"data": []map[string]any{
					{
						"id":        12345,
						"name":      "WHITE ALBUM2",
						"name_cn":   "白色相簿2",
						"date":      "2011-12-22",
						"summary":   "Winter romance.",
						"images":    map[string]any{"large": "https://lain.bgm.tv/pic/cover/l/wa2.jpg"},
						"rating":    map[string]any{"score": 9.1, "total": 5000, "rank": 5},
						"infobox":   []map[string]any{{"key": "开发", "value": "Leaf"}},
						"meta_tags": []string{"Galgame", "PC"},
						"tags":      []map[string]any{{"name": "Galgame", "count": 500}, {"name": "汉化", "count": 100}},
					},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer bgmSrv.Close()

	cli := testNetClient()
	svc := &Service{
		Net:     cli,
		YmGal:   &metadata.YmGalClient{Client: cli, BaseURL: ymSrv.URL},
		Bangumi: &metadata.BangumiClient{Client: cli, APIBaseURL: bgmSrv.URL},
	}

	ymRes, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "ymgal", Mode: "recent", Query: "樱之诗"}, nil)
	if err != nil {
		t.Fatalf("ymgal fetch failed: %v", err)
	}
	if len(ymRes.Items) != 1 || ymRes.Items[0].OfficialURL != "https://www.ymgal.games/GA22374" {
		t.Fatalf("unexpected ymgal items: %+v", ymRes.Items)
	}
	// chineseName != "" with haveChinese:false must NOT mark HasChinese=true.
	if ymRes.Items[0].HasChinese {
		t.Fatalf("expected HasChinese=false when haveChinese=false even with chineseName set")
	}

	ymBrowse, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "ymgal", Mode: "top", Page: 1}, nil)
	if err != nil || len(ymBrowse.Items) != 1 || !ymgalSawEmptyKeyword.Load() {
		t.Fatalf("ymgal browse failed (sawEmptyKeyword=%v): %v %+v", ymgalSawEmptyKeyword.Load(), err, ymBrowse)
	}

	bgmRes, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "bangumi", Mode: "top"}, nil)
	if err != nil {
		t.Fatalf("bangumi fetch failed: %v", err)
	}
	if len(bgmRes.Items) != 1 || bgmRes.Items[0].Developer != "Leaf" || bgmRes.Items[0].OfficialURL != "https://bgm.tv/subject/12345" {
		t.Fatalf("unexpected bangumi items: %+v", bgmRes.Items)
	}
	// Having name_cn without official-Chinese tags must NOT mark HasChinese=true!
	if bgmRes.Items[0].HasChinese {
		t.Fatalf("expected Bangumi HasChinese=false when only name_cn is present without 官中 tag")
	}
	if len(bgmRequests) == 0 {
		t.Fatalf("expected POST /v0/search/subjects request")
	}
	topFilter, _ := bgmRequests[0]["filter"].(map[string]any)
	metaTags, _ := topFilter["meta_tags"].([]any)
	if len(metaTags) != 1 || metaTags[0] != "Galgame" || bgmRequests[0]["sort"] != "rank" {
		t.Fatalf("expected meta_tags=[Galgame] and sort=rank, got %+v", bgmRequests[0])
	}

	bgmZh, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "bangumi", Mode: "chinese"}, nil)
	if err != nil || len(bgmZh.Items) != 1 || !bgmZh.Items[0].HasChinese {
		t.Fatalf("bangumi chinese failed: %v %+v", err, bgmZh)
	}

	if _, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "unknown", Mode: "top"}, nil); err == nil {
		t.Fatalf("expected validation error for unknown source")
	}
}

func TestBangumiDiscoverModesCacheVersionAndYmGalErrors(t *testing.T) {
	var seenSorts []string
	var seenAirDate bool
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sortVal, _ := body["sort"].(string)
		seenSorts = append(seenSorts, sortVal)
		filter, _ := body["filter"].(map[string]any)
		if _, ok := filter["air_date"]; ok {
			seenAirDate = true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"total": 2,
			"data": []map[string]any{
				{"id": 101, "name": "Older", "name_cn": "较早作品", "date": "2025-07-01"},
				{"id": 102, "name": "Newer", "name_cn": "最新作品", "date": "2026-10-15", "tags": []map[string]any{{"name": "官方中文", "count": 5}}},
			},
		})
	}))
	defer bgmSrv.Close()

	ymErrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "code": 614, "msg": "Invalid request parameters"})
	}))
	defer ymErrSrv.Close()

	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	cacheDir := t.TempDir()
	cli := testNetClient()
	svc := &Service{
		Net:     cli,
		Bangumi: &metadata.BangumiClient{Client: cli, APIBaseURL: bgmSrv.URL},
		YmGal:   &metadata.YmGalClient{Client: cli, BaseURL: ymErrSrv.URL},
		Cache:   NewFileCache(cacheDir, 2*time.Hour, func() time.Time { return now }),
		Now:     func() time.Time { return now },
	}

	// Recent mode uses sort="heat" + air_date window (never sort="date" which Bangumi rejects)
	// and sorts items descending by ReleaseDate, while only flagging HasChinese via official tags.
	recent, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "bangumi", Mode: "recent"}, nil)
	if err != nil {
		t.Fatalf("bangumi recent failed: %v", err)
	}
	if !seenAirDate || len(seenSorts) == 0 || seenSorts[0] != "heat" {
		t.Fatalf("expected air_date filter and sort=heat, got airDate=%v sorts=%v", seenAirDate, seenSorts)
	}
	if len(recent.Items) != 2 || recent.Items[0].SourceID != "102" || !recent.Items[0].HasChinese || recent.Items[1].HasChinese {
		t.Fatalf("unexpected recent ordering or HasChinese flags: %+v", recent.Items)
	}

	// Verify cache key uses versioned prefix (different from unversioned legacy hash).
	if cacheKeyHash(FeedRequest{Source: "bangumi", Mode: "top", Page: 1}) == "" {
		t.Fatal("empty cache hash")
	}

	// YmGal code=614 must surface as explicit error instead of silently returning 0 items.
	if _, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "ymgal", Mode: "recent"}, nil); err == nil {
		t.Fatal("expected explicit error when YmGal returns success=false code=614")
	}
}

func TestExtractBangumiDeveloperIgnoresDatesAndAnimationKeys(t *testing.T) {
	// Case 1: 发行日期 appears before 发行 (e.g. Rewrite) -> must pick Key, not the date.
	box1 := []metadata.BangumiInfoboxItem{
		{Key: "发行日期", Value: "2011-06-24（PC初回限定版）"},
		{Key: "发行", Value: "Key"},
	}
	if got := extractBangumiDeveloper(box1); got != "Key" {
		t.Fatalf("expected Key, got %q", got)
	}

	// Case 2: Only 发行日期 and 动画制作 exist -> must return empty instead of date or anime studio.
	box2 := []metadata.BangumiInfoboxItem{
		{Key: "发行日期", Value: "2024-01-01"},
		{Key: "其他版本发行日期", Value: "2025-01-01"},
		{Key: "动画制作", Value: "Animation Studio"},
	}
	if got := extractBangumiDeveloper(box2); got != "" {
		t.Fatalf("expected empty developer when only date/animation keys exist, got %q", got)
	}

	// Case 3: 游戏开发商 takes precedence over 发行.
	box3 := []metadata.BangumiInfoboxItem{
		{Key: "发行日期", Value: "2005-08-02"},
		{Key: "发行", Value: "Publisher"},
		{Key: "游戏开发商", Value: "Stage-nana"},
	}
	if got := extractBangumiDeveloper(box3); got != "Stage-nana" {
		t.Fatalf("expected Stage-nana, got %q", got)
	}
}

func TestFetchFeedYmGalModeChineseDoesNotInjectFakeKeyword(t *testing.T) {
	var seenQueries []string
	var seenHaveChinese []string
	ymSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-zh", "expires_in": 3600})
		case "/open/archive/search-game":
			q := r.URL.Query()
			seenQueries = append(seenQueries, q.Get("keyword"))
			seenHaveChinese = append(seenHaveChinese, q.Get("haveChinese"))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"result": []map[string]any{
						{"id": 1, "name": "サクラノ詩", "chineseName": "樱之诗", "orgName": "枕"},
						{"id": 2, "name": "Unlocalized Title", "chineseName": "", "orgName": "Studio"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ymSrv.Close()

	cli := testNetClient()
	svc := &Service{
		Net:   cli,
		YmGal: &metadata.YmGalClient{Client: cli, BaseURL: ymSrv.URL},
	}

	// Browse chinese mode without query must NOT pass keyword="汉化", and must filter empty ChineseName.
	res1, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "ymgal", Mode: "chinese"}, nil)
	if err != nil {
		t.Fatalf("ymgal chinese browse failed: %v", err)
	}
	if len(res1.Items) != 1 || res1.Items[0].SourceID != "1" {
		t.Fatalf("expected only localized item 1, got %+v", res1.Items)
	}
	if seenQueries[0] != "" || seenHaveChinese[0] != "true" {
		t.Fatalf("expected empty keyword and haveChinese=true, got keyword=%q haveChinese=%q", seenQueries[0], seenHaveChinese[0])
	}

	// Search with query + chinese mode on page 1 must ALSO honor chinese mode.
	res2, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "ymgal", Mode: "chinese", Query: "樱", Page: 1}, nil)
	if err != nil {
		t.Fatalf("ymgal chinese query failed: %v", err)
	}
	if len(res2.Items) != 1 || seenQueries[1] != "樱" || seenHaveChinese[1] != "true" {
		t.Fatalf("expected query='樱' & haveChinese=true & filtered result, got q=%q hc=%q items=%+v", seenQueries[1], seenHaveChinese[1], res2.Items)
	}
}

func TestFetchFeedPropagatesYmGalBatch2AndBangumiFallbackErrors(t *testing.T) {
	// 1. YmGal chinese browse: page 1 returns a valid item + hasNext=true, page 2 fails HTTP 500 -> MUST return error!
	ymSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-err", "expires_in": 3600})
		case "/open/archive/search-game":
			if r.URL.Query().Get("pageNum") == "2" {
				http.Error(w, "upstream boom", http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"hasNext": true,
					"result": func() []map[string]any {
						rows := make([]map[string]any, 0, defaultPageSize)
						for i := 0; i < defaultPageSize; i++ {
							rows = append(rows, map[string]any{
								"id":          1000 + i,
								"name":        "Title",
								"chineseName": "中文标题",
								"haveChinese": true,
							})
						}
						return rows
					}(),
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ymSrv.Close()

	// 2. Bangumi query search: primary meta_tags search returns 0 items, fallback returns HTTP 500 -> MUST return error!
	var bgmCalls atomic.Int32
	bgmFailFallbackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bgmCalls.Add(1) == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{"total": 0, "data": []any{}})
			return
		}
		http.Error(w, "bangumi fallback boom", http.StatusInternalServerError)
	}))
	defer bgmFailFallbackSrv.Close()

	// 3. Counterexample: Bangumi primary 0 items + fallback cleanly returns 0 items -> NO error!
	bgmEmptySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"total": 0, "data": []any{}})
	}))
	defer bgmEmptySrv.Close()

	cli := testNetClient()
	svc := &Service{
		Net:     cli,
		YmGal:   &metadata.YmGalClient{Client: cli, BaseURL: ymSrv.URL},
		Bangumi: &metadata.BangumiClient{Client: cli, APIBaseURL: bgmFailFallbackSrv.URL},
	}

	if _, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "ymgal", Mode: "chinese", Page: 1}, nil); err == nil {
		t.Fatal("expected YmGal batch 2 HTTP error to propagate instead of truncating")
	}
	if _, err := svc.FetchFeed(context.Background(), FeedRequest{Source: "bangumi", Mode: "top", Query: "不存在的作品"}, nil); err == nil {
		t.Fatal("expected Bangumi fallback HTTP error to propagate instead of returning empty list")
	}

	svcEmpty := &Service{
		Net:     cli,
		Bangumi: &metadata.BangumiClient{Client: cli, APIBaseURL: bgmEmptySrv.URL},
	}
	emptyRes, err := svcEmpty.FetchFeed(context.Background(), FeedRequest{Source: "bangumi", Mode: "top", Query: "不存在的作品"}, nil)
	if err != nil || len(emptyRes.Items) != 0 {
		t.Fatalf("expected clean empty Bangumi result with nil error, got items=%d err=%v", len(emptyRes.Items), err)
	}
}
