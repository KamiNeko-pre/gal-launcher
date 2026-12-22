package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestCollectTitleVariantsFallbackForGenericTitle(t *testing.T) {
	for _, genericTitle := range []string{"SiglusEngine", "Game", "start", "启动", "设置"} {
		game := domain.Game{
			Title:          genericTitle,
			InstallPath:    `D:\Gal\Summer Pockets`,
			ExecutablePath: `D:\Gal\Summer Pockets\SiglusEngine.exe`,
		}
		queries := TitleQueriesFor(game)
		rawQueries := RawTitleQueriesFor(game)
		if len(queries) == 0 || len(rawQueries) == 0 {
			t.Fatalf("generic title %q produced empty queries: title=%v raw=%v", genericTitle, queries, rawQueries)
		}
		found := false
		for _, q := range queries {
			if q == "Summer Pockets" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected InstallPath fallback 'Summer Pockets' for generic title %q, got %v", genericTitle, queries)
		}
	}

	// Counterexample: non-generic title must NOT pull InstallPath into queries.
	normal := domain.Game{
		Title:          "白色相簿2",
		InstallPath:    `D:\isolated\secret_folder`,
		ExecutablePath: `D:\isolated\secret_folder\game.exe`,
	}
	for _, q := range RawTitleQueriesFor(normal) {
		if strings.Contains(q, "secret_folder") || strings.Contains(q, "isolated") {
			t.Fatalf("non-generic title leaked InstallPath into queries: %v", q)
		}
	}
}

func TestTwoCharCJKTitleFiltering(t *testing.T) {
	validTitles := []string{"月姬", "沙耶", "近月", "饿殍", "兰斯", "水仙"}
	for _, title := range validTitles {
		if IsGenericSearchText(title) {
			t.Fatalf("valid 2-char CJK title %q was incorrectly treated as generic", title)
		}
		game := domain.Game{Title: title}
		if qs := TitleQueriesFor(game); len(qs) == 0 {
			t.Fatalf("TitleQueriesFor(%q) returned empty", title)
		}
		if rqs := RawTitleQueriesFor(game); len(rqs) == 0 {
			t.Fatalf("RawTitleQueriesFor(%q) returned empty", title)
		}
	}

	blockedTerms := []string{"游戏", "启动", "起動", "啟動", "安装", "补丁", "设置", "設定", "汉化", "本体", "ab", "v2", "a", ""}
	for _, term := range blockedTerms {
		if !IsGenericSearchText(term) {
			t.Fatalf("generic/short term %q must be rejected by IsGenericSearchText", term)
		}
	}
}

