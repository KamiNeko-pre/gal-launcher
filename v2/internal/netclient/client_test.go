package netclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestProxyFallbackToDirectOnTransportFailure(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "Gal Launcher/2.1.0 ") {
			t.Errorf("unexpected User-Agent: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()

	// Closed local port acts as a failing proxy.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadProxyAddr := ln.Addr().String()
	_ = ln.Close()

	deadProxyURL, _ := url.Parse("http://" + deadProxyAddr)
	client := NewClient(Config{
		Version:        "2.1.0",
		DefaultTimeout: 2 * time.Second,
		MaxRetries:     0,
		ProxyResolver: ProxyResolverFunc(func(_ context.Context, _ *url.URL) (*url.URL, error) {
			return deadProxyURL, nil
		}),
	})

	var payload struct {
		OK bool `json:"ok"`
	}
	outcome := client.RequestJSON(context.Background(), http.MethodGet, target.URL, nil, domain.NetRequestOptions{}, &payload)
	if !outcome.OK() || !payload.OK {
		t.Fatalf("expected direct fallback to succeed, got %+v", outcome)
	}
	if outcome.Diagnostic.Route != RouteDirect {
		t.Fatalf("expected route direct after fallback, got %q", outcome.Diagnostic.Route)
	}
}

func TestBypassedHostSkipsProxy(t *testing.T) {
	var proxyHit atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHit.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxySrv.Close()

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"direct":true}`))
	}))
	defer target.Close()

	proxyURL, _ := url.Parse(proxySrv.URL)
	targetURL, _ := url.Parse(target.URL)

	client := NewClient(Config{
		BypassRules: []string{targetURL.Host},
		ProxyResolver: ProxyResolverFunc(func(_ context.Context, _ *url.URL) (*url.URL, error) {
			return proxyURL, nil
		}),
	})

	var out map[string]bool
	outcome := client.RequestJSON(context.Background(), http.MethodGet, target.URL, nil, domain.NetRequestOptions{}, &out)
	if !outcome.OK() || !out["direct"] {
		t.Fatalf("expected bypassed request to succeed directly, got %+v", outcome)
	}
	if proxyHit.Load() != 0 {
		t.Fatalf("expected proxy not to be hit for bypassed host, hits=%d", proxyHit.Load())
	}
}

func TestHTTP404DoesNotFallbackAcrossRoutes(t *testing.T) {
	var proxyHits atomic.Int32
	var targetHits atomic.Int32

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer target.Close()

	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		resp, err := http.Get(r.URL.String())
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer proxySrv.Close()

	proxyURL, _ := url.Parse(proxySrv.URL)
	client := NewClient(Config{
		MaxRetries: 0,
		ProxyResolver: ProxyResolverFunc(func(_ context.Context, _ *url.URL) (*url.URL, error) {
			return proxyURL, nil
		}),
	})

	outcome := client.RequestJSON(context.Background(), http.MethodGet, target.URL, nil, domain.NetRequestOptions{}, nil)
	if outcome.Status != domain.NetStatusNetworkErr || outcome.HTTPStatus != 404 {
		t.Fatalf("expected network_error HTTP 404, got %+v", outcome)
	}
	if proxyHits.Load() != 1 || targetHits.Load() != 1 {
		t.Fatalf("expected single attempt via proxy without direct bypass, proxyHits=%d targetHits=%d", proxyHits.Load(), targetHits.Load())
	}
}

func TestDomainLimiterAndCancellation(t *testing.T) {
	var active atomic.Int32
	var peak atomic.Int32
	releaseGate := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := active.Add(1)
		for {
			prev := peak.Load()
			if cur <= prev || peak.CompareAndSwap(prev, cur) {
				break
			}
		}
		<-releaseGate
		active.Add(-1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	client := NewClient(Config{
		MaxConcurrentPerHost: 2,
		DefaultTimeout:       2 * time.Second,
	})

	var wg sync.WaitGroup
	outcomes := make([]Outcome, 5)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			var out map[string]bool
			outcomes[idx] = client.RequestJSON(context.Background(), http.MethodGet, srv.URL, nil, domain.NetRequestOptions{}, &out)
		}(i)
	}

	// Wait briefly until 2 requests are active inside the server and 2 are queued.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && active.Load() < 2 {
		time.Sleep(5 * time.Millisecond)
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	outcomes[4] = client.RequestJSON(cancelCtx, http.MethodGet, srv.URL, nil, domain.NetRequestOptions{}, nil)

	close(releaseGate)
	wg.Wait()

	if peak.Load() > 2 {
		t.Fatalf("expected max 2 concurrent requests per host, got peak=%d", peak.Load())
	}
	for i := 0; i < 4; i++ {
		if !outcomes[i].OK() {
			t.Fatalf("request %d failed: %+v", i, outcomes[i])
		}
	}
	if outcomes[4].Status != domain.NetStatusCancelled {
		t.Fatalf("expected cancelled outcome, got %+v", outcomes[4])
	}
}

func TestRetryBackoffParseErrorAndHangingBodyTimeout(t *testing.T) {
	var rateAttempt atomic.Int32
	var sleepCalls []time.Duration
	var sleepMu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rate-then-ok":
			n := rateAttempt.Add(1)
			if n == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/always-rate":
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/bad-json":
			_, _ = w.Write([]byte(`{"broken":`))
		case "/hang-body":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"partial":`))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			select {
			case <-r.Context().Done():
			case <-time.After(500 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()

	client := NewClient(Config{
		DefaultTimeout: 60 * time.Millisecond,
		MaxRetries:     1,
		BaseBackoff:    10 * time.Millisecond,
		Sleep: func(_ context.Context, d time.Duration) error {
			sleepMu.Lock()
			sleepCalls = append(sleepCalls, d)
			sleepMu.Unlock()
			return nil
		},
	})

	var okBody map[string]bool
	if out := client.RequestJSON(context.Background(), http.MethodGet, srv.URL+"/rate-then-ok", nil, domain.NetRequestOptions{}, &okBody); !out.OK() || !okBody["ok"] {
		t.Fatalf("expected retry after 429 to succeed, got %+v", out)
	}

	out429 := client.RequestJSON(context.Background(), http.MethodGet, srv.URL+"/always-rate", nil, domain.NetRequestOptions{MaxRetries: 0}, nil)
	if out429.Status != domain.NetStatusRateLimited || out429.RetryAfterSeconds != 7 {
		t.Fatalf("expected rate_limited with RetryAfterSeconds=7, got %+v", out429)
	}

	var badOut map[string]any
	outParse := client.RequestJSON(context.Background(), http.MethodGet, srv.URL+"/bad-json", nil, domain.NetRequestOptions{}, &badOut)
	if outParse.Status != domain.NetStatusParseError {
		t.Fatalf("expected parse_error, got %+v", outParse)
	}

	var hangOut map[string]any
	outHang := client.RequestJSON(context.Background(), http.MethodGet, srv.URL+"/hang-body", nil, domain.NetRequestOptions{TimeoutMs: 40}, &hangOut)
	if outHang.Status != domain.NetStatusNetworkErr || outHang.Diagnostic.ErrorKind != "timeout" {
		t.Fatalf("expected timeout network_error on hanging body, got %+v", outHang)
	}

	sleepMu.Lock()
	defer sleepMu.Unlock()
	if len(sleepCalls) == 0 {
		t.Fatal("expected Sleep to be invoked during backoff")
	}
}

func TestDiagnosticSanitization(t *testing.T) {
	raw := `Get "http://alice:hunter2@proxy.local:8080/path?api_key=TOPSECRET123&token=XYZ999": open C:\Users\John Doe\AppData\Local\gal.db: failed; /Users/John Doe/secret`
	sanitized := SanitizeDiagnosticMessage(raw)
	for _, forbidden := range []string{"alice", "hunter2", "TOPSECRET123", "XYZ999", `C:\Users\John Doe`, "John Doe", "/Users/John Doe"} {
		if strings.Contains(sanitized, forbidden) {
			t.Fatalf("sanitized diagnostic leaked %q: %q", forbidden, sanitized)
		}
	}
	if !strings.Contains(sanitized, "http://***@proxy.local:8080") {
		t.Fatalf("expected redacted URL host preserved, got %q", sanitized)
	}
	if !strings.Contains(sanitized, "api_key=[REDACTED]") || !strings.Contains(sanitized, "token=[REDACTED]") {
		t.Fatalf("expected query secrets redacted, got %q", sanitized)
	}
	if IsTransportFailure(errors.New("HTTP 404")) {
		t.Fatal("HTTP 404 must not be treated as transport failure")
	}
	if !IsTransportFailure(fmt.Errorf("dial tcp: %w", context.DeadlineExceeded)) {
		t.Fatal("DeadlineExceeded must be treated as transport failure")
	}
}

func TestRetryAfterClampedTo30Seconds(t *testing.T) {
	var slept time.Duration
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	client := NewClient(Config{
		MaxRetries:  1,
		BaseBackoff: 500 * time.Millisecond,
		Sleep: func(_ context.Context, d time.Duration) error {
			slept = d
			return nil
		},
	})
	var out map[string]bool
	res := client.RequestJSON(context.Background(), http.MethodGet, srv.URL, nil, domain.NetRequestOptions{}, &out)
	if !res.OK() || slept != 30*time.Second {
		t.Fatalf("expected Retry-After=60 clamped to 30s, got slept=%v outcome=%+v", slept, res)
	}
}
