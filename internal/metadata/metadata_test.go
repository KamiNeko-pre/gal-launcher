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

func newTestNetClient() *netclient.Client {
	return netclient.NewClient(netclient.Config{
		Version:        "2.0.0-test",
		DefaultTimeout: 2 * time.Second,
		MaxRetries:     0,
	})
}

func TestProviderCapabilityEnforcementZeroOutboundAndZeroCache(t *testing.T) {
	var outbound atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outbound.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	nc := newTestNetClient()
	svc := &Service{
		VNDB:        &VNDBClient{Client: nc, BaseURL: srv.URL},
		Bangumi:     &BangumiClient{Client: nc, APIBaseURL: srv.URL, WebBaseURL: srv.URL},
		GalgameWiki: &GalgameWikiClient{Client: nc, BaseURL: srv.URL},
	}

	allOff := domain.ProviderSettings{Disabled: []string{"vndb", "community", "bangumi", "steam"}}
	if _, err := svc.SearchCandidates(context.Background(), domain.Game{Title: "CLANNAD"}, "", allOff); err == nil {
		t.Fatal("expected error when all basic providers are disabled")
	}
	if outbound.Load() != 0 {
		t.Fatalf("expected 0 outbound requests when all basic providers disabled, got %d", outbound.Load())
	}

	ratingOff := domain.ProviderSettings{CapabilityOff: map[string][]domain.MetadataCapability{"bangumi": {domain.CapabilityRating}}}
	patch, _ := svc.Bangumi.LookupRating(context.Background(), domain.Game{Title: "CLANNAD"}, ratingOff, time.Now())
	if patch.BgmRatingStatus != nil || outbound.Load() != 0 {
		t.Fatalf("expected zero requests and empty patch when rating disabled, outbound=%d", outbound.Load())
	}

	cache := NewMemoryTranslationCache()
	google := &GoogleTranslateProvider{Client: nc, BaseURL: srv.URL}
	tr := &Translator{Primary: google, Cache: cache}
	_ = cache.Put(context.Background(), TranslationCacheEntry{
		SourceHash:      HashDescription("Hello visual novel"),
		ProviderVersion: tr.providerVersion(),
		TranslatedText:  "你好视觉小说",
		Status:          domain.TranslationSuccess,
		UpdatedAt:       time.Now().UTC().Format(time.RFC3339),
	})

	transOff := domain.ProviderSettings{CapabilityOff: map[string][]domain.MetadataCapability{"vndb": {domain.CapabilityTranslation}}}
	res := tr.TranslateDescription(context.Background(), transOff, "vndb", "Hello visual novel", "已有中文", false)
	if res.FromCache || res.Status != domain.TranslationEmpty || res.DescriptionZh != "已有中文" || outbound.Load() != 0 {
		t.Fatalf("expected disabled translation to skip cache and outbound calls, got %+v outbound=%d", res, outbound.Load())
	}

	filteredCovers := FilterCoverCandidates(domain.ProviderSettings{Disabled: []string{"community"}}, []domain.CoverCandidate{
		{ID: "1", Source: "Lzacg", Path: "c.jpg"},
		{ID: "2", Source: "Steam", Path: "s.jpg"},
	})
	if len(filteredCovers) != 1 || filteredCovers[0].ProviderID != "steam" {
		t.Fatalf("unexpected filtered cover candidates: %+v", filteredCovers)
	}
}

