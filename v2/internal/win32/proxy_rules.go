//go:build windows

package win32

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// BuildRouteFromWinHTTPStrings parses WinHTTP / PAC proxy strings (including per-scheme rules,
// PROXY/SOCKS directives, and bypass rules) into a normalized ProxyRoute.
func BuildRouteFromWinHTTPStrings(proxyStr, bypassStr, targetScheme, targetHost, source string) ProxyRoute {
	bypass := splitBypassRules(bypassStr)
	if ShouldBypassHost(targetHost, bypass) {
		return ProxyRoute{Mode: "direct", BypassRules: bypass, Source: source}
	}

	httpProxy, httpsProxy, fallbackProxy, directFirst := parseWinHTTPProxyList(proxyStr)
	// PAC results are ordered: "DIRECT; PROXY x" means connect directly and only fall back to x.
	if directFirst {
		return ProxyRoute{Mode: "direct", BypassRules: bypass, Source: source}
	}
	var chosen string
	switch strings.ToLower(targetScheme) {
	case "https":
		chosen = firstNonEmpty(httpsProxy, fallbackProxy, httpProxy)
	case "http":
		chosen = firstNonEmpty(httpProxy, fallbackProxy, httpsProxy)
	default:
		chosen = firstNonEmpty(fallbackProxy, httpsProxy, httpProxy)
	}
	if chosen == "" {
		return ProxyRoute{Mode: "direct", BypassRules: bypass, Source: source}
	}
	return ProxyRoute{
		Mode:        "proxy",
		ProxyURL:    chosen,
		HTTPProxy:   httpProxy,
		HTTPSProxy:  httpsProxy,
		BypassRules: bypass,
		Source:      source,
	}
}

// parseWinHTTPProxyList parses a WinHTTP/PAC proxy list. directFirst reports that DIRECT
// precedes every usable proxy entry, which by PAC ordering means "connect directly".
func parseWinHTTPProxyList(raw string) (httpProxy, httpsProxy, fallback string, directFirst bool) {
	tokens := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ';'
	})
	for _, token := range tokens {
		part := strings.TrimSpace(token)
		if part == "" {
			continue
		}
		upper := strings.ToUpper(part)
		if upper == "DIRECT" {
			if fallback == "" && httpProxy == "" && httpsProxy == "" {
				directFirst = true
			}
			continue
		}
		if strings.HasPrefix(upper, "PROXY ") {
			addr := strings.TrimSpace(part[6:])
			if u := normalizeHostOrURL(addr, "http"); u != "" && fallback == "" {
				fallback = u
			}
			continue
		}
		if strings.HasPrefix(upper, "HTTPS ") {
			addr := strings.TrimSpace(part[6:])
			if u := normalizeHostOrURL(addr, "https"); u != "" && fallback == "" {
				fallback = u
			}
			continue
		}
		if strings.HasPrefix(upper, "SOCKS5 ") || strings.HasPrefix(upper, "SOCKS4 ") || strings.HasPrefix(upper, "SOCKS ") {
			fields := strings.Fields(part)
			if len(fields) >= 2 {
				scheme := "socks5"
				if strings.EqualFold(fields[0], "SOCKS4") {
					scheme = "socks4"
				}
				if u := normalizeHostOrURL(fields[1], scheme); u != "" && fallback == "" {
					fallback = u
				}
			}
			continue
		}
		if eq := strings.IndexByte(part, '='); eq > 0 {
			key := strings.ToLower(strings.TrimSpace(part[:eq]))
			val := strings.TrimSpace(part[eq+1:])
			switch key {
			case "http":
				if u := normalizeHostOrURL(val, "http"); u != "" {
					httpProxy = u
				}
			case "https":
				if u := normalizeHostOrURL(val, "http"); u != "" {
					httpsProxy = u
				}
			case "socks":
				if u := normalizeHostOrURL(val, "socks5"); u != "" && fallback == "" {
					fallback = u
				}
			}
			continue
		}
		if u := normalizeHostOrURL(part, "http"); u != "" && fallback == "" {
			fallback = u
		}
	}
	return httpProxy, httpsProxy, fallback, directFirst
}

