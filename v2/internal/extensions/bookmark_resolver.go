package extensions

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"

	"github.com/PuerkitoBio/goquery"
)

const bookmarkPlaceholderToken = "GAL_BOOKMARK_QUERY_PLACEHOLDER_TOKEN"

var searchQueryParamKeys = []string{
	"q", "query", "keyword", "keywords", "kw", "search", "search_query", "searchquery",
	"term", "text", "wd", "word", "s", "sq", "title", "name", "key", "k", "find",
}

var paginationParamKeys = map[string]bool{
	"page": true, "p": true, "pg": true, "offset": true, "start": true, "pn": true, "cursor": true,
}

type knownSiteRule struct {
	domains     []string
	name        string
	urlTemplate string
}

var knownBookmarkSites = []knownSiteRule{
	{domains: []string{"vndb.org"}, name: "VNDB", urlTemplate: "https://vndb.org/v?sq={originalTitle}"},
	{domains: []string{"bgm.tv", "bangumi.tv", "chii.in"}, name: "Bangumi", urlTemplate: "https://bgm.tv/subject_search/{title}?cat=4"},
	{domains: []string{"ymgal.games"}, name: "月幕 Galgame", urlTemplate: "https://www.ymgal.games/search?type=ga&keyword={title}"},
	{domains: []string{"store.steampowered.com", "steampowered.com"}, name: "Steam", urlTemplate: "https://store.steampowered.com/search/?term={title}"},
	{domains: []string{"getchu.com"}, name: "Getchu", urlTemplate: "https://www.getchu.com/php/search.phtml?search_keyword={originalTitle}"},
	{domains: []string{"erogamescape.dyndns.org", "erogamescape.org"}, name: "ErogameScape", urlTemplate: "https://erogamescape.dyndns.org/~ap2/ero/toukei_kaiseki/kensaku.php?category=game&word_category=name&word={originalTitle}&mode=normal"},
	{domains: []string{"moegirl.org.cn"}, name: "萌娘百科", urlTemplate: "https://zh.moegirl.org.cn/index.php?search={title}"},
	{domains: []string{"itch.io"}, name: "itch.io", urlTemplate: "https://itch.io/search?q={originalTitle}"},
	{domains: []string{"github.com"}, name: "GitHub", urlTemplate: "https://github.com/search?q={originalTitle}&type=repositories"},
}

// ResolveBookmarkURL inspects any pasted search or game page URL and derives a usable bookmark search template.
func ResolveBookmarkURL(ctx context.Context, client *netclient.Client, rawURL string) (ResolvedBookmarkURL, error) {
	parsed, err := normalizeHTTPURL(rawURL)
	if err != nil {
		return ResolvedBookmarkURL{}, err
	}
	raw := parsed.String()

	if containsBookmarkToken(rawURL) {
		trimmed := strings.TrimSpace(rawURL)
		if !strings.Contains(trimmed, "://") {
			trimmed = "https://" + trimmed
		}
		if err := validateURLTemplate(trimmed); err != nil {
			return ResolvedBookmarkURL{}, err
		}
		return ResolvedBookmarkURL{
			Name:        deriveSiteName(parsed, ""),
			URLTemplate: trimmed,
			SourceKind:  "template",
			Note:        "已保留 URL 中的搜索词占位符",
		}, nil
	}

	if tpl, ok := extractFromQueryParams(parsed); ok {
		return ResolvedBookmarkURL{
			Name:        deriveSiteName(parsed, ""),
			URLTemplate: tpl,
			SourceKind:  "query_param",
			Note:        "已从网址搜索参数自动替换关键词",
		}, nil
	}

	if tpl, ok := extractFromSearchPath(parsed); ok {
		return ResolvedBookmarkURL{
			Name:        deriveSiteName(parsed, ""),
			URLTemplate: tpl,
			SourceKind:  "search_path",
			Note:        "已从搜索路径自动替换关键词",
		}, nil
	}

	if known, ok := matchKnownSiteRule(parsed); ok {
		known.SourceKind = "known_site"
		known.Note = "已按该站点官方检索入口生成搜索模板"
		return known, nil
	}

	if client == nil {
		return ResolvedBookmarkURL{}, domain.NewError(domain.ErrNoMatch, "该链接不是搜索结果页，也未命中内置站点规则；请先在网站内搜一次任意词后再复制搜索结果页链接。")
	}

	resolved, htmlErr := probeHTMLSearchTemplate(ctx, client, raw, parsed)
	if htmlErr != nil {
		return ResolvedBookmarkURL{}, htmlErr
	}
	return resolved, nil
}

func normalizeHTTPURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, domain.NewError(domain.ErrValidation, "请输入要解析的网址")
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, domain.NewError(domain.ErrValidation, "网址格式无效，请检查后重试")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, domain.NewError(domain.ErrValidation, "仅支持 http:// 或 https:// 网址")
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return nil, domain.NewError(domain.ErrValidation, "网址缺少有效域名")
	}
	return u, nil
}

func containsBookmarkToken(s string) bool {
	for _, token := range []string{"{title}", "{originalTitle}", "{developer}", "{query}", "{keyword}"} {
		if strings.Contains(s, token) {
			return true
		}
	}
	return false
}

func extractFromQueryParams(u *url.URL) (string, bool) {
	q := u.Query()
	if len(q) == 0 {
		return "", false
	}
	keyMap := make(map[string]string, len(q))
	for k := range q {
		keyMap[strings.ToLower(k)] = k
	}
	matchedKey := ""
	for _, candidate := range searchQueryParamKeys {
		if origKey, exists := keyMap[candidate]; exists && strings.TrimSpace(q.Get(origKey)) != "" {
			matchedKey = origKey
			break
		}
	}
	if matchedKey == "" {
		return "", false
	}

	clone := *u
	clone.Fragment = ""
	nextQ := clone.Query()
	for pKey := range nextQ {
		if paginationParamKeys[strings.ToLower(pKey)] && !strings.EqualFold(pKey, matchedKey) {
			nextQ.Del(pKey)
		}
	}
	placeholder := "{originalTitle}"
	if preferChinesePlaceholder(u.Hostname()) {
		placeholder = "{title}"
	}
	nextQ.Set(matchedKey, bookmarkPlaceholderToken)
	clone.RawQuery = strings.ReplaceAll(nextQ.Encode(), bookmarkPlaceholderToken, placeholder)
	tpl := clone.String()
	if err := validateURLTemplate(tpl); err != nil {
		return "", false
	}
	return tpl, true
}

func extractFromSearchPath(u *url.URL) (string, bool) {
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segments) < 2 {
		return "", false
	}
	placeholder := "{originalTitle}"
	if preferChinesePlaceholder(u.Hostname()) {
		placeholder = "{title}"
	}
	replaced := false
	for i := 0; i < len(segments)-1; i++ {
		segLower := strings.ToLower(segments[i])
		nextVal := strings.TrimSpace(segments[i+1])
		if nextVal == "" {
			continue
		}
		if segLower == "subject_search" || segLower == "keyword" || segLower == "keywords" {
			segments[i+1] = bookmarkPlaceholderToken
			replaced = true
			break
		}
		if (segLower == "search" || segLower == "find" || segLower == "s") && i == len(segments)-2 {
			segments[i+1] = bookmarkPlaceholderToken
			replaced = true
			break
		}
	}
	if !replaced {
		return "", false
	}
	clone := *u
	clone.Fragment = ""
	clone.RawPath = ""
	clone.Path = "/" + strings.Join(segments, "/")
	if u.RawQuery != "" {
		q := clone.Query()
		for pKey := range q {
			if paginationParamKeys[strings.ToLower(pKey)] {
				q.Del(pKey)
			}
		}
		clone.RawQuery = q.Encode()
	}
	tpl := strings.ReplaceAll(clone.String(), bookmarkPlaceholderToken, placeholder)
	if err := validateURLTemplate(tpl); err != nil {
		return "", false
	}
	return tpl, true
}

func matchKnownSiteRule(u *url.URL) (ResolvedBookmarkURL, bool) {
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if hostHasDomain(host, "dlsite.com") {
		channel := "pro"
		for _, seg := range strings.Split(strings.Trim(u.Path, "/"), "/") {
			switch strings.ToLower(seg) {
			case "pro", "maniax", "home", "books", "girls", "bl":
				channel = strings.ToLower(seg)
			}
		}
		tpl := "https://www.dlsite.com/" + channel + "/fsr/=/language/jp/keyword/{originalTitle}"
		return ResolvedBookmarkURL{Name: "DLsite", URLTemplate: tpl}, true
	}
	if hostHasDomain(host, "wikipedia.org") {
		tpl := u.Scheme + "://" + u.Host + "/w/index.php?search={originalTitle}"
		return ResolvedBookmarkURL{Name: "Wikipedia", URLTemplate: tpl}, true
	}
	for _, rule := range knownBookmarkSites {
		for _, dom := range rule.domains {
			if hostHasDomain(host, dom) {
				return ResolvedBookmarkURL{
					Name:        rule.name,
					URLTemplate: rule.urlTemplate,
				}, true
			}
		}
	}
	return ResolvedBookmarkURL{}, false
}

