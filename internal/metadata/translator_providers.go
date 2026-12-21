package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

func (t *Translator) providerVersion() string {
	var parts []string
	if t.Primary != nil {
		parts = append(parts, t.Primary.Name()+"@"+t.Primary.Version())
	}
	if t.Fallback != nil {
		parts = append(parts, t.Fallback.Name()+"@"+t.Fallback.Version())
	}
	return strings.Join(parts, "+")
}

// MemoryTranslationCache is an in-memory thread-safe TranslationCache.
type MemoryTranslationCache struct {
	mu      sync.RWMutex
	entries map[string]TranslationCacheEntry
}

// NewMemoryTranslationCache constructs a MemoryTranslationCache.
func NewMemoryTranslationCache() *MemoryTranslationCache {
	return &MemoryTranslationCache{entries: make(map[string]TranslationCacheEntry)}
}

func cacheKey(sourceHash, providerVersion string) string {
	return sourceHash + "::" + providerVersion
}

func (m *MemoryTranslationCache) Get(_ context.Context, sourceHash, providerVersion string) (TranslationCacheEntry, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.entries[cacheKey(sourceHash, providerVersion)]
	return e, ok, nil
}

func (m *MemoryTranslationCache) Put(_ context.Context, entry TranslationCacheEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[cacheKey(entry.SourceHash, entry.ProviderVersion)] = entry
	return nil
}

// GoogleTranslateProvider calls Google Translate gtx endpoint via netclient.
type GoogleTranslateProvider struct {
	Client  *netclient.Client
	BaseURL string
}

func (p *GoogleTranslateProvider) Name() string       { return "google-gtx" }
func (p *GoogleTranslateProvider) Version() string    { return "v1" }
func (p *GoogleTranslateProvider) MaxChunkRunes() int { return 450 }

func (p *GoogleTranslateProvider) TranslateChunk(ctx context.Context, chunk string) (string, domain.NetStatusCode, error) {
	base := strings.TrimRight(p.BaseURL, "/")
	if base == "" {
		base = "https://translate.googleapis.com"
	}
	clients := []string{"gtx", "dict-chrome-ex"}
	var lastStatus domain.NetStatusCode
	var lastErr error
	for _, clientName := range clients {
		if ctx.Err() != nil {
			return "", domain.NetStatusCancelled, ctx.Err()
		}
		reqURL := fmt.Sprintf("%s/translate_a/single?client=%s&sl=auto&tl=zh-CN&dt=t&q=%s", base, clientName, url.QueryEscape(chunk))
		var raw []any
		out := p.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 4000}, &raw)
		if !out.OK() {
			lastStatus, lastErr = out.Status, out.Err
			// Only fall back to dict-chrome-ex on rate limits or transient server/network failures.
			if out.HTTPStatus == http.StatusTooManyRequests || out.Status == domain.NetStatusRateLimited || out.HTTPStatus >= 500 || out.Status == domain.NetStatusNetworkErr {
				continue
			}
			return "", out.Status, out.Err
		}
		if len(raw) == 0 {
			return "", domain.NetStatusParseError, fmt.Errorf("empty google translate response")
		}
		sentences, ok := raw[0].([]any)
		if !ok {
			return "", domain.NetStatusParseError, fmt.Errorf("unexpected google translate payload")
		}
		var b strings.Builder
		for _, s := range sentences {
			pair, ok := s.([]any)
			if !ok || len(pair) == 0 {
				continue
			}
			if text, ok := pair[0].(string); ok {
				b.WriteString(text)
			}
		}
		return b.String(), domain.NetStatusSuccess, nil
	}
	return "", lastStatus, lastErr
}

// MyMemoryTranslateProvider calls MyMemory translation API via netclient.
type MyMemoryTranslateProvider struct {
	Client  *netclient.Client
	BaseURL string
}

func (p *MyMemoryTranslateProvider) Name() string       { return "mymemory" }
func (p *MyMemoryTranslateProvider) Version() string    { return "v1" }
func (p *MyMemoryTranslateProvider) MaxChunkRunes() int { return 450 }

func detectMyMemoryLangPair(text string) string {
	for _, r := range text {
		if (r >= 0x3040 && r <= 0x30FF) || (r >= 0xFF66 && r <= 0xFF9F) {
			return "ja|zh-CN"
		}
	}
	return "en|zh-CN"
}

func (p *MyMemoryTranslateProvider) TranslateChunk(ctx context.Context, chunk string) (string, domain.NetStatusCode, error) {
	base := strings.TrimRight(p.BaseURL, "/")
	if base == "" {
		base = "https://api.mymemory.translated.net"
	}
	langPair := detectMyMemoryLangPair(chunk)
	reqURL := fmt.Sprintf("%s/get?q=%s&langpair=%s", base, url.QueryEscape(chunk), url.QueryEscape(langPair))
	var resp struct {
		ResponseStatus json.Number `json:"responseStatus"`
		ResponseData   struct {
			TranslatedText string `json:"translatedText"`
		} `json:"responseData"`
	}
	out := p.Client.RequestJSON(ctx, http.MethodGet, reqURL, nil, domain.NetRequestOptions{TimeoutMs: 6000}, &resp)
	if !out.OK() {
		return "", out.Status, out.Err
	}
	code, err := resp.ResponseStatus.Int64()
	if err != nil || code != 200 {
		return "", domain.NetStatusNetworkErr, fmt.Errorf("mymemory status %s", resp.ResponseStatus.String())
	}
	if reTranslateLimitError.MatchString(resp.ResponseData.TranslatedText) {
		return "", domain.NetStatusRateLimited, fmt.Errorf("mymemory query limit exceeded")
	}
	return resp.ResponseData.TranslatedText, domain.NetStatusSuccess, nil
}
