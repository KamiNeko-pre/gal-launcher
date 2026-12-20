package netclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/domain"
)

func TestProxyValidationAndEnvParsing(t *testing.T) {
	if err := ValidateProxyPort(0); err == nil {
		t.Fatal("expected error for port 0")
	}
	if err := ValidateProxyPort(70000); err == nil {
		t.Fatal("expected error for port 70000")
	}
	if err := ValidateProxyPort(7897); err != nil {
		t.Fatalf("unexpected error for valid port: %v", err)
	}

	if _, err := ParseEnvProxy(map[string]string{"ALL_PROXY": "http://user:secret@127.0.0.1:7897"}); err == nil {
		t.Fatal("expected credentials in proxy URL to be rejected")
	}
	if _, err := ParseEnvProxy(map[string]string{"HTTP_PROXY": "http://127.0.0.1:8080/subpath"}); err == nil {
		t.Fatal("expected path in proxy URL to be rejected")
	}

	envCfg, err := ParseEnvProxy(map[string]string{
		"HTTP_PROXY":  "http://127.0.0.1:8080",
		"HTTPS_PROXY": "socks5://[::1]:1080",
		"NO_PROXY":    "localhost, *.local, 127.0.0.1",
	})
	if err != nil {
		t.Fatalf("ParseEnvProxy failed: %v", err)
	}
	uHTTP, _ := url.Parse("http://api.example.com/v1")
	uHTTPS, _ := url.Parse("https://api.example.com/v1")
	uLocal, _ := url.Parse("http://sub.local/test")

	if got, _ := envCfg.ResolveProxy(context.Background(), uHTTP); got == nil || got.String() != "http://127.0.0.1:8080" {
		t.Fatalf("unexpected http proxy: %v", got)
	}
	if got, _ := envCfg.ResolveProxy(context.Background(), uHTTPS); got == nil || got.String() != "socks5://[::1]:1080" {
		t.Fatalf("unexpected https proxy: %v", got)
	}
	if got, _ := envCfg.ResolveProxy(context.Background(), uLocal); got != nil {
		t.Fatalf("expected NO_PROXY bypass, got %v", got)
	}
}

func TestBypassRules(t *testing.T) {
	rules := []string{"lzacg.cc", "*.lzacg.cc", "<local>", "10.0.0.0/8"}
	cases := []struct {
		rawURL string
		want   bool
	}{
		{"https://lzacg.cc/123", true},
		{"https://img.lzacg.cc/a.jpg", true},
		{"http://localhost:8080/api", true},
		{"http://127.0.0.1:9000/test", true},
		{"http://intranet/status", true},
		{"http://10.1.2.3/health", true},
		{"https://api.vndb.org/kana/vn", false},
	}
	for _, tc := range cases {
		u, _ := url.Parse(tc.rawURL)
		if got := MatchesBypass(u, rules); got != tc.want {
			t.Errorf("MatchesBypass(%q) = %v, want %v", tc.rawURL, got, tc.want)
		}
	}
}

func TestEnvProxyFallback(t *testing.T) {
	var envProxyHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"via":"env"}`))
	}))
	defer target.Close()

	unreachableDirect := "http://127.0.0.1:1/test"
	envForwardSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		envProxyHits.Add(1)
		resp, err := http.Get(target.URL + r.URL.Path)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer envForwardSrv.Close()

	envCfg, err := ParseEnvProxy(map[string]string{"ALL_PROXY": envForwardSrv.URL})
	if err != nil {
		t.Fatal(err)
	}

	client := NewClient(Config{
		DefaultTimeout:      time.Second,
		MaxRetries:          0,
		EnvFallbackResolver: envCfg,
	})
	var out map[string]string
	outcome := client.RequestJSON(context.Background(), http.MethodGet, unreachableDirect, nil, domain.NetRequestOptions{}, &out)
	if !outcome.OK() || out["via"] != "env" || outcome.Diagnostic.Route != RouteEnvProxy || envProxyHits.Load() == 0 {
		t.Fatalf("expected env proxy fallback to succeed, got outcome=%+v out=%v hits=%d", outcome, out, envProxyHits.Load())
	}
}
