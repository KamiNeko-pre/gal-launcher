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
	"gal-launcher-v2/internal/netclient"
)

func TestParseDirectSourceInput(t *testing.T) {
	cases := []struct {
		input      string
		wantOK     bool
		source     string
		providerID string
		sourceID   string
	}{
		{"v19073", true, "vndb", "vndb", "v19073"},
		{"https://vndb.org/v19073", true, "vndb", "vndb", "v19073"},
		{"bgm:173545", true, "bangumi", "bangumi", "173545"},
		{"https://bgm.tv/subject/173545", true, "bangumi", "bangumi", "173545"},
		{"GA22374", true, "ymgal", "ymgal", "22374"},
		{"https://www.ymgal.games/GA22374", true, "ymgal", "ymgal", "22374"},
		{"steam:1144400", true, "steam", "steam", "1144400"},
		{"https://store.steampowered.com/app/1144400/Senren_Banka/", true, "steam", "steam", "1144400"},
		{"RJ01234567", true, "dlsite", "community", "RJ01234567"},
		{"https://www.dlsite.com/pro/work/=/product_id/VJ01001234.html", true, "dlsite", "community", "VJ01001234"},
		{"千恋万花", false, "", "", ""},
		{"", false, "", "", ""},
	}
	for _, tc := range cases {
		got, ok := ParseDirectSourceInput(tc.input)
		if ok != tc.wantOK {
			t.Fatalf("ParseDirectSourceInput(%q) ok=%v, want %v (got %+v)", tc.input, ok, tc.wantOK, got)
		}
		if ok && (got.Source != tc.source || got.ProviderID != tc.providerID || got.SourceID != tc.sourceID) {
			t.Fatalf("ParseDirectSourceInput(%q) = %+v, want %s/%s/%s", tc.input, got, tc.source, tc.providerID, tc.sourceID)
		}
	}
}

func TestYmGalSearchDirectAndHydrate(t *testing.T) {
	var tokenHits atomic.Int32
	var apiHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			tokenHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok-ymgal-test",
				"expires_in":   3600,
			})
		case "/open/archive/search-game":
			apiHits.Add(1)
			if r.Header.Get("Authorization") != "Bearer tok-ymgal-test" || r.Header.Get("version") != "1" {
				http.Error(w, "missing auth/version", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"result": []map[string]any{{
						"id":          22374,
						"name":        "千恋＊万花",
						"chineseName": "千恋＊万花",
						"mainImg":     "https://cdn.example/senren.jpg",
						"orgName":     "柚子社",
						"releaseDate": "2016-07-29",
					}},
				},
			})
		case "/open/archive":
			apiHits.Add(1)
			if r.URL.Query().Get("orgId") == "88" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{
						"org": map[string]any{"name": "ゆずソフト", "chineseName": "柚子社"},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"game": map[string]any{
						"gid":          22374,
						"name":         "千恋＊万花",
						"chineseName":  "千恋＊万花",
						"mainImg":      "https://cdn.example/senren.jpg",
						"releaseDate":  "2016-07-29",
						"introduction": "在一座没有电车通行的深山温泉乡穂织里，主人公折断了神刀丛雨丸。",
						"developerId":  88,
						"extensionName": []map[string]any{
							{"name": "Senren * Banka"},
						},
						"website": []map[string]any{
							{"title": "Steam", "link": "https://store.steampowered.com/app/1144400/"},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test"})
	svc := &Service{
		YmGal: &YmGalClient{Client: nc, BaseURL: srv.URL},
		Now:   func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) },
	}

	settings := domain.ProviderSettings{
		Disabled: []string{"vndb", "bangumi", "steam", "community", "steamgriddb"},
	}

	// 1. Direct URL lookup returns exact match with confidence 1.0
	directCands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "local"}, "https://www.ymgal.games/GA22374", settings)
	if err != nil {
		t.Fatalf("direct ymgal search failed: %v", err)
	}
	if len(directCands) != 1 || directCands[0].Source != "ymgal" || directCands[0].SourceID != "22374" || directCands[0].Confidence != 1.0 {
		t.Fatalf("unexpected direct ymgal candidates: %+v", directCands)
	}

	// 2. Fuzzy search reuses cached OAuth token (tokenHits stays 1)
	searchCands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "千恋万花"}, "千恋＊万花", settings)
	if err != nil || len(searchCands) != 1 {
		t.Fatalf("ymgal keyword search failed: cands=%+v err=%v", searchCands, err)
	}
	if tokenHits.Load() != 1 {
		t.Fatalf("expected OAuth token to be cached (1 fetch), got %d", tokenHits.Load())
	}

	// 3. Hydrate fills Chinese description, developer, aliases, and cover
	patch, err := svc.HydrateCandidate(context.Background(), domain.Game{ID: "g1", Title: "local"}, directCands[0], settings, false)
	if err != nil {
		t.Fatalf("ymgal hydrate failed: %v", err)
	}
	if patch.Developer == nil || *patch.Developer != "柚子社" || patch.DescriptionZh == nil || !strings.Contains(*patch.DescriptionZh, "丛雨丸") {
		t.Fatalf("unexpected hydrated ymgal patch: %+v", patch)
	}

	// 4. Disabled ymgal makes zero outbound calls even on direct GA URL
	beforeHits := apiHits.Load()
	disabledSettings := domain.ProviderSettings{Disabled: []string{"ymgal"}}
	if _, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "local"}, "GA22374", disabledSettings); err == nil {
		t.Fatal("expected validation error when direct target provider ymgal is disabled")
	}
	if apiHits.Load() != beforeHits {
		t.Fatalf("disabled ymgal leaked %d outbound calls", apiHits.Load()-beforeHits)
	}
}

