package metadata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gal-launcher-v2/internal/domain"
)

// TranslateProvider translates a bounded chunk of text into Chinese.
type TranslateProvider interface {
	Name() string
	Version() string
	MaxChunkRunes() int
	TranslateChunk(ctx context.Context, chunk string) (string, domain.NetStatusCode, error)
}

// TranslationCacheEntry stores a cached full-text translation keyed by
// (sourceHash, providerVersion).
type TranslationCacheEntry struct {
	SourceHash      string
	ProviderVersion string
	TranslatedText  string
	Status          domain.TranslationStatus
	UpdatedAt       string
}

// TranslationCache caches completed translations by (sourceHash, providerVersion).
type TranslationCache interface {
	Get(ctx context.Context, sourceHash, providerVersion string) (TranslationCacheEntry, bool, error)
	Put(ctx context.Context, entry TranslationCacheEntry) error
}

// HashDescription returns the SHA-256 hex digest of normalized description text.
func HashDescription(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

var reTranslateLimitError = regexp.MustCompile(`(?i)QUERY LENGTH LIMIT EXCEEDED|MAX ALLOWED QUERY`)

func hasHanzi(s string) bool {
	for _, r := range s {
		if r >= 0x3400 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

// IsAlreadyChinese reports whether text is already predominantly Chinese without
// Japanese Kana and without provider error banners.
func IsAlreadyChinese(text string) bool {
	if reTranslateLimitError.MatchString(text) {
		return false
	}
	var han, latin, kana int
	for _, r := range text {
		switch {
		case r >= 0x3400 && r <= 0x9FFF:
			han++
		case (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z'):
			latin++
		case r >= 0x3040 && r <= 0x30FF:
			kana++
		}
	}
	return han >= 20 && kana == 0 && han >= latin
}

// AcceptableTranslation verifies that translated output is non-empty and
// contains Hanzi when translating non-CJK source text.
func AcceptableTranslation(source, translated string) bool {
	v := strings.TrimSpace(translated)
	if v == "" || reTranslateLimitError.MatchString(v) {
		return false
	}
	if hasHanzi(source) {
		return true
	}
	return hasHanzi(v)
}

// ChunkText splits text into chunks of at most maxRunes without dropping or
// truncating any content, preferring paragraph then sentence boundaries.
func ChunkText(text string, maxRunes int) []string {
	if text == "" {
		return nil
	}
	if maxRunes <= 0 {
		maxRunes = 450
	}
	paragraphs := strings.Split(text, "\n")
	var chunks []string
	var current strings.Builder
	curRunes := 0

	flush := func() {
		if current.Len() > 0 {
			chunks = append(chunks, current.String())
			current.Reset()
			curRunes = 0
		}
	}

	appendSegment := func(seg string) {
		segRunes := utf8.RuneCountInString(seg)
		if segRunes == 0 {
			return
		}
		if curRunes > 0 && curRunes+1+segRunes <= maxRunes {
			current.WriteByte('\n')
			current.WriteString(seg)
			curRunes += 1 + segRunes
			return
		}
		if curRunes > 0 {
			flush()
		}
		if segRunes <= maxRunes {
			current.WriteString(seg)
			curRunes = segRunes
			return
		}
		runes := []rune(seg)
		for start := 0; start < len(runes); {
			end := start + maxRunes
			if end >= len(runes) {
				chunks = append(chunks, string(runes[start:]))
				break
			}
			split := end
			for i := end - 1; i > start+maxRunes/2; i-- {
				switch runes[i] {
				case '。', '！', '？', '.', '!', '?', ' ':
					split = i + 1
					i = 0
				}
			}
			chunks = append(chunks, string(runes[start:split]))
			start = split
		}
	}

	for _, p := range paragraphs {
		if strings.TrimSpace(p) == "" {
			continue
		}
		appendSegment(p)
	}
	flush()
	if len(chunks) == 0 && strings.TrimSpace(text) != "" {
		return []string{text}
	}
	return chunks
}

// TranslationOutcome holds the full result of translating a description.
type TranslationOutcome struct {
	Text          string
	Original      string
	DescriptionZh string
	SourceHash    string
	Status        domain.TranslationStatus
	UsedFallback  bool
	FromCache     bool
	UpdatedAt     string
	ErrMessage    string
}

// Translator translates descriptions across chunked providers with caching and
// failure-safe preservation of existing Chinese and original text.
type Translator struct {
	Primary  TranslateProvider
	Fallback TranslateProvider
	Cache    TranslationCache
	Now      func() time.Time
}

// TranslateDescription translates sourceText if enabled by settings for
// sourceProviderID. Disabled translation produces zero requests and zero cache hits.
func (t *Translator) TranslateDescription(
	ctx context.Context,
	settings domain.ProviderSettings,
	sourceProviderID string,
	sourceText string,
	existingZh string,
	force bool,
) TranslationOutcome {
	now := time.Now
	if t != nil && t.Now != nil {
		now = t.Now
	}
	updatedAt := now().UTC().Format(time.RFC3339)
	normalized := strings.TrimSpace(regexp.MustCompile(`\n{3,}`).ReplaceAllString(StripMarkup(sourceText), "\n\n"))
	hash := HashDescription(normalized)

	if normalized == "" {
		return TranslationOutcome{
			Text:          "",
			Original:      "",
			DescriptionZh: existingZh,
			SourceHash:    hash,
			Status:        domain.TranslationEmpty,
			UpdatedAt:     updatedAt,
		}
	}

	translationAllowed := false
	if sourceProviderID != "" {
		translationAllowed = domain.CanProviderServe(settings, sourceProviderID, domain.CapabilityTranslation)
	} else {
		translationAllowed = len(domain.ActiveProvidersFor(settings, domain.CapabilityTranslation)) > 0
	}
	if !translationAllowed {
		return TranslationOutcome{
			Text:          normalized,
			Original:      normalized,
			DescriptionZh: existingZh,
			SourceHash:    hash,
			Status:        domain.TranslationEmpty,
			UpdatedAt:     updatedAt,
		}
	}

	if IsAlreadyChinese(normalized) {
		return TranslationOutcome{
			Text:          normalized,
			Original:      normalized,
			DescriptionZh: normalized,
			SourceHash:    hash,
			Status:        domain.TranslationAlreadyZh,
			UpdatedAt:     updatedAt,
		}
	}

	if t == nil || (t.Primary == nil && t.Fallback == nil) {
		return TranslationOutcome{
			Text:          normalized,
			Original:      normalized,
			DescriptionZh: existingZh,
			SourceHash:    hash,
			Status:        domain.TranslationFailed,
			UpdatedAt:     updatedAt,
			ErrMessage:    "翻译服务未配置",
		}
	}

	providerVer := t.providerVersion()
	if !force && t.Cache != nil {
		if cached, ok, err := t.Cache.Get(ctx, hash, providerVer); err == nil && ok && cached.TranslatedText != "" {
			return TranslationOutcome{
				Text:          cached.TranslatedText,
				Original:      normalized,
				DescriptionZh: cached.TranslatedText,
				SourceHash:    hash,
				Status:        cached.Status,
				FromCache:     true,
				UpdatedAt:     cached.UpdatedAt,
			}
		}
	}

	chunkLimit := 450
	if t.Primary != nil && t.Primary.MaxChunkRunes() > 0 {
		chunkLimit = t.Primary.MaxChunkRunes()
	} else if t.Fallback != nil && t.Fallback.MaxChunkRunes() > 0 {
		chunkLimit = t.Fallback.MaxChunkRunes()
	}
	chunks := ChunkText(normalized, chunkLimit)
	translatedParts := make([]string, len(chunks))
	failedChunks := 0
	usedFallback := false
	var lastErrMsg string

	for i, chunk := range chunks {
		if ctx.Err() != nil {
			return TranslationOutcome{
				Text:          normalized,
				Original:      normalized,
				DescriptionZh: existingZh,
				SourceHash:    hash,
				Status:        domain.TranslationFailed,
				UpdatedAt:     updatedAt,
				ErrMessage:    ctx.Err().Error(),
			}
		}

		var outChunk string
		if t.Primary != nil {
			cand, status, err := t.Primary.TranslateChunk(ctx, chunk)
			if err == nil && status == domain.NetStatusSuccess && AcceptableTranslation(chunk, cand) {
				outChunk = strings.TrimSpace(cand)
			} else if err != nil && strings.TrimSpace(err.Error()) != "" {
				lastErrMsg = strings.TrimSpace(err.Error())
			} else if status != domain.NetStatusSuccess {
				lastErrMsg = fmt.Sprintf("翻译服务返回状态异常（%s）", status)
			} else {
				lastErrMsg = "翻译服务返回空内容或无效译文"
			}
		}
		if outChunk == "" && t.Fallback != nil {
			cand, fbUsed, fbErr := translateWithFallback(ctx, t.Fallback, chunk)
			if fbErr == nil && cand != "" {
				outChunk = cand
				usedFallback = fbUsed
			} else if fbErr != nil && strings.TrimSpace(fbErr.Error()) != "" {
				lastErrMsg = strings.TrimSpace(fbErr.Error())
			}
		}
		if outChunk == "" {
			translatedParts[i] = chunk
			failedChunks++
		} else {
			translatedParts[i] = outChunk
		}
	}

	if failedChunks == len(chunks) {
		return TranslationOutcome{
			Text:          normalized,
			Original:      normalized,
			DescriptionZh: existingZh,
			SourceHash:    hash,
			Status:        domain.TranslationFailed,
			UsedFallback:  usedFallback,
			UpdatedAt:     updatedAt,
			ErrMessage:    lastErrMsg,
		}
	}

	joined := strings.TrimSpace(strings.Join(translatedParts, "\n"))
	status := domain.TranslationSuccess
	if failedChunks > 0 {
		status = domain.TranslationPartial
	}

	if status == domain.TranslationSuccess && t.Cache != nil {
		if err := t.Cache.Put(ctx, TranslationCacheEntry{
			SourceHash:      hash,
			ProviderVersion: providerVer,
			TranslatedText:  joined,
			Status:          status,
			UpdatedAt:       updatedAt,
		}); err != nil {
			return TranslationOutcome{
				Text:          joined,
				Original:      normalized,
				DescriptionZh: joined,
				SourceHash:    hash,
				Status:        status,
				UsedFallback:  usedFallback,
				UpdatedAt:     updatedAt,
			}
		}
	}

	descZh := joined
	errMsg := ""
	if status == domain.TranslationPartial {
		errMsg = lastErrMsg
		if errMsg == "" {
			errMsg = fmt.Sprintf("共有 %d/%d 段翻译失败", failedChunks, len(chunks))
		}
		// Never report "partial" when the partial output is discarded in favor of existingZh.
		if existingZh != "" {
			descZh = existingZh
			status = domain.TranslationFailed
		}
	}
	return TranslationOutcome{
		Text:          joined,
		Original:      normalized,
		DescriptionZh: descZh,
		SourceHash:    hash,
		Status:        status,
		UsedFallback:  usedFallback,
		UpdatedAt:     updatedAt,
		ErrMessage:    errMsg,
	}
}

func translateWithFallback(ctx context.Context, fb TranslateProvider, chunk string) (string, bool, error) {
	fbLimit := fb.MaxChunkRunes()
	if fbLimit <= 0 || utf8.RuneCountInString(chunk) <= fbLimit {
		cand, status, err := fb.TranslateChunk(ctx, chunk)
		if err != nil {
			return "", false, err
		}
		if status != domain.NetStatusSuccess {
			return "", false, fmt.Errorf("备选翻译返回状态异常（%s）", status)
		}
		if !AcceptableTranslation(chunk, cand) {
			return "", false, fmt.Errorf("备选翻译返回空内容或无效译文")
		}
		return strings.TrimSpace(cand), true, nil
	}
	subChunks := ChunkText(chunk, fbLimit)
	if len(subChunks) == 0 {
		return "", false, nil
	}
	parts := make([]string, 0, len(subChunks))
	for _, sub := range subChunks {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		cand, status, err := fb.TranslateChunk(ctx, sub)
		if err != nil {
			return "", false, err
		}
		if status != domain.NetStatusSuccess {
			return "", false, fmt.Errorf("备选翻译返回状态异常（%s）", status)
		}
		if !AcceptableTranslation(sub, cand) {
			return "", false, fmt.Errorf("备选翻译返回空内容或无效译文")
		}
		parts = append(parts, strings.TrimSpace(cand))
	}
	return strings.Join(parts, "\n"), true, nil
}
