package extensions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
	"gal-launcher-v2/internal/win32"

	"github.com/PuerkitoBio/goquery"
	"github.com/tidwall/gjson"
)

const (
	maxExtensionRedirects     = 5
	maxExtensionResponseBytes = 16 * 1024 * 1024
)

// SearchExtensions executes all enabled metadata/cover extensions against keyword.
// Disabled extensions never trigger outbound HTTP requests, and every initial URL
// and HTTP redirect hop is verified against the manifest's declared domain allowlist.
func SearchExtensions(
	ctx context.Context,
	client *netclient.Client,
	manifests []Manifest,
	keyword string,
) ([]domain.MetadataCandidate, error) {
	kw := strings.TrimSpace(keyword)
	if kw == "" || client == nil {
		return []domain.MetadataCandidate{}, nil
	}

	var results []domain.MetadataCandidate
	for _, m := range manifests {
		if ctx.Err() != nil {
			return nil, domain.WrapError(domain.ErrCancelled, "cancelled", "扩展搜索已取消", "", ctx.Err())
		}
		if !m.Enabled || m.Kind == KindBookmark {
			continue
		}
		cands, err := executeOne(ctx, client, m, kw)
		if err != nil {
			continue
		}
		results = append(results, cands...)
	}

	sort.SliceStable(results, func(i, j int) bool {
		return results[i].Confidence > results[j].Confidence
	})
	return results, nil
}

func executeOne(ctx context.Context, client *netclient.Client, m Manifest, keyword string) ([]domain.MetadataCandidate, error) {
	expandedURL := replaceTemplateVars(m.SearchURL, keyword, keyword, "")
	parsed, err := url.Parse(expandedURL)
	if err != nil {
		return nil, err
	}
	if err := validateManifestRequestURL(parsed, m.Domains); err != nil {
		return nil, err
	}

	var bodyBytes []byte
	if m.Method == http.MethodPost && strings.TrimSpace(m.BodyTemplate) != "" {
		quotedKW, _ := json.Marshal(keyword)
		rawKW := strings.TrimSuffix(strings.TrimPrefix(string(quotedKW), `"`), `"`)
		repl := strings.NewReplacer(
			"{title}", rawKW,
			"{originalTitle}", rawKW,
			"{query}", rawKW,
			"{keyword}", rawKW,
			"{developer}", "",
		)
		bodyBytes = []byte(repl.Replace(m.BodyTemplate))
	}

	raw, finalURL, err := fetchWithAllowlistRedirects(ctx, client, m, parsed, bodyBytes)
	if err != nil || len(raw) == 0 {
		return nil, err
	}

	switch m.Parser {
	case ParserJSON:
		return parseJSONCandidates(m, keyword, raw), nil
	case ParserHTML:
		return parseHTMLCandidates(m, keyword, finalURL, raw)
	default:
		return nil, fmt.Errorf("unsupported parser %q", m.Parser)
	}
}

func validateManifestRequestURL(u *url.URL, domains []string) error {
	if u == nil {
		return domain.NewError(domain.ErrValidation, "扩展请求 URL 无效")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return domain.NewError(domain.ErrValidation, "扩展仅允许 http 或 https 协议")
	}
	if !HostMatchesAllowlist(u.Hostname(), domains) {
		return domain.NewError(domain.ErrValidation, "扩展请求域名不在声明白名单内")
	}
	return nil
}

