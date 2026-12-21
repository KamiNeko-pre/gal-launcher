package extensions

import (
	"fmt"
	"net/url"
	"strings"

	"gal-launcher-v2/internal/domain"
)

// DefaultBookmarks returns the built-in compliant official search bookmarks.
// Strictly limited to official databases and storefronts (VNDB / YmGal / Bangumi / Steam / DLsite).
func DefaultBookmarks() []CustomBookmark {
	return []CustomBookmark{
		{
			ID:          "vndb",
			Name:        "VNDB",
			URLTemplate: "https://vndb.org/v?sq={originalTitle}",
			BuiltIn:     true,
		},
		{
			ID:          "ymgal",
			Name:        "月幕 Galgame",
			URLTemplate: "https://www.ymgal.games/search?type=ga&keyword={title}",
			BuiltIn:     true,
		},
		{
			ID:          "bangumi",
			Name:        "Bangumi",
			URLTemplate: "https://bgm.tv/subject_search/{title}?cat=4",
			BuiltIn:     true,
		},
		{
			ID:          "steam",
			Name:        "Steam",
			URLTemplate: "https://store.steampowered.com/search/?term={title}",
			BuiltIn:     true,
		},
		{
			ID:          "dlsite",
			Name:        "DLsite",
			URLTemplate: "https://www.dlsite.com/pro/fsr/=/language/jp/keyword/{originalTitle}",
			BuiltIn:     true,
		},
	}
}

// ValidateBookmarks validates and normalizes user-configured search bookmarks.
func ValidateBookmarks(in []CustomBookmark) ([]CustomBookmark, error) {
	out := make([]CustomBookmark, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for i, b := range in {
		id := strings.TrimSpace(b.ID)
		if id == "" {
			id = fmt.Sprintf("bookmark-%d", i+1)
		}
		safeID, err := ValidateSafeID(id)
		if err != nil {
			return nil, domain.NewError(domain.ErrValidation, "书签 ID 非法: "+id)
		}
		if _, dup := seen[safeID]; dup {
			return nil, domain.NewError(domain.ErrValidation, "书签 ID 重复: "+safeID)
		}
		seen[safeID] = struct{}{}

		name := strings.TrimSpace(b.Name)
		if name == "" {
			return nil, domain.NewError(domain.ErrValidation, "书签名称不能为空")
		}
		tpl := strings.TrimSpace(b.URLTemplate)
		if err := validateURLTemplate(tpl); err != nil {
			return nil, err
		}
		out = append(out, CustomBookmark{
			ID:          safeID,
			Name:        name,
			URLTemplate: tpl,
			BuiltIn:     b.BuiltIn,
			Icon:        strings.TrimSpace(b.Icon),
		})
	}
	return out, nil
}

func validateURLTemplate(tpl string) error {
	if tpl == "" {
		return domain.NewError(domain.ErrValidation, "书签 URL 模板不能为空")
	}
	sample := replaceTemplateVars(tpl, "sample", "sample", "sample")
	u, err := url.Parse(sample)
	if err != nil {
		return domain.NewError(domain.ErrValidation, "书签 URL 模板格式无效")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return domain.NewError(domain.ErrValidation, "书签 URL 必须使用 http 或 https 协议")
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return domain.NewError(domain.ErrValidation, "书签 URL 必须包含有效域名")
	}
	// Disallow placing template variables inside scheme or hostname.
	for _, token := range []string{"{title}", "{originalTitle}", "{developer}", "{query}", "{keyword}"} {
		if strings.Contains(tpl, token) {
			idx := strings.Index(tpl, token)
			prefix := tpl[:idx]
			schemeSep := strings.Index(prefix, "://")
			if schemeSep < 0 {
				return domain.NewError(domain.ErrValidation, "模板变量不能出现在协议中")
			}
			afterScheme := prefix[schemeSep+3:]
			if !strings.Contains(afterScheme, "/") && !strings.Contains(afterScheme, "?") {
				return domain.NewError(domain.ErrValidation, "模板变量不能出现在域名中")
			}
		}
	}
	return nil
}

// RenderBookmarkURL expands {title}, {originalTitle}, and {developer} using URL-escaped values.
func RenderBookmarkURL(tpl, title, originalTitle, developer string) string {
	t := strings.TrimSpace(title)
	orig := strings.TrimSpace(originalTitle)
	if t == "" {
		t = orig
	}
	if orig == "" {
		orig = t
	}
	dev := strings.TrimSpace(developer)
	return replaceTemplateVars(tpl, t, orig, dev)
}

func replaceTemplateVars(tpl, title, originalTitle, developer string) string {
	r := strings.NewReplacer(
		"{title}", url.QueryEscape(title),
		"{originalTitle}", url.QueryEscape(originalTitle),
		"{developer}", url.QueryEscape(developer),
		"{query}", url.QueryEscape(title),
		"{keyword}", url.QueryEscape(title),
	)
	return r.Replace(tpl)
}
