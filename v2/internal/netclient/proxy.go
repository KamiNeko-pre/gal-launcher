package netclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// ProxyResolver resolves the proxy URL (or nil for DIRECT) for a target URL.
type ProxyResolver interface {
	ResolveProxy(ctx context.Context, target *url.URL) (*url.URL, error)
}

// ProxyResolverFunc adapts a function to ProxyResolver.
type ProxyResolverFunc func(ctx context.Context, target *url.URL) (*url.URL, error)

// ResolveProxy implements ProxyResolver.
func (f ProxyResolverFunc) ResolveProxy(ctx context.Context, target *url.URL) (*url.URL, error) {
	return f(ctx, target)
}

// ProxyConfig configures explicit local proxy port, system resolver, bypass
// rules, and optional environment-variable fallback.
type ProxyConfig struct {
	FixedProxyPort    *int
	BypassRules       []string
	SystemResolver    ProxyResolver
	EnvFallbackPolicy bool
	Env               map[string]string
}

// ValidateProxyPort validates a TCP port in [1, 65535].
func ValidateProxyPort(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("proxy port must be between 1 and 65535, got %d", port)
	}
	return nil
}

// ParseProxyURL validates a proxy URL, rejecting embedded credentials or paths.
func ParseProxyURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case "http", "https", "socks4", "socks5":
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", parsed.Scheme)
	}
	if parsed.Hostname() == "" {
		return nil, errors.New("proxy URL must contain a host")
	}
	if parsed.User != nil {
		return nil, errors.New("proxy URL must not contain credentials")
	}
	if (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("proxy URL must not contain a path, query, or fragment")
	}
	parsed.Scheme = scheme
	parsed.Path = ""
	return parsed, nil
}

// EnvProxyConfig holds validated HTTP/HTTPS proxies and NO_PROXY bypass rules.
type EnvProxyConfig struct {
	HTTPProxy   *url.URL
	HTTPSProxy  *url.URL
	BypassRules []string
}

// ParseEnvProxy extracts and validates proxy configuration from env vars.
func ParseEnvProxy(env map[string]string) (*EnvProxyConfig, error) {
	lookup := func(keys ...string) string {
		for _, k := range keys {
			if env != nil {
				if v, ok := env[k]; ok {
					return v
				}
			} else if v, ok := os.LookupEnv(k); ok {
				return v
			}
		}
		return ""
	}

	allRaw := lookup("ALL_PROXY", "all_proxy")
	allURL, err := ParseProxyURL(allRaw)
	if err != nil {
		return nil, fmt.Errorf("ALL_PROXY: %w", err)
	}

	httpURL := allURL
	if raw := lookup("HTTP_PROXY", "http_proxy"); strings.TrimSpace(raw) != "" {
		httpURL, err = ParseProxyURL(raw)
		if err != nil {
			return nil, fmt.Errorf("HTTP_PROXY: %w", err)
		}
	}

	httpsURL := allURL
	if raw := lookup("HTTPS_PROXY", "https_proxy"); strings.TrimSpace(raw) != "" {
		httpsURL, err = ParseProxyURL(raw)
		if err != nil {
			return nil, fmt.Errorf("HTTPS_PROXY: %w", err)
		}
	}

	if httpURL == nil && httpsURL == nil {
		return nil, nil
	}

	var bypass []string
	if noProxy := lookup("NO_PROXY", "no_proxy"); strings.TrimSpace(noProxy) != "" {
		for _, part := range strings.Split(noProxy, ",") {
			if p := strings.TrimSpace(part); p != "" {
				bypass = append(bypass, p)
			}
		}
	}

	return &EnvProxyConfig{
		HTTPProxy:   httpURL,
		HTTPSProxy:  httpsURL,
		BypassRules: bypass,
	}, nil
}

// ResolveProxy implements ProxyResolver for EnvProxyConfig.
func (c *EnvProxyConfig) ResolveProxy(_ context.Context, target *url.URL) (*url.URL, error) {
	if c == nil || target == nil {
		return nil, nil
	}
	if MatchesBypass(target, c.BypassRules) {
		return nil, nil
	}
	if strings.EqualFold(target.Scheme, "https") {
		return c.HTTPSProxy, nil
	}
	return c.HTTPProxy, nil
}

// MatchesBypass reports whether target matches any bypass rule.
// Supported rules: "<local>", exact host, "host:port", "*.domain", ".domain", CIDR, or "*".
func MatchesBypass(target *url.URL, rules []string) bool {
	if target == nil || len(rules) == 0 {
		return false
	}
	hostname := strings.ToLower(target.Hostname())
	hostPort := strings.ToLower(target.Host)
	ip := net.ParseIP(hostname)

	for _, raw := range rules {
		rule := strings.ToLower(strings.TrimSpace(raw))
		if rule == "" {
			continue
		}
		if rule == "*" {
			return true
		}
		if rule == "<local>" {
			if IsLoopbackHost(hostname) || !strings.Contains(hostname, ".") {
				return true
			}
			continue
		}
		if _, ipNet, err := net.ParseCIDR(rule); err == nil && ip != nil {
			if ipNet.Contains(ip) {
				return true
			}
			continue
		}
		if strings.HasPrefix(rule, "*.") {
			suffix := rule[1:] // ".domain"
			base := rule[2:]   // "domain"
			if hostname == base || strings.HasSuffix(hostname, suffix) {
				return true
			}
			continue
		}
		if strings.HasPrefix(rule, ".") {
			base := rule[1:]
			if hostname == base || strings.HasSuffix(hostname, rule) {
				return true
			}
			continue
		}
		if hostname == rule || hostPort == rule {
			return true
		}
	}
	return false
}

// ConfiguredResolver implements primary proxy resolution with bypass support.
type ConfiguredResolver struct {
	cfg ProxyConfig
}

// NewConfiguredResolver validates cfg and constructs a primary ProxyResolver.
func NewConfiguredResolver(cfg ProxyConfig) (*ConfiguredResolver, error) {
	if cfg.FixedProxyPort != nil {
		if err := ValidateProxyPort(*cfg.FixedProxyPort); err != nil {
			return nil, err
		}
	}
	return &ConfiguredResolver{cfg: cfg}, nil
}

// ResolveProxy returns the configured proxy for target, or nil for DIRECT.
func (r *ConfiguredResolver) ResolveProxy(ctx context.Context, target *url.URL) (*url.URL, error) {
	if r == nil || target == nil {
		return nil, nil
	}
	if MatchesBypass(target, r.cfg.BypassRules) {
		return nil, nil
	}
	if r.cfg.FixedProxyPort != nil {
		u, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(*r.cfg.FixedProxyPort))
		return u, nil
	}
	if r.cfg.SystemResolver != nil {
		return r.cfg.SystemResolver.ResolveProxy(ctx, target)
	}
	return nil, nil
}