func TestExplicitTitleLanguagesAndEditionSimilarity(t *testing.T) {
	vn := VNDBVisualNovel{
		Title:    "Provider default",
		AltTitle: "Other alias",
		Titles: []VNDBTitle{
			{Lang: "ja", Main: true, Title: "雪国"},
			{Lang: "zh-Hans", Title: "中文译名"},
			{Lang: "en", Title: "English translation"},
		},
	}
	orig, loc, aliases := ExtractVNDBTitleFields(vn)
	if orig != "雪国" || loc == nil || loc.Zh != "中文译名" || loc.Ja != "雪国" || loc.En != "English translation" {
		t.Fatalf("unexpected extracted title fields: orig=%q loc=%+v", orig, loc)
	}
	if len(aliases) < 4 {
		t.Fatalf("expected aliases preserved, got %+v", aliases)
	}

	unlabelled := VNDBVisualNovel{
		Title:  "白日夢",
		Titles: []VNDBTitle{{Title: "未知语言别名"}},
	}
	_, loc2, _ := ExtractVNDBTitleFields(unlabelled)
	if loc2 != nil {
		t.Fatalf("expected nil LocalizedTitles for unlabelled Hanzi, got %+v", loc2)
	}

	if Similarity("Story 2", "Story 3") != 0 || Similarity("Story 2", "Story") != 0 {
		t.Fatal("expected sequel number mismatch to score 0")
	}
	if Similarity("作品2.1", "作品21") != 0 || Similarity("作品2+", "作品2") != 0 {
		t.Fatal("expected edition distinction preserved")
	}
	if Similarity("作品２.１", "作品2.1") != 1 {
		t.Fatalf("expected NFKC edition match = 1, got %v", Similarity("作品２.１", "作品2.1"))
	}

	queries := RawTitleQueriesFor(domain.Game{
		Title:          "白色相簿2",
		OriginalTitle:  "WHITE ALBUM2",
		InstallPath:    `D:\isolated\0`,
		ExecutablePath: `D:\isolated\0\game.exe`,
	})
	for _, q := range queries {
		if q == "isolated" {
			t.Fatalf("install folder leaked into queries: %+v", queries)
		}
	}
}

func TestFullTextChunkedTranslatorAndFallback(t *testing.T) {
	var googleCalls atomic.Int32
	var myMemoryCalls atomic.Int32

	googleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleCalls.Add(1)
		q := r.URL.Query().Get("q")
		if strings.Contains(q, "FAIL_PRIMARY") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		resp := []any{[]any{[]any{"中[" + q + "]", q}}, nil, "en"}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer googleSrv.Close()

	myMemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		myMemoryCalls.Add(1)
		q := r.URL.Query().Get("q")
		if strings.Contains(q, "LIMIT_ERR") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"responseStatus": 200,
				"responseData":   map[string]string{"translatedText": "QUERY LENGTH LIMIT EXCEEDED"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"responseStatus": 200,
			"responseData":   map[string]string{"translatedText": "备选[" + q + "]"},
		})
	}))
	defer myMemSrv.Close()

	nc := newTestNetClient()
	cache := NewMemoryTranslationCache()
	tr := &Translator{
		Primary:  &GoogleTranslateProvider{Client: nc, BaseURL: googleSrv.URL},
		Fallback: &MyMemoryTranslateProvider{Client: nc, BaseURL: myMemSrv.URL},
		Cache:    cache,
	}

	p1 := strings.Repeat("A", 400) + " paragraph one."
	p2 := strings.Repeat("B", 400) + " paragraph two."
	p3 := strings.Repeat("C", 400) + " paragraph three."
	longDesc := p1 + "\n\n" + p2 + "\n\n" + p3

	out := tr.TranslateDescription(context.Background(), domain.DefaultProviderSettings(), "vndb", longDesc, "", false)
	if out.Status != domain.TranslationSuccess {
		t.Fatalf("expected TranslationSuccess, got %+v", out)
	}
	if !strings.Contains(out.DescriptionZh, "paragraph one") || !strings.Contains(out.DescriptionZh, "paragraph three") {
		t.Fatalf("expected ALL paragraphs translated without truncation, got %q", out.DescriptionZh)
	}

	callsBeforeCache := googleCalls.Load()
	cached := tr.TranslateDescription(context.Background(), domain.DefaultProviderSettings(), "vndb", longDesc, "", false)
	if !cached.FromCache || googleCalls.Load() != callsBeforeCache {
		t.Fatalf("expected cache hit with zero extra HTTP calls, got fromCache=%v calls=%d/%d", cached.FromCache, googleCalls.Load(), callsBeforeCache)
	}

	fb := tr.TranslateDescription(context.Background(), domain.DefaultProviderSettings(), "vndb", "FAIL_PRIMARY English", "", false)
	if fb.Status != domain.TranslationSuccess || !fb.UsedFallback || !strings.Contains(fb.DescriptionZh, "备选[") {
		t.Fatalf("expected MyMemory fallback to succeed, got %+v", fb)
	}

	fail := tr.TranslateDescription(context.Background(), domain.DefaultProviderSettings(), "vndb", "FAIL_PRIMARY LIMIT_ERR", "原有中文简介", false)
	if fail.Status != domain.TranslationFailed || fail.DescriptionZh != "原有中文简介" || fail.Original != "FAIL_PRIMARY LIMIT_ERR" {
		t.Fatalf("expected existing Chinese & original preserved on failure, got %+v", fail)
	}
}