func TestQueueDismissAndMarkCompletedForGame(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryQueueStore(
		domain.Game{ID: "g-unm", Title: "Unmatched"},
		domain.Game{ID: "g-fail", Title: "Failed"},
		domain.Game{
			ID:                       "g-rev",
			Title:                    "Review",
			MetadataReviewCandidates: []domain.MetadataCandidate{{Source: "vndb", SourceID: "v1", Title: "Cand"}},
			MetadataReviewQueuedAt:   "2026-12-01T00:00:00Z",
		},
		domain.Game{ID: "g-pend", Title: "Pending"},
		domain.Game{ID: "g-bind", Title: "ManualBind"},
	)
	store.SeedTask(domain.MetadataQueueTask{ID: "t-unm", GameID: "g-unm", Status: domain.QueueStatusUnmatched})
	store.SeedTask(domain.MetadataQueueTask{ID: "t-fail", GameID: "g-fail", Status: domain.QueueStatusFailed, Error: &domain.MetadataQueueError{Message: "err"}})
	store.SeedTask(domain.MetadataQueueTask{ID: "t-rev", GameID: "g-rev", Status: domain.QueueStatusReview})
	store.SeedTask(domain.MetadataQueueTask{ID: "t-pend", GameID: "g-pend", Status: domain.QueueStatusPending})
	store.SeedTask(domain.MetadataQueueTask{ID: "t-bind", GameID: "g-bind", Status: domain.QueueStatusUnmatched})

	q, err := NewQueue(ctx, store, nil, QueueOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Missing ID returns ErrNotFound.
	if _, err := q.DismissTask(ctx, "no-such-id"); err == nil {
		t.Fatal("expected ErrNotFound for unknown task ID")
	} else if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// Active pending task cannot be dismissed.
	if _, err := q.DismissTask(ctx, "t-pend"); err == nil {
		t.Fatal("expected ErrValidation when dismissing pending task")
	}

	// Dismiss by gameID clears review task and game's review candidates.
	if _, err := q.DismissTask(ctx, "g-rev"); err != nil {
		t.Fatalf("DismissTask(g-rev) failed: %v", err)
	}
	gRev, _ := store.GetGame(ctx, "g-rev")
	if len(gRev.MetadataReviewCandidates) != 0 || gRev.MetadataReviewQueuedAt != "" {
		t.Fatalf("expected review candidates cleared on dismiss, got %+v", gRev)
	}
	tRev, _ := q.Get("t-rev")
	if tRev.Status != domain.QueueStatusAutoCompleted {
		t.Fatalf("expected dismissed review task auto-completed, got %s", tRev.Status)
	}

	// MarkCompletedForGame clears residual unmatched task for g-bind only.
	changed, _, err := q.MarkCompletedForGame(ctx, "g-bind")
	if err != nil || changed != 1 {
		t.Fatalf("expected 1 task completed for g-bind, got changed=%d err=%v", changed, err)
	}
	if tUnm, _ := q.Get("t-unm"); tUnm.Status != domain.QueueStatusUnmatched {
		t.Fatalf("expected unrelated t-unm untouched, got %s", tUnm.Status)
	}

	// Dismiss all ("") clears remaining unmatched/failed while preserving pending.
	sum, err := q.DismissTask(ctx, "")
	if err != nil {
		t.Fatalf("DismissTask('') failed: %v", err)
	}
	if sum.Unmatched != 0 || sum.Failed != 0 || sum.Pending != 1 || sum.AutoCompleted != 4 {
		t.Fatalf("unexpected summary after dismiss all: %+v", sum)
	}

	// ResolveReview supports kind="dismiss".
	store.SeedTask(domain.MetadataQueueTask{ID: "t-rev2", GameID: "g-rev", Status: domain.QueueStatusReview})
	q2, err := NewQueue(ctx, store, nil, QueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := q2.ResolveReview(ctx, "t-rev2", domain.BulkMetadataEnrichmentResult{Kind: "dismiss"})
	if err != nil || resolved.Status != domain.QueueStatusAutoCompleted {
		t.Fatalf("ResolveReview(dismiss) failed: task=%+v err=%v", resolved, err)
	}
}

func TestBangumiLegacyParseErrorNotMaskedAsNoMatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>not json</html>"))
	}))
	defer srv.Close()

	client := &BangumiClient{Client: newTestNetClient(), APIBaseURL: srv.URL}
	_, out := client.SearchLegacyItems(context.Background(), "千恋万花")
	if out.Status != domain.NetStatusParseError {
		t.Fatalf("expected NetStatusParseError preserved, got %s", out.Status)
	}
}

func TestYmGalRejectsEmptyTokenErrorFlagsAndNilGame(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			if mode == "empty_token" {
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "", "expires_in": 3600})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "valid-tok", "expires_in": 3600})
		case "/open/archive/search-game":
			if mode == "search_fail" {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "code": 500, "msg": "upstream down"})
				return
			}
			if mode == "search_code" {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "code": 1001, "msg": "rate limited"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "code": 0, "data": map[string]any{"result": []any{}}})
		case "/open/archive":
			if mode == "nil_game" {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "code": 0, "data": map[string]any{"game": nil}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "code": 403, "msg": "forbidden"})
		}
	}))
	defer srv.Close()

	cli := &YmGalClient{Client: newTestNetClient(), BaseURL: srv.URL}

	mode = "empty_token"
	if _, out := cli.Search(context.Background(), "CLANNAD"); out.OK() || out.Status != domain.NetStatusParseError {
		t.Fatalf("expected ParseError for empty access_token, got %+v", out)
	}

	mode = "search_fail"
	if _, out := cli.Search(context.Background(), "CLANNAD"); out.OK() || out.Err == nil || !strings.Contains(out.Err.Error(), "upstream down") {
		t.Fatalf("expected error for success=false, got %+v", out)
	}

	mode = "search_code"
	if _, out := cli.Search(context.Background(), "CLANNAD"); out.OK() || out.Err == nil || !strings.Contains(out.Err.Error(), "rate limited") {
		t.Fatalf("expected error for code!=0, got %+v", out)
	}

	mode = "nil_game"
	if _, out := cli.GetByID(context.Background(), "22374"); out.OK() {
		t.Fatalf("expected non-OK outcome for data.game=nil, got %+v", out)
	}

	mode = "detail_fail"
	if _, out := cli.GetByID(context.Background(), "22374"); out.OK() || out.Err == nil || !strings.Contains(out.Err.Error(), "forbidden") {
		t.Fatalf("expected error for detail success=false, got %+v", out)
	}
}

