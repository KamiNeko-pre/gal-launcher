package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const (
	defaultLLMMaxChunkRunes = 1500
	defaultLLMTimeoutMs     = 25000
	minLLMTimeoutMs         = 2000
	maxLLMTimeoutMs         = 120000
)

var reThinkBlock = regexp.MustCompile(`(?is)<think>.*?</think>`)

// LLMTranslateProvider translates text chunks into Simplified Chinese via an
// OpenAI-compatible /v1/chat/completions endpoint (OpenAI, DeepSeek, Ollama, etc.).
type LLMTranslateProvider struct {
	Client    *netclient.Client
	Endpoint  string
	Model     string
	APIKey    string
	TimeoutMs int
}

func (p *LLMTranslateProvider) Name() string {
	return "llm-openai"
}

// Version encodes model and sanitized endpoint host so changing either
// automatically invalidates mismatched cache entries without exposing credentials.
func (p *LLMTranslateProvider) Version() string {
	host := "default"
	if u, err := url.Parse(strings.TrimSpace(p.Endpoint)); err == nil && u.Host != "" {
		host = strings.ToLower(u.Host)
	}
	model := strings.TrimSpace(p.Model)
	if model == "" {
		model = "default"
	}
	return model + "@" + host
}

func (p *LLMTranslateProvider) MaxChunkRunes() int {
	return defaultLLMMaxChunkRunes
}

// NormalizeChatCompletionsURL normalizes OpenAI-compatible base URLs to .../chat/completions.
func NormalizeChatCompletionsURL(endpoint string) (string, error) {
	raw := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if raw == "" {
		return "", domain.NewError(domain.ErrValidation, "LLM 接口地址不能为空")
	}
	u, err := url.Parse(raw)
	if err != nil || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") || strings.TrimSpace(u.Host) == "" {
		return "", domain.NewError(domain.ErrValidation, "LLM 接口地址无效，必须为 http 或 https URL")
	}
	lowerPath := strings.ToLower(strings.TrimRight(u.Path, "/"))
	switch {
	case strings.HasSuffix(lowerPath, "/chat/completions"):
		// Already complete.
	case strings.HasSuffix(lowerPath, "/v1"):
		u.Path = strings.TrimRight(u.Path, "/") + "/chat/completions"
	case lowerPath == "":
		u.Path = "/v1/chat/completions"
	default:
		u.Path = strings.TrimRight(u.Path, "/") + "/v1/chat/completions"
	}
	return u.String(), nil
}

func (p *LLMTranslateProvider) effectiveTimeoutMs() int {
	if p.TimeoutMs <= 0 {
		return defaultLLMTimeoutMs
	}
	if p.TimeoutMs < minLLMTimeoutMs {
		return minLLMTimeoutMs
	}
	if p.TimeoutMs > maxLLMTimeoutMs {
		return maxLLMTimeoutMs
	}
	return p.TimeoutMs
}

// TranslateChunk translates one text chunk using the configured OpenAI-compatible API.
// Sensitive credentials are never included in returned error messages.
func (p *LLMTranslateProvider) TranslateChunk(ctx context.Context, chunk string) (string, domain.NetStatusCode, error) {
	if p == nil || p.Client == nil {
		return "", domain.NetStatusNetworkErr, fmt.Errorf("llm client not configured")
	}
	if strings.TrimSpace(chunk) == "" {
		return "", domain.NetStatusSuccess, nil
	}
	targetURL, err := NormalizeChatCompletionsURL(p.Endpoint)
	if err != nil {
		return "", domain.NetStatusNetworkErr, err
	}
	model := strings.TrimSpace(p.Model)
	if model == "" {
		return "", domain.NetStatusNetworkErr, domain.NewError(domain.ErrValidation, "LLM 模型名称不能为空")
	}

	reqBody := map[string]any{
		"model":       model,
		"temperature": 0.2,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": "你是专业的视觉小说与 Galgame 本地化译者。请将用户提供的游戏简介准确、自然地翻译为简体中文，保留专有名词与段落换行，只输出译文正文，不要添加解释或前后缀。",
			},
			{
				"role":    "user",
				"content": chunk,
			},
		},
	}

	headers := map[string]string{
		"Content-Type": "application/json",
	}
	if key := strings.TrimSpace(p.APIKey); key != "" {
		headers["Authorization"] = "Bearer " + key
	}

	raw, _, out := p.Client.FetchBytes(ctx, http.MethodPost, targetURL, reqBody, domain.NetRequestOptions{
		TimeoutMs:  p.effectiveTimeoutMs(),
		MaxRetries: 0,
		Headers:    headers,
	})
	if !out.OK() {
		st, clsErr := classifyLLMOutcome(out)
		return "", st, clsErr
	}

	var resp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error,omitempty"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", domain.NetStatusParseError, fmt.Errorf("llm response parse error: %w", err)
	}
	if resp.Error != nil && strings.TrimSpace(resp.Error.Message) != "" {
		return "", domain.NetStatusNetworkErr, fmt.Errorf("llm api error: %s", sanitizeLLMError(resp.Error.Message, p.APIKey))
	}
	if len(resp.Choices) == 0 {
		return "", domain.NetStatusParseError, fmt.Errorf("llm returned empty choices")
	}
	text := reThinkBlock.ReplaceAllString(resp.Choices[0].Message.Content, "")
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) == 0 {
		return "", domain.NetStatusParseError, fmt.Errorf("llm returned empty content")
	}
	return text, domain.NetStatusSuccess, nil
}

