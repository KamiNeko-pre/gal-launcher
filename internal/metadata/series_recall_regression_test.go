package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestSeriesEditionSimilarityAndWikiScoreAndBulkSafety(t *testing.T) {
	// 1. Unnumbered series query matches numbered installments below AutoApplyConfidence.
	seriesPairs := []struct {
		query string
		title string
	}{
		{"猫娘乐园", "猫娘乐园 Vol.0"},
		{"猫娘乐园", "猫娘乐园 Vol.1"},
		{"猫娘乐园", "猫娘乐园 Vol.4"},
		{"ネコぱら", "ネコぱら vol.1 ソレイユ開店しました！"},
		{"NEKOPARA", "NEKOPARA Vol. 1"},
		{"苍之彼方的四重奏", "苍之彼方的四重奏 EXTRA1"},
		{"苍之彼方的四重奏", "苍之彼方的四重奏 EXTRA2"},
		{"白色相簿", "白色相簿2"},
		{"9-nine-", "9-nine-ここのつここのかここのいろ"},
		{"9-nine-", "9-nine-そらいろそらうたそらのおと"},
		{"9-nine-", "9-nine- Episode 1"},
		{"9-nine-", "9-nine- Episode 2"},
	}
	for _, tc := range seriesPairs {
		s := Similarity(tc.query, tc.title)
		if s < 0.5 || s > seriesEditionMatchCap {
			t.Fatalf("Similarity(%q, %q) = %.3f, want in [0.5, %.2f]", tc.query, tc.title, s, seriesEditionMatchCap)
		}
	}

	// 2. Explicit edition conflicts or missing required editions must strictly score 0.
	rejectPairs := []struct {
		query string
		title string
	}{
		{"NEKOPARA Vol.1", "NEKOPARA Vol.2"},
		{"NEKOPARA Vol.1", "NEKOPARA Extra"},
		{"猫娘乐园 Vol.1", "猫娘乐园 Vol.4"},
		{"白色相簿2", "白色相簿"},
		{"苍之彼方的四重奏 EXTRA1", "苍之彼方的四重奏 EXTRA2"},
		{"苍之彼方的四重奏 EXTRA1", "苍之彼方的四重奏"},
		{"9-nine- Episode 1", "9-nine- Episode 2"},
		{"9-nine- Episode 1", "9-nine-"},
	}
	for _, tc := range rejectPairs {
		if s := Similarity(tc.query, tc.title); s != 0 {
			t.Fatalf("expected conflicting edition Similarity(%q, %q) = 0, got %.3f", tc.query, tc.title, s)
		}
	}

	// 3. wikiTitleScore uses the same edition compatibility and cap rules.
	if ws := wikiTitleScore("猫娘乐园", []string{"猫娘乐园 Vol.1"}); ws < 0.5 || ws > seriesEditionMatchCap {
		t.Fatalf("wikiTitleScore generic series = %.3f, want in [0.5, %.2f]", ws, seriesEditionMatchCap)
	}
	if ws := wikiTitleScore("猫娘乐园 Vol.1", []string{"猫娘乐园 Vol.2"}); ws != 0 {
		t.Fatalf("expected wikiTitleScore conflicting volume = 0, got %.3f", ws)
	}
	if ws := wikiTitleScore("猫娘乐园 Vol.1", []string{"猫娘乐园"}); ws != 0 {
		t.Fatalf("expected wikiTitleScore missing required volume = 0, got %.3f", ws)
	}
	if ws := wikiTitleScore("猫娘乐园 Vol.1", []string{"猫娘乐园 Vol.1"}); ws != 1 {
		t.Fatalf("expected wikiTitleScore exact volume = 1, got %.3f", ws)
	}

	// 4. ClassifyBulkCandidates must route series searches to review, while
	//    still auto-applying an exact unnumbered base title when it clearly leads.
	singleVolumeForGeneric := ClassifyBulkCandidates([]domain.MetadataCandidate{
		{Source: "vndb", SourceID: "v1", Title: "NEKOPARA Vol. 1", Confidence: Similarity("NEKOPARA", "NEKOPARA Vol. 1")},
	})
	if singleVolumeForGeneric.Kind != "review" {
		t.Fatalf("unnumbered query with single numbered candidate must enter review, got %+v", singleVolumeForGeneric)
	}

	aokanaSeries := ClassifyBulkCandidates([]domain.MetadataCandidate{
		{Source: "vndb", SourceID: "v1", Title: "苍之彼方的四重奏 EXTRA1", Confidence: Similarity("苍之彼方的四重奏", "苍之彼方的四重奏 EXTRA1")},
		{Source: "vndb", SourceID: "v2", Title: "苍之彼方的四重奏 EXTRA2", Confidence: Similarity("苍之彼方的四重奏", "苍之彼方的四重奏 EXTRA2")},
	})
	if aokanaSeries.Kind != "review" || len(aokanaSeries.Candidates) != 2 {
		t.Fatalf("expected EXTRA1/EXTRA2 series candidates in review, got %+v", aokanaSeries)
	}

	aokanaExactBase := ClassifyBulkCandidates([]domain.MetadataCandidate{
		{Source: "vndb", SourceID: "v0", Title: "苍之彼方的四重奏", Confidence: Similarity("苍之彼方的四重奏", "苍之彼方的四重奏")},
		{Source: "vndb", SourceID: "v1", Title: "苍之彼方的四重奏 EXTRA1", Confidence: Similarity("苍之彼方的四重奏", "苍之彼方的四重奏 EXTRA1")},
		{Source: "vndb", SourceID: "v2", Title: "苍之彼方的四重奏 EXTRA2", Confidence: Similarity("苍之彼方的四重奏", "苍之彼方的四重奏 EXTRA2")},
	})
	if aokanaExactBase.Kind != "apply" || len(aokanaExactBase.Candidates) != 1 || aokanaExactBase.Candidates[0].SourceID != "v0" {
		t.Fatalf("expected exact unnumbered base title to auto-apply over EXTRA1/2, got %+v", aokanaExactBase)
	}

	nineSeries := ClassifyBulkCandidates([]domain.MetadataCandidate{
		{Source: "bangumi", SourceID: "1", Title: "9-nine-ここのつここのかここのいろ", Confidence: Similarity("9-nine-", "9-nine-ここのつここのかここのいろ")},
		{Source: "bangumi", SourceID: "2", Title: "9-nine-そらいろそらうたそらのおと", Confidence: Similarity("9-nine-", "9-nine-そらいろそらうたそらのおと")},
		{Source: "bangumi", SourceID: "3", Title: "9-nine- Episode 1", Confidence: Similarity("9-nine-", "9-nine- Episode 1")},
		{Source: "bangumi", SourceID: "4", Title: "9-nine- Episode 2", Confidence: Similarity("9-nine-", "9-nine- Episode 2")},
	})
	if nineSeries.Kind != "review" {
		t.Fatalf("expected 9-nine- series to enter review, got %+v", nineSeries)
	}
}