func hostHasDomain(host, suffix string) bool {
	return host == suffix || strings.HasSuffix(host, "."+suffix)
}

func preferChinesePlaceholder(host string) bool {
	h := strings.ToLower(host)
	return hostHasDomain(h, "bgm.tv") ||
		hostHasDomain(h, "bangumi.tv") ||
		hostHasDomain(h, "ymgal.games") ||
		hostHasDomain(h, "moegirl.org.cn")
}

func probeHTMLSearchTemplate(ctx context.Context, client *netclient.Client, rawURL string, pageURL *url.URL) (ResolvedBookmarkURL, error) {
	htmlText, _, out := client.FetchText(ctx, http.MethodGet, rawURL, nil, domain.NetRequestOptions{
		TimeoutMs:  8000,
		MaxRetries: 0,
	})
	if !out.OK() {
		if out.Status == domain.NetStatusCancelled {
			return ResolvedBookmarkURL{}, domain.NewError(domain.ErrCancelled, "已取消解析网页")
		}
		return ResolvedBookmarkURL{}, domain.WrapError(
			domain.ErrNetwork,
			"bookmark-probe-fetch",
			"无法读取该网页以探测搜索入口，可尝试直接在该网站搜一次关键词后复制搜索结果页网址",
			out.Diagnostic.Message,
			out.Err,
		)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(htmlText))
	if err != nil {
		return ResolvedBookmarkURL{}, domain.NewError(domain.ErrNoMatch, "网页内容解析失败，请直接复制站内搜索结果页网址")
	}

	siteName := deriveSiteName(pageURL, extractHTMLSiteName(doc))

	// 1. JSON-LD SearchAction (Schema.org)
	if tpl, ok := extractJSONLDSearchAction(doc, pageURL); ok {
		return ResolvedBookmarkURL{
			Name:        siteName,
			URLTemplate: tpl,
			SourceKind:  "schema_org",
			Note:        "已从网页结构化搜索声明识别搜索地址",
		}, nil
	}

	// 2. OpenSearch description XML (<link rel="search">)
	if osURL, ok := extractOpenSearchURL(doc, pageURL); ok {
		if tpl, shortName, ok := fetchOpenSearchTemplate(ctx, client, osURL); ok {
			if shortName != "" {
				siteName = shortName
			}
			return ResolvedBookmarkURL{
				Name:        siteName,
				URLTemplate: tpl,
				SourceKind:  "opensearch",
				Note:        "已从网站 OpenSearch 描述识别站内搜索",
			}, nil
		}
	}

	// 3. Static GET HTML search <form>
	if tpl, ok := extractHTMLSearchForm(doc, pageURL); ok {
		return ResolvedBookmarkURL{
			Name:        siteName,
			URLTemplate: tpl,
			SourceKind:  "html_form",
			Note:        "已从网页站内搜索表单自动生成搜索模板",
		}, nil
	}

	return ResolvedBookmarkURL{}, domain.NewError(
		domain.ErrNoMatch,
		"未能从该页面识别静态搜索入口（可能由前端脚本动态加载）。建议先在该网站随便搜索一个词，再把搜索结果页链接贴过来即可自动生成。",
	)
}

func extractHTMLSiteName(doc *goquery.Document) string {
	for _, selector := range []string{
		`meta[property="og:site_name"]`,
		`meta[name="application-name"]`,
	} {
		if content, exists := doc.Find(selector).First().Attr("content"); exists {
			if cleaned := strings.TrimSpace(content); cleaned != "" {
				return cleaned
			}
		}
	}
	title := strings.TrimSpace(doc.Find("title").First().Text())
	for _, sep := range []string{" - ", " | ", "｜", " — ", " :: ", " / "} {
		if parts := strings.Split(title, sep); len(parts) >= 2 {
			tail := strings.TrimSpace(parts[len(parts)-1])
			if tail != "" && len([]rune(tail)) <= 32 {
				return tail
			}
		}
	}
	return ""
}

