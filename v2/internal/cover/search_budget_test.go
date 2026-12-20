package cover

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

func TestLandscapeAcceptsYmGalAndSteamHeadersRejectsTiny(t *testing.T) {
	if !IsLandscapeCoverDimensions(460, 215) {
		t.Fatal("460x215 YmGal mainImg / Steam header.jpg must be eligible")
	}
	if IsLandscapeCoverDimensions(400, 200) {
		t.Fatal("400x200 tiny thumbnail must remain rejected")
	}
	if CoverCacheVersion < 9 {
		t.Fatalf("expected CoverCacheVersion >= 9, got %d", CoverCacheVersion)
	}
	now := time.Now()
	for _, oldVer := range []int{7, 8} {
		stale := FilterCachedCandidates(&CachedPayload{
			Version:    oldVer,
			UpdatedAt:  now.Format(time.RFC3339),
			Candidates: []domain.CoverCandidate{{ID: "old", Path: "old.png"}},
		}, now, func(string) bool { return true })
		if len(stale) != 0 {
			t.Fatalf("expected v%d cache invalidated under v%d, got %+v", oldVer, CoverCacheVersion, stale)
		}
	}
}

func TestCoverTitleQueriesAndKanjiSimilarity(t *testing.T) {
	qs := coverTitleQueries(domain.Game{Title: "月姬 -A piece of blue glass moon-"}, 8)
	wantPresent := map[string]bool{
		"月姬 -A piece of blue glass moon-": false,
		"月姬":                            false,
		"A piece of blue glass moon":    false,
	}
	for _, q := range qs {
		if _, ok := wantPresent[q]; ok {
			wantPresent[q] = true
		}
	}
	for k, seen := range wantPresent {
		if !seen {
			t.Fatalf("expected query %q in %#v", k, qs)
		}
	}

	dracu := coverTitleQueries(domain.Game{Title: "DRACU-RIOT!"}, 8)
	for _, q := range dracu {
		if strings.EqualFold(q, "dracu") || strings.EqualFold(q, "riot") {
			t.Fatalf("hyphenated single token DRACU-RIOT! should not split: %#v", dracu)
		}
	}

	if s := coverTitleSimilarity("月姬", "月姫"); s < 0.99 {
		t.Fatalf("expected simplified/kyujitai 月姬 vs 月姫 similarity ~1.0, got %.2f", s)
	}
	if s := coverTitleSimilarity("樱之刻", "桜之刻"); s < 0.99 {
		t.Fatalf("expected 樱之刻 vs 桜之刻 similarity ~1.0, got %.2f", s)
	}
	if s := coverTitleSimilarity("月姬 -A piece of blue glass moon-", "月姫 PLUS-DISC"); IsReliableCommunityTitleMatch(s) {
		t.Fatalf("unrelated expansion 月姫 PLUS-DISC must not reliably match 月姬 -A piece of blue glass moon-, got %.2f", s)
	}
}