func normalizeHostOrURL(raw, defaultScheme string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = defaultScheme + "://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func splitBypassRules(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ';' || r == ','
	})
	var out []string
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// ShouldBypassHost checks if host matches Windows proxy bypass rules (<local>, wildcards, IP/CIDR).
func ShouldBypassHost(host string, rules []string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || len(rules) == 0 {
		return false
	}
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		h = parsedHost
	}
	for _, rule := range rules {
		r := strings.ToLower(strings.TrimSpace(rule))
		switch {
		case r == "":
			continue
		case r == "<local>":
			if !strings.Contains(h, ".") || h == "localhost" || h == "127.0.0.1" || h == "::1" {
				return true
			}
		case r == "*":
			return true
		case strings.HasPrefix(r, "*."):
			suffix := r[1:]
			if strings.HasSuffix(h, suffix) {
				return true
			}
		case strings.HasPrefix(r, "."):
			if strings.HasSuffix(h, r) {
				return true
			}
		case strings.Contains(r, "/"):
			if _, ipNet, err := net.ParseCIDR(r); err == nil {
				if ip := net.ParseIP(h); ip != nil && ipNet.Contains(ip) {
					return true
				}
			}
		default:
			if h == r {
				return true
			}
		}
	}
	return false
}

// ValidateProxyPort parses and validates an explicit local proxy port (1..65535).
func ValidateProxyPort(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	port, err := strconv.Atoi(trimmed)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("PROXY_PORT must be a TCP port between 1 and 65535, got %q", raw)
	}
	return port, nil
}

// NormalizeEnvironmentProxy validates an HTTP/HTTPS/SOCKS proxy URL from environment variables,
// rejecting embedded credentials or non-empty paths/queries/fragments (matches legacy proxy.cjs).
func NormalizeEnvironmentProxy(value, name string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%s must be an absolute proxy URL: %w", name, err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "socks4", "socks5":
	default:
		return "", fmt.Errorf("%s must use http, https, socks4, or socks5", name)
	}
	if parsed.Hostname() == "" {
		return "", fmt.Errorf("%s must include a proxy hostname", name)
	}
	if parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%s must not contain credentials or a path", name)
	}
	return strings.ToLower(parsed.Scheme) + "://" + parsed.Host, nil
}

// EnvironmentProxyRoute builds a ProxyRoute from standard proxy environment variables.
func EnvironmentProxyRoute(getenv func(string) string, targetScheme, targetHost string) (ProxyRoute, bool, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	allRaw := firstNonEmpty(getenv("ALL_PROXY"), getenv("all_proxy"))
	allURL, err := NormalizeEnvironmentProxy(allRaw, "ALL_PROXY")
	if err != nil {
		return ProxyRoute{}, false, err
	}
	httpRaw := firstNonEmpty(getenv("HTTP_PROXY"), getenv("http_proxy"))
	httpURL, err := NormalizeEnvironmentProxy(httpRaw, "HTTP_PROXY")
	if err != nil {
		return ProxyRoute{}, false, err
	}
	if httpURL == "" {
		httpURL = allURL
	}
	httpsRaw := firstNonEmpty(getenv("HTTPS_PROXY"), getenv("https_proxy"))
	httpsURL, err := NormalizeEnvironmentProxy(httpsRaw, "HTTPS_PROXY")
	if err != nil {
		return ProxyRoute{}, false, err
	}
	if httpsURL == "" {
		httpsURL = allURL
	}
	if httpURL == "" && httpsURL == "" {
		return ProxyRoute{}, false, nil
	}
	bypass := splitBypassRules(firstNonEmpty(getenv("NO_PROXY"), getenv("no_proxy")))
	if ShouldBypassHost(targetHost, bypass) {
		return ProxyRoute{Mode: "direct", BypassRules: bypass, Source: "env_fallback"}, true, nil
	}
	chosen := httpURL
	if strings.EqualFold(targetScheme, "https") && httpsURL != "" {
		chosen = httpsURL
	} else if chosen == "" {
		chosen = httpsURL
	}
	return ProxyRoute{
		Mode:        "proxy",
		ProxyURL:    chosen,
		HTTPProxy:   httpURL,
		HTTPSProxy:  httpsURL,
		BypassRules: bypass,
		Source:      "env_fallback",
	}, true, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
