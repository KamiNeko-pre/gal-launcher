package gateway

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gal-launcher-v2/internal/cover"
	"gal-launcher-v2/internal/netclient"
)

func testPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y += 32 {
		for x := 0; x < w; x += 32 {
			img.Set(x, y, color.RGBA{R: 120, G: 180, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestGatewayCachingSingleflightRateLimitAssetAndAuth(t *testing.T) {
	heroBytes := testPNG(1920, 620)
	var upstreamHits atomic.Int32

	var upstream *httptest.Server
	upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/heroes/steam/1144400":
			upstreamHits.Add(1)
			time.Sleep(120 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data":    []map[string]any{{"id": 1, "url": upstream.URL + "/hero.png", "width": 1920, "height": 620, "score": 10}},
			})
		case "/hero.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	nc := netclient.NewClient(netclient.Config{Version: "test"})
	dataDir := t.TempDir()
	orch := &cover.Orchestrator{
		Client:         nc,
		Cache:          &cover.CacheStore{Root: dataDir + "/work"},
		SteamGridDB:    &cover.SteamGridDBCoverSource{Client: nc, BaseURL: upstream.URL},
		OverallTimeout: 5 * time.Second,
	}

	cfg := DefaultConfig()
	cfg.DataDir = dataDir
	cfg.PublicBaseURL = "https://cover.example.com"
	cfg.AccessToken = "gw-secret"
	cfg.SteamGridDBAPIKey = "sgdb-server-secret"
	cfg.RateLimitRPM = 60
	cfg.RateLimitBurst = 12

	srv, err := NewServer(cfg, WithOrchestrator(orch))
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}

	// 1. Auth check: missing token rejected with 401.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 2. Healthz exposes boolean capabilities and NEVER leaks API keys.
	reqHealth := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	reqHealth.Header.Set("Authorization", "Bearer gw-secret")
	recHealth := httptest.NewRecorder()
	srv.ServeHTTP(recHealth, reqHealth)
	if recHealth.Code != http.StatusOK {
		t.Fatalf("expected 200 healthz, got %d", recHealth.Code)
	}
	if strings.Contains(recHealth.Body.String(), "sgdb-server-secret") || strings.Contains(recHealth.Body.String(), "gw-secret") {
		t.Fatalf("healthz leaked secret key: %s", recHealth.Body.String())
	}

	// 3. Singleflight proof: 8 concurrent identical searches invoke upstream ONLY ONCE.
	bodyBytes, _ := json.Marshal(cover.GatewaySearchRequest{
		Title:      "千恋＊万花",
		SteamAppID: 1144400,
	})
	var wg sync.WaitGroup
	responses := make([]cover.GatewaySearchResponse, 8)
	for i := 0; i < 8; i++ {
		idx := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodPost, "/v1/covers/search", bytes.NewReader(bodyBytes))
			r.RemoteAddr = "203.0.113.10:12345"
			r.Header.Set("Authorization", "Bearer gw-secret")
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Errorf("concurrent req %d failed with %d: %s", idx, w.Code, w.Body.String())
				return
			}
			_ = json.Unmarshal(w.Body.Bytes(), &responses[idx])
		}()
	}
	wg.Wait()

	if upstreamHits.Load() != 1 {
		t.Fatalf("expected singleflight to collapse 8 concurrent requests into 1 upstream call, got %d", upstreamHits.Load())
	}
	if len(responses[0].Candidates) != 1 || !strings.HasPrefix(responses[0].Candidates[0].ImageURL, "https://cover.example.com/v1/covers/asset/") {
		t.Fatalf("unexpected gateway response candidates: %+v", responses[0])
	}

	// 4. Subsequent search returns cached=true with 0 new upstream calls.
	rCached := httptest.NewRequest(http.MethodPost, "/v1/covers/search", bytes.NewReader(bodyBytes))
	rCached.RemoteAddr = "203.0.113.10:12346"
	rCached.Header.Set("Authorization", "Bearer gw-secret")
	wCached := httptest.NewRecorder()
	srv.ServeHTTP(wCached, rCached)
	var cachedResp cover.GatewaySearchResponse
	_ = json.Unmarshal(wCached.Body.Bytes(), &cachedResp)
	if !cachedResp.Cached || upstreamHits.Load() != 1 {
		t.Fatalf("expected cache hit with 0 extra upstream hits, got cached=%v hits=%d", cachedResp.Cached, upstreamHits.Load())
	}

	// 5. Asset serving returns real bytes + supports ETag 304 + blocks path traversal.
	assetPath := strings.TrimPrefix(cachedResp.Candidates[0].ImageURL, "https://cover.example.com")
	wAsset := httptest.NewRecorder()
	srv.ServeHTTP(wAsset, httptest.NewRequest(http.MethodGet, assetPath, nil))
	if wAsset.Code != http.StatusOK || wAsset.Header().Get("Content-Type") != "image/png" || !bytes.Equal(wAsset.Body.Bytes(), heroBytes) {
		t.Fatalf("unexpected asset response: status=%d ct=%s len=%d", wAsset.Code, wAsset.Header().Get("Content-Type"), wAsset.Body.Len())
	}
	etag := wAsset.Header().Get("ETag")
	r304 := httptest.NewRequest(http.MethodGet, assetPath, nil)
	r304.Header.Set("If-None-Match", etag)
	w304 := httptest.NewRecorder()
	srv.ServeHTTP(w304, r304)
	if w304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified for matching ETag, got %d", w304.Code)
	}
	wTrav := httptest.NewRecorder()
	srv.ServeHTTP(wTrav, httptest.NewRequest(http.MethodGet, "/v1/covers/asset/..%2f..%2fetc%2fpasswd", nil))
	if wTrav.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on encoded path traversal, got %d", wTrav.Code)
	}
	wBadName := httptest.NewRecorder()
	srv.ServeHTTP(wBadName, httptest.NewRequest(http.MethodGet, "/v1/covers/asset/not-a-valid-sha256.png", nil))
	if wBadName.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on non-sha256 asset name, got %d", wBadName.Code)
	}

	// 6. Rate limiter enforces per-IP burst and returns 429 + Retry-After.
	got429 := false
	for i := 0; i < 20; i++ {
		rLim := httptest.NewRequest(http.MethodPost, "/v1/covers/search", bytes.NewReader(bodyBytes))
		rLim.RemoteAddr = "198.51.100.77:5555"
		rLim.Header.Set("Authorization", "Bearer gw-secret")
		wLim := httptest.NewRecorder()
		srv.ServeHTTP(wLim, rLim)
		if wLim.Code == http.StatusTooManyRequests && wLim.Header().Get("Retry-After") != "" {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected per-IP rate limiter to return HTTP 429 with Retry-After")
	}
}