func TestOrchestratorBudgetIsolatesSlowSourcesAnd2DFanHTMLFallback(t *testing.T) {
	shotPNG := makePNGBytes(1920, 1080)
	ymgalPNG := makePNGBytes(460, 215)
	twoDFanPNG := makePNGBytes(1280, 720)

	var lzacgSlowHits atomic.Int32
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/dlsite/"):
			// Simulate blackholed / hanging DLsite endpoint.
			select {
			case <-r.Context().Done():
				return
			case <-time.After(4 * time.Second):
				w.WriteHeader(http.StatusGatewayTimeout)
			}
		case r.URL.Path == "/2dfan/subjects/search.json":
			accept := r.Header.Get("Accept")
			if accept == "application/json" {
				w.WriteHeader(http.StatusNotAcceptable)
				return
			}
			_, _ = w.Write([]byte(`<html><body><a href="/subjects/3193">月姫</a></body></html>`))
		case r.URL.Path == "/2dfan/subjects/3193" || r.URL.Path == "/subjects/3193":
			_, _ = w.Write([]byte(`<html><head><meta property="og:image" content="` + srvURL + `/img/2dfan_kv.png"></head></html>`))
		case r.URL.Path == "/img/2dfan_kv.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(twoDFanPNG)
		case r.URL.Path == "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
		case r.URL.Path == "/open/archive/search-game":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"result": []map[string]any{{
						"id": 25412, "name": "月姫 -A piece of blue glass moon-", "chineseName": "月姬 Remake",
						"mainImg": srvURL + "/img/ymgal.png",
					}},
				},
			})
		case r.URL.Path == "/open/archive":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"game": map[string]any{
						"gid": 25412, "name": "月姫 -A piece of blue glass moon-", "chineseName": "月姬 Remake",
						"mainImg": srvURL + "/img/ymgal.png",
					},
				},
			})
		case r.URL.Path == "/img/ymgal.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(ymgalPNG)
		case r.URL.Path == "/kana/vn":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{{
					"id":       "v17909",
					"title":    "Tsukihime -A piece of blue glass moon-",
					"alttitle": "月姫 -A piece of blue glass moon-",
					"titles": []map[string]any{
						{"title": "月姬 -A piece of blue glass moon-", "lang": "zh-Hans"},
					},
					"screenshots": []map[string]any{
						{"url": srvURL + "/img/vndb1.png"},
						{"url": srvURL + "/img/vndb2.png"},
						{"url": srvURL + "/img/vndb3.png"},
					},
				}},
			})
		case strings.HasPrefix(r.URL.Path, "/img/vndb"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(shotPNG)
		case strings.HasPrefix(r.URL.Path, "/lzacg/"):
			if strings.Contains(r.URL.RawQuery, "Tsukihime") {
				lzacgSlowHits.Add(1)
			}
			_, _ = w.Write([]byte(`<html></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	nc := netclient.NewClient(netclient.Config{Version: "test", DefaultTimeout: 2 * time.Second})
	orch := &Orchestrator{
		Client:                 nc,
		Cache:                  &CacheStore{Root: t.TempDir()},
		YmGal:                  &YmGalCoverSource{Client: nc, YmGal: &metadata.YmGalClient{Client: nc, BaseURL: srv.URL}},
		VNDB:                   &VNDBCoverSource{Client: nc, VNDB: &metadata.VNDBClient{Client: nc, BaseURL: srv.URL}},
		Community:              &CommunityCoverSource{Client: nc, VNDB: &metadata.VNDBClient{Client: nc, BaseURL: srv.URL}, DLsiteBaseURL: srv.URL + "/dlsite", TwoDFanBaseURL: srv.URL + "/2dfan", LzacgBaseURL: srv.URL + "/lzacg"},
		OverallTimeout:         900 * time.Millisecond,
		CoreSourceTimeout:      600 * time.Millisecond,
		CommunitySourceTimeout: 250 * time.Millisecond,
		Phase2MaxTimeout:       200 * time.Millisecond,
	}

	start := time.Now()
	cands, err := orch.FindCandidates(
		context.Background(),
		domain.Game{ID: "g-tsuki", Title: "月姬 -A piece of blue glass moon-"},
		domain.ProviderSettings{Disabled: []string{"steam", "steamgriddb", "bangumi"}},
		SearchOptions{ForceRefresh: true},
	)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("FindCandidates failed despite fast sources: %v", err)
	}
	if elapsed >= 1200*time.Millisecond {
		t.Fatalf("expected hanging DLsite isolated under budget (<1.2s), took %v", elapsed)
	}

	var gotVNDB, gotYmGal, got2DFan bool
	for _, c := range cands {
		switch c.Source {
		case "VNDB截图":
			gotVNDB = true
		case "月幕主图":
			gotYmGal = true
		case "2DFan":
			got2DFan = true
		}
	}
	if !gotVNDB || !gotYmGal || !got2DFan {
		t.Fatalf("expected VNDB + YmGal (460x215) + 2DFan (HTML fallback) candidates, got %+v", cands)
	}
	if lzacgSlowHits.Load() != 0 {
		t.Fatalf("expected Phase 2 skipped when >=3 strong 1920x1080 candidates already returned")
	}
}

func TestBangumiRejectsShortQueryFalseMatchAndAdsFiltered(t *testing.T) {
	heroPNG := makePNGBytes(1280, 720)
	var adHits atomic.Int32
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/subject_search/"):
			if strings.Contains(r.URL.Path, "ATRI") {
				_, _ = w.Write([]byte(`<ul>
					<li id="item_647099"><a href="/subject/647099" class="l">Atrius Star</a><img src="` + srvURL + `/img/wrong.png" class="cover"></li>
					<li id="item_292970"><a href="/subject/292970" class="l">ATRI -My Dear Moments-</a><img src="` + srvURL + `/img/atri.png" class="cover"></li>
				</ul>`))
				return
			}
			_, _ = w.Write([]byte(`<ul></ul>`))
		case r.URL.Path == "/img/atri.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroPNG)
		case r.URL.Path == "/img/wrong.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroPNG)
		case r.URL.Path == "/2dfan/subjects/search.json":
			_, _ = w.Write([]byte(`<html><body><a href="/subjects/8641">ATRI -My Dear Moments-</a></body></html>`))
		case r.URL.Path == "/subjects/8641" || r.URL.Path == "/2dfan/subjects/8641":
			_, _ = w.Write([]byte(`<html><body>
				<img src="https://img.achost.top/uploads/ads/1920_top_ad.jpg">
				<img src="` + srvURL + `/img/2dfan_atri.png">
			</body></html>`))
		case r.URL.Path == "/img/2dfan_atri.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroPNG)
		case strings.Contains(r.URL.Path, "/uploads/ads/"):
			adHits.Add(1)
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	// 1. ExtractHTMLImageURLs must drop /uploads/ads/... even if filename contains 1920/top.
	extracted := ExtractHTMLImageURLs(`<img src="https://img.achost.top/uploads/ads/1920_top_ad.jpg"><img src="`+srvURL+`/img/2dfan_atri.png">`, srvURL+"/subjects/8641")
	if len(extracted) != 1 || extracted[0] != srvURL+"/img/2dfan_atri.png" {
		t.Fatalf("expected ad image filtered from extracted URLs, got %#v", extracted)
	}

	// 2. Bangumi must reject "Atrius Star" when searching game "ATRI -My Dear Moments-" (even on shortened query "ATRI").
	nc := netclient.NewClient(netclient.Config{Version: "test", DefaultTimeout: 2 * time.Second})
	orch := &Orchestrator{
		Client:    nc,
		Cache:     &CacheStore{Root: t.TempDir()},
		Bangumi:   &BangumiCoverSource{Bangumi: &metadata.BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL}},
		Community: &CommunityCoverSource{
			Client:         nc,
			TwoDFanBaseURL: srv.URL + "/2dfan",
			DLsiteBaseURL:  srv.URL + "/dlsite",
			LzacgBaseURL:   srv.URL + "/lzacg",
		},
	}
	cands, err := orch.FindCandidates(
		context.Background(),
		domain.Game{ID: "g-atri", Title: "ATRI -My Dear Moments-"},
		domain.ProviderSettings{Disabled: []string{"steam", "steamgriddb", "ymgal", "vndb"}},
		SearchOptions{ForceRefresh: true},
	)
	if err != nil {
		t.Fatalf("FindCandidates failed: %v", err)
	}
	for _, c := range cands {
		if strings.Contains(c.Reason, "Atrius Star") || strings.Contains(c.Reason, "647099") {
			t.Fatalf("Bangumi false match Atrius Star leaked into candidates: %+v", c)
		}
	}
	if adHits.Load() != 0 {
		t.Fatalf("expected 0 ad image downloads, got %d", adHits.Load())
	}
}

