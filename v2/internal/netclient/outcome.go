package netclient

import (
	"net"
	"net/url"
	"regexp"
	"strings"

	"gal-launcher-v2/internal/domain"
)

// RouteKind identifies which network route served or attempted a request.
type RouteKind string

const (
	RouteDirect   RouteKind = "direct"
	RouteProxy    RouteKind = "proxy"
	RouteEnvProxy RouteKind = "env_proxy"
)

// Diagnostic captures sanitized diagnostic metadata for a network attempt.
// Proxy credentials and local filesystem paths are always redacted.
type Diagnostic struct {
	Host              string    `json:"host,omitempty"`
	Route             RouteKind `json:"route,omitempty"`
	HTTPStatus        int       `json:"httpStatus,omitempty"`
	Attempts          int       `json:"attempts,omitempty"`
	RetryAfterSeconds int       `json:"retryAfterSeconds,omitempty"`
	ErrorKind         string    `json:"errorKind,omitempty"`
	Message           string    `json:"message,omitempty"`
}

// Outcome classifies the structured result of an HTTP operation.
type Outcome struct {
	Status            domain.NetStatusCode `json:"status"`
	HTTPStatus        int                  `json:"httpStatus,omitempty"`
	RetryAfterSeconds int                  `json:"retryAfterSeconds,omitempty"`
	Diagnostic        Diagnostic           `json:"diagnostic"`
	Err               error                `json:"-"`
}

// OK reports whether the request completed with NetStatusSuccess.
func (o Outcome) OK() bool {
	return o.Status == domain.NetStatusSuccess
}

var (
	reURLCreds    = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^\s/@]+@)`)
	reQuerySecret = regexp.MustCompile(`(?i)([?&](?:api_key|apikey|token|access_token|secret|client_secret|password|passwd|auth|key|signature|sig)=)([^&\s"'<>]+)`)
	reBearerToken = regexp.MustCompile(`(?i)(bearer\s+)\S+`)
	reWinPath     = regexp.MustCompile(`[A-Za-z]:\\[^"'\r\n<>|;:]+`)
	reUnixUser    = regexp.MustCompile(`/(?:Users|home|var/folders|tmp)/[^"'\r\n<>|;:]+`)
	reProxyToken  = regexp.MustCompile(`(?i)(proxy-authorization|authorization)\s*[:=]\s*\S+`)
)

// SanitizeDiagnosticMessage strips embedded URL credentials, sensitive query
// parameters, auth headers, and local filesystem paths from diagnostic strings.
func SanitizeDiagnosticMessage(msg string) string {
	if msg == "" {
		return ""
	}
	s := reURLCreds.ReplaceAllString(msg, "${1}***@")
	s = reQuerySecret.ReplaceAllString(s, "${1}[REDACTED]")
	s = reProxyToken.ReplaceAllString(s, "${1}=[REDACTED]")
	s = reBearerToken.ReplaceAllString(s, "${1}[REDACTED]")
	s = reWinPath.ReplaceAllString(s, "<path>")
	s = reUnixUser.ReplaceAllString(s, "<path>")
	return strings.TrimSpace(s)
}

// SanitizeHost extracts only the lowercase host (and port if present) from rawURL.
func SanitizeHost(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// IsLoopbackHost reports whether host refers to a local loopback address.
func IsLoopbackHost(host string) bool {
	h := host
	if stripped, _, err := net.SplitHostPort(host); err == nil {
		h = stripped
	}
	h = strings.Trim(strings.ToLower(h), "[]")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
