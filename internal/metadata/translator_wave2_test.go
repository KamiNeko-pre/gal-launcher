package metadata

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

func TestFileTranslationCachePersistsAndEvicts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translation-cache.json")
	tick := int64(1)
	cache := NewFileTranslationCache(path, 2)
	cache.now = func() time.Time {
		v := atomic.AddInt64(&tick, 1)
		return time.Unix(1700000000+v, 0).UTC()
	}

	ctx := context.Background()
	for _, id := range []string{"h1", "h2", "h3"} {
		if err := cache.Put(ctx, TranslationCacheEntry{
			SourceHash:      id,
			ProviderVersion: "llm@v1",
			TranslatedText:  "译文-" + id,
			Status:          domain.TranslationSuccess,
			UpdatedAt:       "2026-12-02T00:00:00Z",
		}); err != nil {
			t.Fatalf("Put %s failed: %v", id, err)
		}
	}

	// Reload from disk into a fresh instance to verify restart persistence and capacity cap.
	reloaded := NewFileTranslationCache(path, 2)
	if _, ok, _ := reloaded.Get(ctx, "h1", "llm@v1"); ok {
		t.Fatalf("expected oldest entry h1 to be evicted at maxEntries=2")
	}
	got2, ok2, err := reloaded.Get(ctx, "h2", "llm@v1")
	if err != nil || !ok2 || got2.TranslatedText != "译文-h2" {
		t.Fatalf("expected h2 persisted, got ok=%v entry=%+v err=%v", ok2, got2, err)
	}
	got3, ok3, err := reloaded.Get(ctx, "h3", "llm@v1")
	if err != nil || !ok3 || got3.TranslatedText != "译文-h3" {
		t.Fatalf("expected h3 persisted, got ok=%v entry=%+v err=%v", ok3, got3, err)
	}
}

func TestLLMTranslateProviderSuccessAuthAndTimeout(t *testing.T) {
	var authHeader string
	var reqPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		reqPath = r.URL.Path
		switch r.Header.Get("X-Mode") {
		default:
		}
		var body struct {
			Model    string              `json:"model"`
			Messages []map[string]string `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body.Model {
		case "auth-fail":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid key sk-secret-123"}}`))
		case "rate-limit":
			w.WriteHeader(http.StatusTooManyRequests)
		case "slow":
			time.Sleep(150 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"content": "<think>reasoning</think>\n这是一段中文游戏简介。"}},
				},
			})
		}
	}))
	defer srv.Close()

	cli := netclient.NewClient(netclient.Config{Version: "test"})
	p := &LLMTranslateProvider{
		Client:   cli,
		Endpoint: srv.URL + "/v1",
		Model:    "deepseek-chat",
		APIKey:   "sk-secret-123",
	}

	got, st, err := p.TranslateChunk(context.Background(), "A story about summer.")
	if err != nil || st != domain.NetStatusSuccess {
		t.Fatalf("expected success, got status=%s err=%v", st, err)
	}
	if got != "这是一段中文游戏简介。" {
		t.Fatalf("expected <think> stripped translation, got %q", got)
	}
	if reqPath != "/v1/chat/completions" || authHeader != "Bearer sk-secret-123" {
		t.Fatalf("unexpected request path=%q auth=%q", reqPath, authHeader)
	}

	// Auth failure must not leak API key in error.
	p.Model = "auth-fail"
	_, st, err = p.TranslateChunk(context.Background(), "hello")
	if err == nil || st != domain.NetStatusNetworkErr || strings.Contains(err.Error(), "sk-secret-123") {
		t.Fatalf("unexpected auth error handling: st=%s err=%v", st, err)
	}

	// Rate limit classification.
	p.Model = "rate-limit"
	_, st, err = p.TranslateChunk(context.Background(), "hello")
	if err == nil || st != domain.NetStatusRateLimited {
		t.Fatalf("expected NetStatusRateLimited, got st=%s err=%v", st, err)
	}

	// Timeout classification via context deadline.
	p.Model = "slow"
	tCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, _, err = p.TranslateChunk(tCtx, "hello")
	if err == nil {
		t.Fatalf("expected timeout/cancel error")
	}

	// URL normalization check for Ollama root URL.
	ollamaURL, err := NormalizeChatCompletionsURL("http://localhost:11434")
	if err != nil || ollamaURL != "http://localhost:11434/v1/chat/completions" {
		t.Fatalf("unexpected ollama URL: %q err=%v", ollamaURL, err)
	}
}