func classifyLLMOutcome(out netclient.Outcome) (domain.NetStatusCode, error) {
	if out.Status == domain.NetStatusCancelled {
		return domain.NetStatusCancelled, out.Err
	}
	if out.Status == domain.NetStatusRateLimited || out.HTTPStatus == http.StatusTooManyRequests {
		return domain.NetStatusRateLimited, fmt.Errorf("llm rate limited (HTTP 429)")
	}
	if out.HTTPStatus == http.StatusUnauthorized || out.HTTPStatus == http.StatusForbidden {
		return domain.NetStatusNetworkErr, fmt.Errorf("llm auth failed (HTTP %d)", out.HTTPStatus)
	}
	if out.Diagnostic.ErrorKind == "timeout" || errors.Is(out.Err, context.DeadlineExceeded) {
		return domain.NetStatusNetworkErr, fmt.Errorf("llm request timeout")
	}
	if out.HTTPStatus >= 400 {
		return domain.NetStatusNetworkErr, fmt.Errorf("llm http error %d", out.HTTPStatus)
	}
	if out.Err != nil {
		return out.Status, fmt.Errorf("llm transport error: %s", out.Diagnostic.ErrorKind)
	}
	return out.Status, fmt.Errorf("llm request failed")
}

func sanitizeLLMError(msg, apiKey string) string {
	cleaned := strings.TrimSpace(msg)
	if k := strings.TrimSpace(apiKey); k != "" {
		cleaned = strings.ReplaceAll(cleaned, k, "***")
	}
	return cleaned
}

// DynamicTranslateProvider wraps a swappable TranslateProvider behind an RWMutex
// so hot-reloading LLM settings never races with concurrent metadata queue translations.
type DynamicTranslateProvider struct {
	mu      sync.RWMutex
	current TranslateProvider
}

// NewDynamicTranslateProvider constructs a DynamicTranslateProvider initialized to initial.
func NewDynamicTranslateProvider(initial TranslateProvider) *DynamicTranslateProvider {
	return &DynamicTranslateProvider{current: initial}
}

// Set atomically swaps the active TranslateProvider.
func (d *DynamicTranslateProvider) Set(next TranslateProvider) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.current = next
	d.mu.Unlock()
}

// Current returns the currently active TranslateProvider.
func (d *DynamicTranslateProvider) Current() TranslateProvider {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	p := d.current
	d.mu.RUnlock()
	return p
}

func (d *DynamicTranslateProvider) Name() string {
	if p := d.Current(); p != nil {
		return p.Name()
	}
	return "dynamic-none"
}

func (d *DynamicTranslateProvider) Version() string {
	if p := d.Current(); p != nil {
		return p.Version()
	}
	return "v0"
}

func (d *DynamicTranslateProvider) MaxChunkRunes() int {
	if p := d.Current(); p != nil {
		return p.MaxChunkRunes()
	}
	return 450
}

func (d *DynamicTranslateProvider) TranslateChunk(ctx context.Context, chunk string) (string, domain.NetStatusCode, error) {
	p := d.Current()
	if p == nil {
		return "", domain.NetStatusNetworkErr, fmt.Errorf("translate provider not configured")
	}
	return p.TranslateChunk(ctx, chunk)
}
