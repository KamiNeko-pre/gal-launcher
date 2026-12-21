package gateway

import (
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type ipBucket struct {
	tokens   float64
	lastRef  time.Time
	lastSeen time.Time
}

// ipRateLimiter enforces per-IP token-bucket rate limiting with automatic idle cleanup.
type ipRateLimiter struct {
	mu          sync.Mutex
	ratePerSec  float64
	burst       float64
	buckets     map[string]*ipBucket
	lastCleanup time.Time
}

func newIPRateLimiter(rpm, burst int) *ipRateLimiter {
	if rpm <= 0 {
		rpm = 30
	}
	if burst <= 0 {
		burst = 10
	}
	return &ipRateLimiter{
		ratePerSec:  float64(rpm) / 60.0,
		burst:       float64(burst),
		buckets:     make(map[string]*ipBucket),
		lastCleanup: time.Now(),
	}
}

// Allow reports whether ip may proceed right now; when false, returns retryAfterSeconds >= 1.
func (l *ipRateLimiter) Allow(ip string, now time.Time) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastCleanup) > 5*time.Minute {
		for k, b := range l.buckets {
			if now.Sub(b.lastSeen) > 15*time.Minute {
				delete(l.buckets, k)
			}
		}
		l.lastCleanup = now
	}

	b, ok := l.buckets[ip]
	if !ok {
		b = &ipBucket{
			tokens:   l.burst,
			lastRef:  now,
			lastSeen: now,
		}
		l.buckets[ip] = b
	}

	elapsed := now.Sub(b.lastRef).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(l.burst, b.tokens+elapsed*l.ratePerSec)
		b.lastRef = now
	}
	b.lastSeen = now

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, 0
	}

	deficit := 1.0 - b.tokens
	retrySec := int(math.Ceil(deficit / l.ratePerSec))
	if retrySec < 1 {
		retrySec = 1
	}
	return false, retrySec
}

// extractClientIP extracts the real client IP, honoring Cloudflare/reverse-proxy headers
// only when trustProxy is enabled.
func extractClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			return cf
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if first != "" {
				return first
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}