func TestBangumiLookupRatingPreservesValidBgmIDForUnratedAndNoMatch(t *testing.T) {
	var subjectStatus string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v0/subjects/12345":
			if subjectStatus == "404" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     12345,
				"name":   "Unrated Upcoming VN",
				"rating": map[string]any{"score": 0, "total": 0},
			})
		case r.URL.Path == "/v0/search/subjects":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case strings.HasPrefix(r.URL.Path, "/search/subject/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"results": 0, "list": []any{}})
		default:
			_, _ = w.Write([]byte("<html></html>"))
		}
	}))
	defer srv.Close()

	bgm := &BangumiClient{Client: newTestNetClient(), APIBaseURL: srv.URL, WebBaseURL: srv.URL}
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	existingID := 12345
	game := domain.Game{ID: "g-unrated", Title: "Unrated Upcoming VN", BgmID: &existingID}

	subjectStatus = "unrated"
	patch, out := bgm.LookupRating(context.Background(), game, domain.DefaultProviderSettings(), now)
	if !out.OK() || patch.BgmID == nil || *patch.BgmID != 12345 {
		t.Fatalf("unrated subject must preserve valid BgmID=12345, got patch=%+v out=%+v", patch, out)
	}

	subjectStatus = "404"
	patch2, out2 := bgm.LookupRating(context.Background(), game, domain.DefaultProviderSettings(), now)
	if out2.Status != domain.NetStatusNoMatch {
		t.Fatalf("expected NoMatch, got %+v", out2)
	}
	if patch2.BgmID != nil && *patch2.BgmID == 0 {
		t.Fatalf("retry no-match must NOT overwrite existing valid BgmID=12345 to 0: %+v", patch2)
	}
	applied, _ := domain.ApplyPatch(game, patch2)
	if applied.BgmID == nil || *applied.BgmID != 12345 {
		t.Fatalf("expected applied BgmID preserved as 12345, got %v", applied.BgmID)
	}

	// Counterexample: brand-new game without BgmID still gets BgmID=0 on NoMatch.
	freshPatch, _ := bgm.LookupRating(context.Background(), domain.Game{ID: "g-new", Title: "No Match Game"}, domain.DefaultProviderSettings(), now)
	if freshPatch.BgmID == nil || *freshPatch.BgmID != 0 {
		t.Fatalf("expected fresh no-match game to record BgmID=0, got %+v", freshPatch.BgmID)
	}
}