type stubChunkProvider struct {
	name      string
	version   string
	maxRunes  int
	fail      bool
	seenSizes []int
}

func (s *stubChunkProvider) Name() string       { return s.name }
func (s *stubChunkProvider) Version() string    { return s.version }
func (s *stubChunkProvider) MaxChunkRunes() int { return s.maxRunes }
func (s *stubChunkProvider) TranslateChunk(_ context.Context, chunk string) (string, domain.NetStatusCode, error) {
	s.seenSizes = append(s.seenSizes, len([]rune(chunk)))
	if s.fail {
		return "", domain.NetStatusNetworkErr, context.DeadlineExceeded
	}
	return "中:" + chunk, domain.NetStatusSuccess, nil
}

func TestFallbackRechunksToSmallerFallbackLimit(t *testing.T) {
	primary := &stubChunkProvider{name: "big", version: "v1", maxRunes: 1000, fail: true}
	fallback := &stubChunkProvider{name: "small", version: "v1", maxRunes: 300}
	tr := &Translator{Primary: primary, Fallback: fallback}

	text := strings.Repeat("word ", 140) // 700 runes
	out := tr.TranslateDescription(context.Background(), domain.DefaultProviderSettings(), "vndb", text, "", false)
	if out.Status != domain.TranslationSuccess || !out.UsedFallback {
		t.Fatalf("expected fallback translation to succeed, got %+v", out)
	}
	if len(fallback.seenSizes) < 3 {
		t.Fatalf("expected >=3 subchunks for 700 runes at limit 300, got %v", fallback.seenSizes)
	}
	for _, sz := range fallback.seenSizes {
		if sz > 300 {
			t.Fatalf("fallback received chunk of %d runes > 300 limit", sz)
		}
	}
}

func TestUnboundTranslationRespectsDisabledAllProviders(t *testing.T) {
	var outbound atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outbound.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	nc := newTestNetClient()
	cache := NewMemoryTranslationCache()
	google := &GoogleTranslateProvider{Client: nc, BaseURL: srv.URL}
	tr := &Translator{Primary: google, Cache: cache}
	_ = cache.Put(context.Background(), TranslationCacheEntry{
		SourceHash:      HashDescription("Unbound English description"),
		ProviderVersion: tr.providerVersion(),
		TranslatedText:  "不应命中的缓存",
		Status:          domain.TranslationSuccess,
		UpdatedAt:       time.Now().UTC().Format(time.RFC3339),
	})

	allTransOff := domain.ProviderSettings{
		CapabilityOff: map[string][]domain.MetadataCapability{
			"vndb":    {domain.CapabilityTranslation},
			"bangumi": {domain.CapabilityTranslation},
		},
	}
	res := tr.TranslateDescription(context.Background(), allTransOff, "", "Unbound English description", "保留旧中文", false)
	if res.FromCache || res.Status != domain.TranslationEmpty || res.DescriptionZh != "保留旧中文" || outbound.Load() != 0 {
		t.Fatalf("expected unbound translation blocked when all translation providers off, got %+v outbound=%d", res, outbound.Load())
	}

	svc := &Service{Translator: tr}
	if _, err := svc.RefreshTranslation(context.Background(), domain.Game{ID: "g1", DescriptionOriginal: "Unbound English description"}, allTransOff); err == nil {
		t.Fatal("expected RefreshTranslation error for unbound game when all translation providers are disabled")
	}
}
