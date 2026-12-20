package netclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
)

const (
	defaultRequestTimeout      = 12 * time.Second
	defaultMaxConcurrentHost   = 3
	defaultBaseBackoff         = 500 * time.Millisecond
	defaultMaxResponseBodySize = 32 * 1024 * 1024
)

// Config configures a proxy-aware, domain-limited HTTP Client.
type Config struct {
	Version              string
	DefaultTimeout       time.Duration
	MaxConcurrentPerHost int
	MaxRetries           int
	BaseBackoff          time.Duration
	MaxResponseBytes     int64
	ProxyResolver        ProxyResolver
	EnvFallbackResolver  ProxyResolver
	BypassRules          []string
	Limiter              *DomainLimiter
	BaseTransport        *http.Transport
	Sleep                func(ctx context.Context, d time.Duration) error
}

// Client executes bounded, proxy-aware, domain-limited HTTP requests.
type Client struct {
	cfg          Config
	directClient *http.Client
	mu           sync.Mutex
	proxyClients map[string]*http.Client
}

// NewClient creates a new Client with sensible defaults.
func NewClient(cfg Config) *Client {
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = defaultRequestTimeout
	}
	if cfg.MaxConcurrentPerHost <= 0 {
		cfg.MaxConcurrentPerHost = defaultMaxConcurrentHost
	}
	if cfg.MaxRetries < 0 {
		cfg.MaxRetries = 0
	}
	if cfg.BaseBackoff <= 0 {
		cfg.BaseBackoff = defaultBaseBackoff
	}
	if cfg.MaxResponseBytes <= 0 {
		cfg.MaxResponseBytes = defaultMaxResponseBodySize
	}
	if cfg.Limiter == nil {
		cfg.Limiter = NewDomainLimiter()
	}
	if cfg.Sleep == nil {
		cfg.Sleep = sleepWithContext
	}
	c := &Client{
		cfg:          cfg,
		proxyClients: make(map[string]*http.Client),
	}
	c.directClient = c.newHTTPClient(nil)
	return c
}

// UserAgent returns the standardized launcher User-Agent complying with Bangumi API rules.
func (c *Client) UserAgent() string {
	ver := strings.TrimSpace(c.cfg.Version)
	if ver == "" {
		ver = "dev"
	}
	return fmt.Sprintf("Gal Launcher/%s (+https://github.com/KamiNeko-pre/gal-launcher)", ver)
}

func (c *Client) newHTTPClient(proxyURL *url.URL) *http.Client {
	var tr *http.Transport
	if c.cfg.BaseTransport != nil {
		tr = c.cfg.BaseTransport.Clone()
	} else {
		tr = http.DefaultTransport.(*http.Transport).Clone()
	}
	if proxyURL != nil {
		fixed := *proxyURL
		tr.Proxy = http.ProxyURL(&fixed)
	} else {
		tr.Proxy = nil
	}
	return &http.Client{Transport: tr}
}

func (c *Client) clientForProxy(proxyURL *url.URL) *http.Client {
	if proxyURL == nil {
		return c.directClient
	}
	key := proxyURL.String()
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.proxyClients[key]; ok {
		return existing
	}
	created := c.newHTTPClient(proxyURL)
	c.proxyClients[key] = created
	return created
}

// IsTransportFailure reports whether err represents a network/proxy/timeout
// transport failure eligible for route fallback rather than an HTTP status or
// payload validation error.
func IsTransportFailure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"err_proxy_connection_failed",
		"err_tunnel_connection_failed",
		"err_no_supported_proxies",
		"err_connection_timed_out",
		"err_connection_refused",
		"err_connection_reset",
		"err_name_not_resolved",
		"err_internet_disconnected",
		"proxyconnect",
		"connection refused",
		"connection reset",
		"eof",
		"timeout",
		"timed out",
		"operation was aborted",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func parseRetryAfter(h http.Header) int {
	if h == nil {
		return 0
	}
	val := strings.TrimSpace(h.Get("Retry-After"))
	if val == "" {
		return 0
	}
	if secs, err := strconv.Atoi(val); err == nil && secs >= 0 {
		return secs
	}
	if t, err := http.ParseTime(val); err == nil {
		diff := int(time.Until(t).Seconds())
		if diff > 0 {
			return diff
		}
	}
	return 0
}

type routeAttempt struct {
	kind   RouteKind
	client *http.Client
}

func (c *Client) resolveRoutes(ctx context.Context, target *url.URL) []routeAttempt {
	if MatchesBypass(target, c.cfg.BypassRules) {
		return []routeAttempt{{kind: RouteDirect, client: c.directClient}}
	}

	var routes []routeAttempt
	var primaryProxy *url.URL
	if c.cfg.ProxyResolver != nil {
		if p, err := c.cfg.ProxyResolver.ResolveProxy(ctx, target); err == nil && p != nil {
			primaryProxy = p
			routes = append(routes, routeAttempt{kind: RouteProxy, client: c.clientForProxy(p)})
		}
	}

	routes = append(routes, routeAttempt{kind: RouteDirect, client: c.directClient})

	if c.cfg.EnvFallbackResolver != nil {
		if ep, err := c.cfg.EnvFallbackResolver.ResolveProxy(ctx, target); err == nil && ep != nil {
			if primaryProxy == nil || primaryProxy.String() != ep.String() {
				routes = append(routes, routeAttempt{kind: RouteEnvProxy, client: c.clientForProxy(ep)})
			}
		}
	}
	return routes
}

func (c *Client) effectiveTimeout(opts domain.NetRequestOptions) time.Duration {
	if opts.TimeoutMs > 0 {
		return time.Duration(opts.TimeoutMs) * time.Millisecond
	}
	return c.cfg.DefaultTimeout
}

func (c *Client) effectiveRetries(opts domain.NetRequestOptions) int {
	if opts.MaxRetries > 0 {
		return opts.MaxRetries
	}
	return c.cfg.MaxRetries
}