func TestSteamAndDLsiteDirectAndHydrate(t *testing.T) {
	var seenLocale string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/storesearch/":
			seenLocale = r.URL.Query().Get("l") + "/" + r.URL.Query().Get("cc")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": 1144400, "name": "千恋＊万花"}},
			})
		case r.URL.Path == "/api/appdetails":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"1144400": map[string]any{
					"success": true,
					"data": map[string]any{
						"steam_appid":       1144400,
						"type":              "game",
						"name":              "千恋＊万花",
						"short_description": "柚子社经典和风恋爱冒险游戏。",
						"header_image":      "https://cdn.example/header.jpg",
						"background_raw":    "https://cdn.example/bg.jpg",
						"developers":        []string{"Yuzusoft"},
						"release_date":      map[string]string{"date": "2020-02-14"},
						"genres":            []map[string]string{{"description": "冒险"}},
					},
				},
			})
		case r.URL.Path == "/maniax/api/=/product.json":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"workno":      "RJ123456",
				"work_name":   "テスト作品",
				"maker_name":  "テストサークル",
				"regist_date": "2025-05-01",
				"intro_s":     "作品の紹介文です。",
				"image_main":  map[string]string{"url": "//img.dlsite.jp/main.jpg"},
				"image_samples": []map[string]string{
					{"url": "//img.dlsite.jp/sample1.jpg"},
				},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test"})
	svc := &Service{
		Steam:  &SteamClient{Client: nc, StoreBaseURL: srv.URL, CDNBaseURL: srv.URL},
		DLsite: &DLsiteClient{Client: nc, BaseURL: srv.URL},
	}

	// Steam CJK search selects schinese/cn locale
	steamOnly := domain.ProviderSettings{Disabled: []string{"vndb", "ymgal", "bangumi", "community", "steamgriddb"}}
	cands, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "千恋万花"}, "千恋＊万花", steamOnly)
	if err != nil || len(cands) != 1 || cands[0].Source != "steam" {
		t.Fatalf("steam search failed: cands=%+v err=%v", cands, err)
	}
	if seenLocale != "schinese/cn" {
		t.Fatalf("expected schinese/cn locale for Chinese query, got %q", seenLocale)
	}

	// Direct Steam URL + hydrate
	steamDirect, err := svc.SearchCandidates(context.Background(), domain.Game{}, "https://store.steampowered.com/app/1144400/", steamOnly)
	if err != nil || len(steamDirect) != 1 || steamDirect[0].Confidence != 1.0 {
		t.Fatalf("direct steam search failed: %+v err=%v", steamDirect, err)
	}
	sPatch, err := svc.HydrateCandidate(context.Background(), domain.Game{ID: "g1"}, steamDirect[0], steamOnly, false)
	if err != nil || sPatch.Developer == nil || *sPatch.Developer != "Yuzusoft" || sPatch.BackgroundPath == nil {
		t.Fatalf("steam hydrate failed: patch=%+v err=%v", sPatch, err)
	}

	// Direct DLsite RJ code + hydrate
	commOnly := domain.ProviderSettings{Disabled: []string{"vndb", "ymgal", "bangumi", "steam", "steamgriddb"}}
	dlCands, err := svc.SearchCandidates(context.Background(), domain.Game{}, "RJ123456", commOnly)
	if err != nil || len(dlCands) != 1 || dlCands[0].Source != "dlsite" || dlCands[0].SourceID != "RJ123456" {
		t.Fatalf("direct dlsite search failed: %+v err=%v", dlCands, err)
	}
	dPatch, err := svc.HydrateCandidate(context.Background(), domain.Game{ID: "g2"}, dlCands[0], commOnly, false)
	if err != nil || dPatch.Developer == nil || *dPatch.Developer != "テストサークル" || dPatch.BackgroundPath == nil || *dPatch.BackgroundPath != "https://img.dlsite.jp/sample1.jpg" {
		t.Fatalf("dlsite hydrate failed: patch=%+v err=%v", dPatch, err)
	}
}