func TestRebindClearsStaleDescriptionZhAndTranslatesSteamDLsiteYmGal(t *testing.T) {
	var translateCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/kana/vn":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{{
					"id":          "v222",
					"title":       "New Visual Novel",
					"description": "A brand new English story.",
				}},
			})
		case "/v0/subjects/222":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      222,
				"name":    "New Bangumi Work",
				"summary": "これは新しい作品の日本語紹介文です。",
			})
		case "/api/appdetails":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"555": map[string]any{
					"success": true,
					"data": map[string]any{
						"steam_appid":       555,
						"name":              "Steam English VN",
						"short_description": "An English description from Steam.",
					},
				},
			})
		case "/maniax/api/=/product.json":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"workno":    "RJ555555",
				"work_name": "DLsite Work",
				"intro_s":   "DLsiteの日本語紹介文です。",
			}})
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
		case "/open/archive":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"code":    0,
				"data": map[string]any{
					"game": map[string]any{
						"gid":          777,
						"name":         "YmGal JP",
						"introduction": "YmGalの日本語紹介文です。",
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	nc := newTestNetClient()
	tr := &Translator{
		Primary: &funcTranslateProvider{
			name: "stub",
			fn: func(_ context.Context, chunk string) (string, domain.NetStatusCode, error) {
				translateCalls.Add(1)
				return "译文：" + chunk, domain.NetStatusSuccess, nil
			},
		},
	}
	svc := &Service{
		VNDB:    &VNDBClient{Client: nc, BaseURL: srv.URL},
		Bangumi: &BangumiClient{Client: nc, APIBaseURL: srv.URL},
		Steam:   &SteamClient{Client: nc, StoreBaseURL: srv.URL},
		DLsite:  &DLsiteClient{Client: nc, BaseURL: srv.URL},
		YmGal:   &YmGalClient{Client: nc, BaseURL: srv.URL},
	}

	oldGame := domain.Game{
		ID:                    "g1",
		MetadataSource:        "vndb",
		MetadataSourceID:      "v111",
		DescriptionZh:         "旧作品残留的中文简介",
		DescriptionSourceHash: HashDescription("old"),
	}

	// 1. Without translator, rebinding VNDB/Bangumi to a different work MUST clear stale DescriptionZh.
	for _, cand := range []domain.MetadataCandidate{
		{Source: "vndb", ProviderID: "vndb", SourceID: "v222"},
		{Source: "bangumi", ProviderID: "bangumi", SourceID: "222"},
		{Source: "steam", ProviderID: "steam", SourceID: "555"},
		{Source: "dlsite", ProviderID: "community", SourceID: "RJ555555"},
		{Source: "ymgal", ProviderID: "ymgal", SourceID: "777"},
	} {
		patch, err := svc.HydrateCandidate(context.Background(), oldGame, cand, domain.DefaultProviderSettings(), false)
		if err != nil {
			t.Fatalf("HydrateCandidate(%s) failed: %v", cand.Source, err)
		}
		applied, _ := domain.ApplyPatch(oldGame, patch)
		if applied.DescriptionZh != "" {
			t.Fatalf("rebind to %s:%s leaked stale DescriptionZh=%q", cand.Source, cand.SourceID, applied.DescriptionZh)
		}
		if strings.Contains(applied.Description, "旧作品") {
			t.Fatalf("rebind to %s:%s leaked stale Description=%q", cand.Source, cand.SourceID, applied.Description)
		}
	}

	// 2. With translator enabled, non-Chinese Steam, DLsite, and YmGal descriptions are translated.
	svc.Translator = tr
	for _, cand := range []domain.MetadataCandidate{
		{Source: "steam", ProviderID: "steam", SourceID: "555"},
		{Source: "dlsite", ProviderID: "community", SourceID: "RJ555555"},
		{Source: "ymgal", ProviderID: "ymgal", SourceID: "777"},
	} {
		before := translateCalls.Load()
		patch, err := svc.HydrateCandidate(context.Background(), oldGame, cand, domain.DefaultProviderSettings(), false)
		if err != nil {
			t.Fatalf("HydrateCandidate(%s) with translator failed: %v", cand.Source, err)
		}
		if translateCalls.Load() <= before {
			t.Fatalf("expected translator called for non-Chinese %s description", cand.Source)
		}
		if patch.DescriptionZh == nil || !strings.HasPrefix(*patch.DescriptionZh, "译文：") {
			t.Fatalf("expected translated DescriptionZh for %s, got %+v", cand.Source, patch.DescriptionZh)
		}
	}
}

type funcTranslateProvider struct {
	name string
	fn   func(context.Context, string) (string, domain.NetStatusCode, error)
}

func (f *funcTranslateProvider) Name() string       { return f.name }
func (f *funcTranslateProvider) Version() string    { return "v1" }
func (f *funcTranslateProvider) MaxChunkRunes() int { return 50 }
func (f *funcTranslateProvider) TranslateChunk(ctx context.Context, chunk string) (string, domain.NetStatusCode, error) {
	return f.fn(ctx, chunk)
}

func TestTranslatorPreservesErrorReasonAndRejectsDiscardedPartial(t *testing.T) {
	// 1. Full failure preserves specific LLM/provider error message.
	trFail := &Translator{
		Primary: &funcTranslateProvider{
			name: "llm",
			fn: func(context.Context, string) (string, domain.NetStatusCode, error) {
				return "", domain.NetStatusNetworkErr, errors.New("llm auth failed (HTTP 401)")
			},
		},
	}
	failOut := trFail.TranslateDescription(context.Background(), domain.DefaultProviderSettings(), "vndb", "Hello world.", "旧中文", true)
	if failOut.Status != domain.TranslationFailed || !strings.Contains(failOut.ErrMessage, "HTTP 401") {
		t.Fatalf("expected failed outcome with HTTP 401 reason, got %+v", failOut)
	}

	// 2. Partial translation with existingZh discards partial output -> must return TranslationFailed (NOT partial).
	var calls int
	trPart := &Translator{
		Primary: &funcTranslateProvider{
			name: "llm",
			fn: func(_ context.Context, chunk string) (string, domain.NetStatusCode, error) {
				calls++
				if calls == 1 {
					return "第一段译文", domain.NetStatusSuccess, nil
				}
				return "", domain.NetStatusNetworkErr, errors.New("llm rate limited (HTTP 429)")
			},
		},
	}
	twoPara := strings.Repeat("A", 40) + "\n\n" + strings.Repeat("B", 40)
	partWithExisting := trPart.TranslateDescription(context.Background(), domain.DefaultProviderSettings(), "vndb", twoPara, "原有完整中文译文", true)
	if partWithExisting.Status != domain.TranslationFailed || partWithExisting.DescriptionZh != "原有完整中文译文" || !strings.Contains(partWithExisting.ErrMessage, "HTTP 429") {
		t.Fatalf("discarded partial output must return failed with preserved existingZh and error reason, got %+v", partWithExisting)
	}

	// 3. Counterexample: partial translation with NO existingZh keeps TranslationPartial and translated chunk.
	calls = 0
	partFresh := trPart.TranslateDescription(context.Background(), domain.DefaultProviderSettings(), "vndb", twoPara, "", true)
	if partFresh.Status != domain.TranslationPartial || !strings.Contains(partFresh.DescriptionZh, "第一段译文") {
		t.Fatalf("fresh partial translation should keep TranslationPartial, got %+v", partFresh)
	}
}