func TestVNDBResultsLimitAndSeriesMultiSourceRecall(t *testing.T) {
	var seenVNDBResults atomic.Int32
	var bangumiLegacyHits atomic.Int32

	vndbSeries := []map[string]any{
		{"id": "v16000", "title": "NEKOPARA Vol. 1", "titles": []map[string]any{{"lang": "ja", "main": true, "title": "ネコぱら vol.1 ソレイユ開店しました！"}, {"lang": "zh-Hans", "title": "猫娘乐园 Vol.1"}}},
		{"id": "v17763", "title": "NEKOPARA Vol. 0", "titles": []map[string]any{{"lang": "ja", "main": true, "title": "ネコぱら vol.0 水無月ネコたちの日常！"}, {"lang": "zh-Hans", "title": "猫娘乐园 Vol.0"}}},
		{"id": "v18713", "title": "NEKOPARA Vol. 2", "titles": []map[string]any{{"lang": "ja", "main": true, "title": "ネコぱら vol.2 姉妹ネコのシュクレ"}, {"lang": "zh-Hans", "title": "猫娘乐园 Vol.2"}}},
		{"id": "v19385", "title": "NEKOPARA Vol. 3", "titles": []map[string]any{{"lang": "ja", "main": true, "title": "ネコぱら vol.3 ネコたちのアロマティゼ"}, {"lang": "zh-Hans", "title": "猫娘乐园 Vol.3"}}},
		{"id": "v26052", "title": "NEKOPARA Vol. 4", "titles": []map[string]any{{"lang": "ja", "main": true, "title": "ネコぱら vol.4 ネコとパティシエのノエル"}, {"lang": "zh-Hans", "title": "猫娘乐园 Vol.4"}}},
		{"id": "v24705", "title": "NEKOPARA Extra", "titles": []map[string]any{{"lang": "ja", "main": true, "title": "ネコぱら Extra 仔ネコの日の約束"}, {"lang": "zh-Hans", "title": "猫娘乐园 Extra 小猫之日的约定"}}},
		{"id": "v32999", "title": "NEKOPARA After", "titles": []map[string]any{{"lang": "ja", "main": true, "title": "ネコぱら After ラ・ヴレ・ファミーユ"}, {"lang": "zh-Hans", "title": "猫娘乐园 After"}}},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/kana/vn":
			var req struct {
				Results int `json:"results"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			seenVNDBResults.Store(int32(req.Results))
			end := req.Results
			if end > len(vndbSeries) {
				end = len(vndbSeries)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": vndbSeries[:end]})

		case r.URL.Path == "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})

		case r.URL.Path == "/open/archive/search-game":
			// Simulate front-ranked Chinese source returning only 1 exact-title OVA/bundle hit (>= 0.92).
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"result": []map[string]any{
						{"id": 9001, "name": "猫娘乐园", "chineseName": "猫娘乐园"},
					},
				},
			})

		case r.URL.Path == "/v0/search/subjects":
			// Simulate unauthenticated Bangumi v0 omitting R18 Vol.1~Vol.4 and returning only Extra.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 248000, "name": "ネコぱら Extra", "name_cn": "猫娘乐园 Extra 小猫之日的约定", "summary": "v0 summary"},
				},
			})

		case strings.HasPrefix(r.URL.Path, "/search/subject/"):
			bangumiLegacyHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": 6,
				"list": []map[string]any{
					{"id": 248000, "name": "ネコぱら Extra", "name_cn": "猫娘乐园 Extra 小猫之日的约定"},
					{"id": 110000, "name": "ネコぱら vol.0", "name_cn": "猫娘乐园 Vol.0"},
					{"id": 110001, "name": "ネコぱら vol.1", "name_cn": "猫娘乐园 Vol.1"},
					{"id": 110002, "name": "ネコぱら vol.2", "name_cn": "猫娘乐园 Vol.2"},
					{"id": 110003, "name": "ネコぱら vol.3", "name_cn": "猫娘乐园 Vol.3"},
					{"id": 110004, "name": "ネコぱら vol.4", "name_cn": "猫娘乐园 Vol.4"},
				},
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	svc := &Service{
		VNDB:    &VNDBClient{Client: nc, BaseURL: srv.URL},
		YmGal:   &YmGalClient{Client: nc, BaseURL: srv.URL},
		Bangumi: &BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL},
	}

	// 1. VNDB sends results=12 (maxSearchCandidates) and returns all 7 NEKOPARA entries without truncation.
	vndbOnly := domain.ProviderSettings{Disabled: []string{"ymgal", "bangumi", "steam", "community", "steamgriddb"}}
	nekoparaCands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "NEKOPARA"}, "NEKOPARA", vndbOnly)
	if err != nil {
		t.Fatalf("VNDB NEKOPARA search failed: %v", err)
	}
	if seenVNDBResults.Load() != maxSearchCandidates {
		t.Fatalf("expected VNDB Results=%d, got %d", maxSearchCandidates, seenVNDBResults.Load())
	}
	if len(nekoparaCands) != 7 {
		t.Fatalf("expected all 7 NEKOPARA VNDB entries, got %d: %+v", len(nekoparaCands), nekoparaCands)
	}
	if bulk := ClassifyBulkCandidates(nekoparaCands); bulk.Kind != "review" {
		t.Fatalf("expected generic NEKOPARA search to classify as review, got %+v", bulk)
	}

	// 2. Explicit "NEKOPARA Vol.1" must still isolate Vol.1 and auto-apply it.
	vol1Cands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "NEKOPARA Vol.1"}, "NEKOPARA Vol.1", vndbOnly)
	if err != nil {
		t.Fatalf("VNDB Vol.1 search failed: %v", err)
	}
	if len(vol1Cands) != 1 || vol1Cands[0].SourceID != "v16000" {
		t.Fatalf("expected only Vol.1 (v16000), got %+v", vol1Cands)
	}
	if bulk := ClassifyBulkCandidates(vol1Cands); bulk.Kind != "apply" || bulk.Candidates[0].SourceID != "v16000" {
		t.Fatalf("expected explicit Vol.1 to auto-apply v16000, got %+v", bulk)
	}

	// 3. With YmGal (single 1.0 hit) + Bangumi enabled, searching "猫娘乐园"
	//    must NOT short-circuit at YmGal and MUST reach Bangumi legacy to recall Vol.0~4 + Extra.
	ymgalAndBangumi := domain.ProviderSettings{
		Priority: map[string]int{"ymgal": 1, "bangumi": 2},
		Disabled: []string{"vndb", "steam", "community", "steamgriddb"},
	}
	seriesCands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "猫娘乐园"}, "猫娘乐园", ymgalAndBangumi)
	if err != nil {
		t.Fatalf("multi-source 猫娘乐园 search failed: %v", err)
	}
	if bangumiLegacyHits.Load() == 0 {
		t.Fatal("expected Bangumi SearchLegacyItems fallback to be called")
	}
	seenBangumi := make(map[string]bool)
	extraCount := 0
	for _, c := range seriesCands {
		if c.Confidence < 0 || c.Confidence > 1 {
			t.Fatalf("candidate confidence out of [0,1]: %+v", c)
		}
		if c.Source == "bangumi" {
			seenBangumi[c.SourceID] = true
			if c.SourceID == "248000" {
				extraCount++
				if c.DescriptionPreview != "v0 summary" {
					t.Fatalf("expected deduplicated Bangumi Extra to retain v0 summary, got %+v", c)
				}
			}
		}
	}
	if extraCount != 1 {
		t.Fatalf("expected deduplicated Bangumi Extra count=1, got %d", extraCount)
	}
	for _, wantID := range []string{"110000", "110001", "110002", "110003", "110004", "248000"} {
		if !seenBangumi[wantID] {
			t.Fatalf("expected Bangumi series ID %s in %+v", wantID, seriesCands)
		}
	}

	// 4. With all 3 core sources (VNDB + YmGal + Bangumi) enabled, both VNDB and Bangumi
	//    contribute series candidates without VNDB/YmGal short-circuiting Bangumi.
	allMain := domain.ProviderSettings{
		Priority: map[string]int{"vndb": 1, "ymgal": 2, "bangumi": 3},
		Disabled: []string{"steam", "community", "steamgriddb"},
	}
	combinedCands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "猫娘乐园"}, "猫娘乐园", allMain)
	if err != nil {
		t.Fatalf("combined VNDB+YmGal+Bangumi 猫娘乐园 search failed: %v", err)
	}
	hasVNDB, hasBangumi := false, false
	for _, c := range combinedCands {
		if c.Source == "vndb" {
			hasVNDB = true
		}
		if c.Source == "bangumi" {
			hasBangumi = true
		}
	}
	if !hasVNDB || !hasBangumi {
		t.Fatalf("expected both VNDB and Bangumi candidates in combined result, got %+v", combinedCands)
	}
}

func TestBangumiV0ErrorFallbackAndErrorSemantics(t *testing.T) {
	var failBoth atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v0/search/subjects":
			w.WriteHeader(http.StatusInternalServerError)
		case strings.HasPrefix(r.URL.Path, "/search/subject/"):
			if failBoth.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			q, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/search/subject/"))
			if strings.Contains(q, "苍之彼方的四重奏") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": 3,
					"list": []map[string]any{
						{"id": 50001, "name": "蒼の彼方のフォーリズム", "name_cn": "苍之彼方的四重奏", "summary": "本篇简介"},
						{"id": 50002, "name": "蒼の彼方のフォーリズム EXTRA1", "name_cn": "苍之彼方的四重奏 EXTRA1"},
						{"id": 50003, "name": "蒼の彼方のフォーリズム EXTRA2", "name_cn": "苍之彼方的四重奏 EXTRA2"},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": 0, "list": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	svc := &Service{
		Bangumi: &BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL},
	}
	bgmOnly := domain.ProviderSettings{Disabled: []string{"vndb", "ymgal", "steam", "community", "steamgriddb"}}

	cands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "苍之彼方的四重奏"}, "苍之彼方的四重奏", bgmOnly)
	if err != nil {
		t.Fatalf("expected legacy fallback to recover from v0 500 error, got err=%v", err)
	}
	if len(cands) != 3 || cands[0].SourceID != "50001" || cands[0].Confidence != 1 {
		t.Fatalf("unexpected legacy-recovered candidates: %+v", cands)
	}

	failBoth.Store(true)
	_, err = svc.SearchCandidates(context.Background(), domain.Game{Title: "苍之彼方的四重奏"}, "苍之彼方的四重奏", bgmOnly)
	if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNetwork {
		t.Fatalf("expected ErrNetwork when both v0 and legacy fail, got err=%v code=%v", err, code)
	}
}

func TestServiceEarlyExitHonorsChineseSourcesBeforeTrailingProviders(t *testing.T) {
	var vndbHits, ymgalHits, bangumiHits, steamHits, wikiHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/kana/vn":
			vndbHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"id": "v777", "title": "Single Exact Title"},
				},
			})
		case r.URL.Path == "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
		case r.URL.Path == "/open/archive/search-game":
			ymgalHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"result": []map[string]any{
						{"id": 777, "name": "Single Exact Title", "chineseName": "Single Exact Title"},
					},
				},
			})
		case r.URL.Path == "/v0/search/subjects":
			bangumiHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 1777, "name": "Single Exact Title", "name_cn": "Single Exact Title"},
				},
			})
		case r.URL.Path == "/api/storesearch/":
			steamHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
		case strings.HasPrefix(r.URL.Path, "/wp-json/wp/v2/search"):
			wikiHits.Add(1)
			_ = json.NewEncoder(w).Encode([]any{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	svc := &Service{
		VNDB:        &VNDBClient{Client: nc, BaseURL: srv.URL},
		YmGal:       &YmGalClient{Client: nc, BaseURL: srv.URL},
		Bangumi:     &BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL},
		Steam:       &SteamClient{Client: nc, StoreBaseURL: srv.URL, CDNBaseURL: srv.URL},
		GalgameWiki: &GalgameWikiClient{Client: nc, BaseURL: srv.URL},
	}

	settings := domain.ProviderSettings{
		Priority: map[string]int{"vndb": 1, "ymgal": 2, "bangumi": 3, "steam": 4, "community": 5},
	}
	cands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "Single Exact Title"}, "Single Exact Title", settings)
	if err != nil || len(cands) < 3 {
		t.Fatalf("expected multi-source exact results, got %+v err=%v", cands, err)
	}
	if vndbHits.Load() == 0 || ymgalHits.Load() == 0 || bangumiHits.Load() == 0 {
		t.Fatalf("expected VNDB + YmGal + Bangumi all queried, got vndb=%d ymgal=%d bangumi=%d",
			vndbHits.Load(), ymgalHits.Load(), bangumiHits.Load())
	}
	if steamHits.Load() != 0 || wikiHits.Load() != 0 {
		t.Fatalf("expected early exit before trailing Steam/Wiki, got steam=%d wiki=%d", steamHits.Load(), wikiHits.Load())
	}
}

func TestBangumiLookupRatingStrictEditionRejectsSequelAndPlus(t *testing.T) {
	var seenLegacyMaxResults string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v0/search/subjects":
			var req struct {
				Keyword string `json:"keyword"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			switch {
			case strings.Contains(req.Keyword, "白色相簿"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{
						{"id": 2002, "name": "WHITE ALBUM2", "name_cn": "白色相簿2", "rating": map[string]any{"score": 9.1, "total": 5000}},
					},
				})
			case strings.Contains(req.Keyword, "甜蜜女友"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{
						{"id": 3002, "name": "アマカノ2+", "name_cn": "甜蜜女友2+", "rating": map[string]any{"score": 8.5, "total": 5000}},
					},
				})
			case strings.Contains(req.Keyword, "苍之彼方"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{
						{"id": 4001, "name": "蒼の彼方のフォーリズム EXTRA1", "name_cn": "苍之彼方的四重奏 EXTRA1", "rating": map[string]any{"score": 7.6, "total": 5000}},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			}
		case strings.HasPrefix(r.URL.Path, "/search/subject/"):
			seenLegacyMaxResults = r.URL.Query().Get("max_results")
			_ = json.NewEncoder(w).Encode(map[string]any{"results": 0, "list": []any{}})
		case strings.HasPrefix(r.URL.Path, "/subject_search/"):
			_, _ = w.Write([]byte("<html></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	bgm := &BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL}
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	settings := domain.DefaultProviderSettings()

	for _, title := range []string{"白色相簿", "甜蜜女友2", "苍之彼方的四重奏"} {
		patch, _ := bgm.LookupRating(context.Background(), domain.Game{Title: title}, settings, now)
		if patch.BgmRatingStatus == nil || *patch.BgmRatingStatus != domain.BgmRatingNoMatch {
			t.Fatalf("expected LookupRating(%q) = NoMatch when only sequel/FD/Plus exists, got %+v", title, patch)
		}
		if patch.BgmID != nil && *patch.BgmID != 0 {
			t.Fatalf("expected LookupRating(%q) not to bind BgmID, got %d", title, *patch.BgmID)
		}
	}
	if seenLegacyMaxResults != fmt.Sprintf("%d", bangumiLegacyMaxResults) {
		t.Fatalf("expected SearchLegacyItems max_results=%d, got %q", bangumiLegacyMaxResults, seenLegacyMaxResults)
	}
}

func TestFullPoolDoesNotSkipRemainingCoreChineseProvider(t *testing.T) {
	var bangumiHits atomic.Int32
	vndbTwelve := make([]map[string]any, 0, maxSearchCandidates)
	for i := 1; i <= maxSearchCandidates; i++ {
		vndbTwelve = append(vndbTwelve, map[string]any{
			"id":    fmt.Sprintf("v%d", 8000+i),
			"title": fmt.Sprintf("Large Series Vol.%d", i),
		})
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/kana/vn":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": vndbTwelve})
		case r.URL.Path == "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
		case r.URL.Path == "/open/archive/search-game":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"result": []map[string]any{
						{"id": 9100, "name": "Large Series", "chineseName": "Large Series"},
					},
				},
			})
		case r.URL.Path == "/v0/search/subjects":
			bangumiHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": 9200, "name": "Large Series", "name_cn": "Large Series"},
				},
			})
		case strings.HasPrefix(r.URL.Path, "/search/subject/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"results": 0, "list": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	svc := &Service{
		VNDB:    &VNDBClient{Client: nc, BaseURL: srv.URL},
		YmGal:   &YmGalClient{Client: nc, BaseURL: srv.URL},
		Bangumi: &BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL},
	}
	settings := domain.ProviderSettings{
		Priority: map[string]int{"vndb": 1, "ymgal": 2, "bangumi": 3},
		Disabled: []string{"steam", "community", "steamgriddb"},
	}

	cands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "Large Series"}, "Large Series", settings)
	if err != nil {
		t.Fatalf("SearchCandidates failed: %v", err)
	}
	if bangumiHits.Load() == 0 {
		t.Fatal("expected Bangumi still queried even when merged pool reached maxSearchCandidates after VNDB+YmGal")
	}
	foundBangumi := false
	for _, c := range cands {
		if c.Source == "bangumi" && c.SourceID == "9200" {
			foundBangumi = true
		}
	}
	if !foundBangumi {
		t.Fatalf("expected Bangumi exact candidate 9200 in top results, got %+v", cands)
	}
}