func fetchWithAllowlistRedirects(
	ctx context.Context,
	netCli *netclient.Client,
	m Manifest,
	initialURL *url.URL,
	bodyBytes []byte,
) ([]byte, *url.URL, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	var bodyReader io.Reader
	if bodyBytes != nil {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(reqCtx, m.Method, initialURL.String(), bodyReader)
	if err != nil {
		return nil, nil, err
	}
	if netCli != nil {
		req.Header.Set("User-Agent", netCli.UserAgent())
	}
	for k, v := range m.Headers {
		req.Header.Set(k, v)
	}
	if m.Method == http.MethodPost && bodyBytes != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}

	httpCli := &http.Client{
		Transport: newExtensionTransport(reqCtx, initialURL),
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= maxExtensionRedirects {
				return errors.New("too many redirects")
			}
			if err := validateManifestRequestURL(nextReq.URL, m.Domains); err != nil {
				return err
			}
			// Do not forward sensitive manifest headers (e.g. Authorization/Cookie) across different hosts.
			if len(via) > 0 && !strings.EqualFold(nextReq.URL.Hostname(), via[0].URL.Hostname()) {
				nextReq.Header.Del("Authorization")
				nextReq.Header.Del("Cookie")
			}
			return nil
		},
	}

	resp, err := httpCli.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.Request.URL, fmt.Errorf("extension HTTP %d", resp.StatusCode)
	}
	// Re-check final request URL as defense in depth.
	if err := validateManifestRequestURL(resp.Request.URL, m.Domains); err != nil {
		return nil, nil, err
	}

	limited := io.LimitReader(resp.Body, maxExtensionResponseBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, resp.Request.URL, err
	}
	if int64(len(raw)) > maxExtensionResponseBytes {
		return nil, resp.Request.URL, fmt.Errorf("extension response exceeded limit")
	}
	return raw, resp.Request.URL, nil
}

func newExtensionTransport(ctx context.Context, target *url.URL) *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = func(r *http.Request) (*url.URL, error) {
		u := r.URL
		if u == nil {
			u = target
		}
		if u == nil {
			return nil, nil
		}
		if route, err := win32.NewWinHTTPProxyResolver().ResolveProxy(ctx, u.String()); err == nil && route.Mode != "direct" {
			if proxyURL := pickExtensionProxyURL(route, u.Scheme); proxyURL != nil {
				return proxyURL, nil
			}
		}
		if route, ok, err := win32.EnvironmentProxyRoute(os.Getenv, u.Scheme, u.Hostname()); err == nil && ok && route.Mode != "direct" {
			if proxyURL := pickExtensionProxyURL(route, u.Scheme); proxyURL != nil {
				return proxyURL, nil
			}
		}
		return nil, nil
	}
	return tr
}

func pickExtensionProxyURL(route win32.ProxyRoute, scheme string) *url.URL {
	raw := strings.TrimSpace(route.ProxyURL)
	if strings.EqualFold(scheme, "https") && strings.TrimSpace(route.HTTPSProxy) != "" {
		raw = strings.TrimSpace(route.HTTPSProxy)
	} else if strings.EqualFold(scheme, "http") && strings.TrimSpace(route.HTTPProxy) != "" {
		raw = strings.TrimSpace(route.HTTPProxy)
	}
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	return u
}

func parseJSONCandidates(m Manifest, keyword string, raw []byte) []domain.MetadataCandidate {
	var arr gjson.Result
	if strings.TrimSpace(m.ItemsSelector) == "" {
		arr = gjson.ParseBytes(raw)
	} else {
		arr = gjson.GetBytes(raw, m.ItemsSelector)
	}
	if !arr.Exists() || !arr.IsArray() {
		return nil
	}

	var out []domain.MetadataCandidate
	idx := 0
	arr.ForEach(func(_, item gjson.Result) bool {
		idx++
		title := extractJSONField(item, m.Fields.Title)
		orig := extractJSONField(item, m.Fields.OriginalTitle)
		if title == "" {
			title = orig
		}
		cover := sanitizeCandidateURL(nil, extractJSONField(item, m.Fields.CoverURL))
		if title == "" && (m.Kind != KindCover || cover == "") {
			return true
		}
		srcID := extractJSONField(item, m.Fields.ID)
		if srcID == "" {
			srcID = fmt.Sprintf("%s-%d", m.ID, idx)
		}
		conf := scoreCandidate(keyword, title, orig)
		out = append(out, domain.MetadataCandidate{
			Source:             m.ID,
			ProviderID:         "ext:" + m.ID,
			SourceID:           srcID,
			Confidence:         conf,
			MatchedQuery:       keyword,
			Title:              title,
			OriginalTitle:      orig,
			Developer:          extractJSONField(item, m.Fields.Developer),
			ReleaseDate:        extractJSONField(item, m.Fields.ReleaseDate),
			DescriptionPreview: truncateRunes(metadata.CleanText(metadata.StripMarkup(extractJSONField(item, m.Fields.Description))), 220),
			CoverURL:           cover,
		})
		return len(out) < 20
	})
	return out
}