func deriveSiteName(u *url.URL, hint string) string {
	if trimmed := strings.TrimSpace(hint); trimmed != "" {
		return trimmed
	}
	if known, ok := matchKnownSiteRule(u); ok {
		return known.Name
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if host == "" {
		return "自定义书签"
	}
	parts := strings.Split(host, ".")
	base := parts[0]
	if base == "" {
		return host
	}
	return strings.ToUpper(base[:1]) + base[1:]
}

func extractJSONLDSearchAction(doc *goquery.Document, baseURL *url.URL) (string, bool) {
	var found string
	doc.Find(`script[type="application/ld+json"]`).EachWithBreak(func(_ int, sel *goquery.Selection) bool {
		raw := strings.TrimSpace(sel.Text())
		if raw == "" {
			return true
		}
		var data any
		if err := json.Unmarshal([]byte(raw), &data); err != nil {
			return true
		}
		if target := walkSearchActionTarget(data); target != "" {
			if normalized, ok := normalizeTemplatePlaceholders(baseURL, target); ok {
				found = normalized
				return false
			}
		}
		return true
	})
	return found, found != ""
}

func walkSearchActionTarget(node any) string {
	switch v := node.(type) {
	case []any:
		for _, item := range v {
			if t := walkSearchActionTarget(item); t != "" {
				return t
			}
		}
	case map[string]any:
		if typ, ok := v["@type"].(string); ok && strings.EqualFold(strings.TrimSpace(typ), "SearchAction") {
			if t := extractTargetTemplate(v["target"]); t != "" {
				return t
			}
		}
		for _, child := range v {
			if t := walkSearchActionTarget(child); t != "" {
				return t
			}
		}
	}
	return ""
}

func extractTargetTemplate(target any) string {
	switch tv := target.(type) {
	case string:
		return strings.TrimSpace(tv)
	case map[string]any:
		if ut, ok := tv["urlTemplate"].(string); ok {
			return strings.TrimSpace(ut)
		}
	case []any:
		for _, item := range tv {
			if t := extractTargetTemplate(item); t != "" {
				return t
			}
		}
	}
	return ""
}

func extractOpenSearchURL(doc *goquery.Document, baseURL *url.URL) (string, bool) {
	var resolved string
	doc.Find(`link[rel~="search"]`).EachWithBreak(func(_ int, sel *goquery.Selection) bool {
		typ, _ := sel.Attr("type")
		if typ != "" && !strings.Contains(strings.ToLower(typ), "opensearchdescription") {
			return true
		}
		href, exists := sel.Attr("href")
		if !exists || strings.TrimSpace(href) == "" {
			return true
		}
		ref, err := url.Parse(strings.TrimSpace(href))
		if err != nil {
			return true
		}
		resolved = baseURL.ResolveReference(ref).String()
		return false
	})
	return resolved, resolved != ""
}

type openSearchDoc struct {
	ShortName string `xml:"ShortName"`
	Urls      []struct {
		Type     string `xml:"type,attr"`
		Method   string `xml:"method,attr"`
		Template string `xml:"template,attr"`
	} `xml:"Url"`
}

func fetchOpenSearchTemplate(ctx context.Context, client *netclient.Client, osURL string) (string, string, bool) {
	xmlText, _, out := client.FetchText(ctx, http.MethodGet, osURL, nil, domain.NetRequestOptions{
		TimeoutMs:  6000,
		MaxRetries: 0,
	})
	if !out.OK() || strings.TrimSpace(xmlText) == "" {
		return "", "", false
	}
	var doc openSearchDoc
	if err := xml.Unmarshal([]byte(xmlText), &doc); err != nil {
		return "", "", false
	}
	baseURL, _ := url.Parse(osURL)
	var fallback string
	for _, u := range doc.Urls {
		if u.Method != "" && !strings.EqualFold(strings.TrimSpace(u.Method), http.MethodGet) {
			continue
		}
		tpl, ok := normalizeTemplatePlaceholders(baseURL, u.Template)
		if !ok {
			continue
		}
		typLower := strings.ToLower(strings.TrimSpace(u.Type))
		if typLower == "" || strings.Contains(typLower, "text/html") || strings.Contains(typLower, "xhtml") {
			return tpl, strings.TrimSpace(doc.ShortName), true
		}
		if fallback == "" {
			fallback = tpl
		}
	}
	if fallback != "" {
		return fallback, strings.TrimSpace(doc.ShortName), true
	}
	return "", "", false
}

var reSchemaPlaceholder = regexp.MustCompile(`\{([a-zA-Z0-9_?:-]+)\}`)

func normalizeTemplatePlaceholders(baseURL *url.URL, rawTemplate string) (string, bool) {
	trimmed := strings.TrimSpace(rawTemplate)
	if trimmed == "" {
		return "", false
	}
	replaced := reSchemaPlaceholder.ReplaceAllStringFunc(trimmed, func(match string) string {
		inner := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(match, "{"), "}"), "?")
		switch strings.ToLower(inner) {
		case "searchterms", "search_term_string", "searchterm", "query", "keyword", "keywords", "q", "title", "originaltitle":
			return "{originalTitle}"
		default:
			if strings.HasSuffix(match, "?}") {
				return ""
			}
			return ""
		}
	})
	replaced = strings.TrimRight(replaced, "&?")
	if !strings.Contains(replaced, "{originalTitle}") {
		return "", false
	}
	if baseURL != nil {
		checkSample := strings.ReplaceAll(replaced, "{originalTitle}", "sample")
		if parsed, err := url.Parse(checkSample); err == nil {
			abs := baseURL.ResolveReference(parsed)
			// Restore placeholder from sample cleanly if base was relative.
			if !strings.Contains(replaced, "://") {
				replaced = strings.Replace(abs.String(), "sample", "{originalTitle}", 1)
			}
		}
	}
	if err := validateURLTemplate(replaced); err != nil {
		return "", false
	}
	return replaced, true
}

func extractHTMLSearchForm(doc *goquery.Document, baseURL *url.URL) (string, bool) {
	bestScore := 0
	bestTemplate := ""

	doc.Find("form").Each(func(_ int, form *goquery.Selection) {
		method, _ := form.Attr("method")
		if method != "" && !strings.EqualFold(strings.TrimSpace(method), "get") {
			return
		}
		searchFieldName := ""
		formScore := 0

		if role, _ := form.Attr("role"); strings.EqualFold(strings.TrimSpace(role), "search") {
			formScore += 3
		}
		if cls, _ := form.Attr("class"); strings.Contains(strings.ToLower(cls), "search") {
			formScore += 2
		}
		if idAttr, _ := form.Attr("id"); strings.Contains(strings.ToLower(idAttr), "search") {
			formScore += 2
		}

		form.Find("input").EachWithBreak(func(_ int, input *goquery.Selection) bool {
			inType, _ := input.Attr("type")
			inType = strings.ToLower(strings.TrimSpace(inType))
			if inType == "hidden" || inType == "submit" || inType == "button" || inType == "checkbox" || inType == "radio" {
				return true
			}
			name, _ := input.Attr("name")
			name = strings.TrimSpace(name)
			if name == "" {
				return true
			}
			if inType == "search" {
				searchFieldName = name
				formScore += 5
				return false
			}
			nameLower := strings.ToLower(name)
			for idx, cand := range searchQueryParamKeys {
				if nameLower == cand {
					searchFieldName = name
					formScore += 4
					if idx < 8 {
						formScore += 1
					}
					return false
				}
			}
			return true
		})

		if searchFieldName == "" || formScore <= bestScore {
			return
		}

		actionAttr, _ := form.Attr("action")
		actionAttr = strings.TrimSpace(actionAttr)
		var actionURL *url.URL
		if actionAttr == "" || actionAttr == "#" {
			actionURL = &url.URL{Scheme: baseURL.Scheme, Host: baseURL.Host, Path: "/"}
		} else if ref, err := url.Parse(actionAttr); err == nil {
			actionURL = baseURL.ResolveReference(ref)
		} else {
			return
		}
		actionURL.Fragment = ""

		q := actionURL.Query()
		form.Find(`input[type="hidden"]`).Each(func(_ int, hidden *goquery.Selection) {
			hName, _ := hidden.Attr("name")
			hVal, _ := hidden.Attr("value")
			hName = strings.TrimSpace(hName)
			if hName != "" && hVal != "" && !strings.EqualFold(hName, searchFieldName) {
				q.Set(hName, hVal)
			}
		})
		q.Set(searchFieldName, bookmarkPlaceholderToken)
		actionURL.RawQuery = strings.ReplaceAll(q.Encode(), bookmarkPlaceholderToken, "{originalTitle}")
		tpl := actionURL.String()
		if err := validateURLTemplate(tpl); err == nil {
			bestScore = formScore
			bestTemplate = tpl
		}
	})

	return bestTemplate, bestTemplate != ""
}