func extractJSONField(item gjson.Result, path string) string {
	p := strings.TrimSpace(path)
	if p == "" {
		return ""
	}
	res := item.Get(p)
	if !res.Exists() {
		return ""
	}
	if res.IsArray() {
		var parts []string
		res.ForEach(func(_, el gjson.Result) bool {
			if s := strings.TrimSpace(el.String()); s != "" {
				parts = append(parts, s)
			}
			return true
		})
		return strings.Join(parts, ", ")
	}
	return metadata.CleanText(res.String())
}

func parseHTMLCandidates(m Manifest, keyword string, baseURL *url.URL, raw []byte) ([]domain.MetadataCandidate, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	var out []domain.MetadataCandidate
	doc.Find(m.ItemsSelector).EachWithBreak(func(i int, sel *goquery.Selection) bool {
		title := extractHTMLField(sel, m.Fields.Title, false)
		orig := extractHTMLField(sel, m.Fields.OriginalTitle, false)
		if title == "" {
			title = orig
		}
		coverRaw := extractHTMLField(sel, m.Fields.CoverURL, true)
		cover := sanitizeCandidateURL(baseURL, coverRaw)
		if title == "" && (m.Kind != KindCover || cover == "") {
			return true
		}
		srcID := extractHTMLField(sel, m.Fields.ID, false)
		if srcID == "" {
			srcID = strconv.Itoa(i + 1)
		}
		conf := scoreCandidate(keyword, title, orig)
		out = append(out, domain.MetadataCandidate{
			Source:             m.ID,
			ProviderID:         "ext:" + m.ID,
			SourceID:           srcID,
			Confidence:         conf,
			MatchedQuery:       keyword,
			Title:              title,
			OriginalTitle:      orig,
			Developer:          extractHTMLField(sel, m.Fields.Developer, false),
			ReleaseDate:        extractHTMLField(sel, m.Fields.ReleaseDate, false),
			DescriptionPreview: truncateRunes(metadata.CleanText(extractHTMLField(sel, m.Fields.Description, false)), 220),
			CoverURL:           cover,
		})
		return len(out) < 20
	})
	return out, nil
}

// extractHTMLField supports "cssSelector@attrName" (e.g. "img.cover@src") or plain CSS selectors.
func extractHTMLField(parent *goquery.Selection, expr string, preferImageAttr bool) string {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return ""
	}
	selector := trimmed
	attrName := ""
	if idx := strings.LastIndex(trimmed, "@"); idx > 0 && idx < len(trimmed)-1 {
		selector = strings.TrimSpace(trimmed[:idx])
		attrName = strings.TrimSpace(trimmed[idx+1:])
	}

	target := parent
	if selector != "." && selector != "self" {
		target = parent.Find(selector).First()
	}
	if target.Length() == 0 {
		return ""
	}
	if attrName != "" {
		if val, ok := target.Attr(attrName); ok {
			return strings.TrimSpace(val)
		}
		return ""
	}
	if preferImageAttr {
		for _, attr := range []string{"src", "data-src", "href"} {
			if val, ok := target.Attr(attr); ok && strings.TrimSpace(val) != "" {
				return strings.TrimSpace(val)
			}
		}
	}
	return metadata.CleanText(target.Text())
}

func sanitizeCandidateURL(baseURL *url.URL, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	if !u.IsAbs() && baseURL != nil {
		u = baseURL.ResolveReference(u)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return u.String()
}

func scoreCandidate(keyword, title, orig string) float64 {
	best := 0.55
	for _, t := range []string{title, orig} {
		if strings.TrimSpace(t) == "" {
			continue
		}
		if s := metadata.Similarity(keyword, t); s > best {
			best = s
		}
	}
	if best > 0.90 {
		best = 0.90
	}
	return best
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "..."
}
