package gateway

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gal-launcher-v2/internal/cover"
	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

// Server serves the caching multi-source horizontal cover aggregation API.
type Server struct {
	cfg          Config
	startedAt    time.Time
	orchestrator *cover.Orchestrator
	store        *assetCacheStore
	limiter      *ipRateLimiter
	sf           singleflightGroup[[]cover.GatewayCandidate]
	mux          *http.ServeMux
	nowFunc      func() time.Time
}

// Option customizes a Server (used for testing or custom Orchestrator injection).
type Option func(*Server)

// WithOrchestrator injects a custom cover.Orchestrator (primarily for deterministic tests).
func WithOrchestrator(orch *cover.Orchestrator) Option {
	return func(s *Server) {
		s.orchestrator = orch
	}
}

// NewServer constructs a ready-to-serve Cover Gateway backed by disk caching,
// in-flight singleflight deduplication, and per-IP token-bucket rate limiting.
func NewServer(cfg Config, opts ...Option) (*Server, error) {
	if cfg.DataDir == "" {
		cfg.DataDir = "./data"
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = 14 * 24 * time.Hour
	}
	if cfg.NegativeCacheTTL <= 0 {
		cfg.NegativeCacheTTL = 6 * time.Hour
	}
	if cfg.UpstreamTimeout <= 0 {
		cfg.UpstreamTimeout = 18 * time.Second
	}
	if cfg.Version == "" {
		cfg.Version = "2.1.0"
	}

	store, err := newAssetCacheStore(cfg.DataDir, cfg.CacheTTL, cfg.NegativeCacheTTL)
	if err != nil {
		return nil, err
	}

	s := &Server{
		cfg:       cfg,
		startedAt: time.Now(),
		store:     store,
		limiter:   newIPRateLimiter(cfg.RateLimitRPM, cfg.RateLimitBurst),
		nowFunc:   time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}

	if s.orchestrator == nil {
		netCli := netclient.NewClient(netclient.Config{
			Version: "cover-gateway/" + cfg.Version,
			EnvFallbackResolver: netclient.ProxyResolverFunc(func(_ context.Context, target *url.URL) (*url.URL, error) {
				if target == nil {
					return nil, nil
				}
				return http.ProxyFromEnvironment(&http.Request{URL: target})
			}),
		})
		scratchCache := &cover.CacheStore{
			Root:       filepath.Join(cfg.DataDir, "work-cache"),
			LimitBytes: cfg.MaxCachedAssetsBytes,
		}
		vndbCli := &metadata.VNDBClient{Client: netCli}
		ymgalCli := &metadata.YmGalClient{Client: netCli}
		bgmCli := &metadata.BangumiClient{Client: netCli}
		dlsiteCli := &metadata.DLsiteClient{Client: netCli}
		steamCover := &cover.SteamCoverSource{Client: netCli}

		s.orchestrator = &cover.Orchestrator{
			Client:                 netCli,
			Cache:                  scratchCache,
			Steam:                  steamCover,
			SteamGridDB:            &cover.SteamGridDBCoverSource{Client: netCli},
			IGDB:                   &cover.IGDBCoverSource{Client: netCli},
			CnGal:                  &cover.CnGalCoverSource{Client: netCli},
			YmGal:                  &cover.YmGalCoverSource{Client: netCli, YmGal: ymgalCli, Steam: steamCover},
			VNDB:                   &cover.VNDBCoverSource{Client: netCli, VNDB: vndbCli, Steam: steamCover},
			Bangumi:                &cover.BangumiCoverSource{Bangumi: bgmCli},
			Community:              &cover.CommunityCoverSource{Client: netCli, VNDB: vndbCli, DLsite: dlsiteCli},
			WebSearch:              &cover.WebSearchCoverSource{Client: netCli},
			OverallTimeout:         cfg.UpstreamTimeout,
			CoreSourceTimeout:      cfg.UpstreamTimeout - 2*time.Second,
			CommunitySourceTimeout: 10 * time.Second,
			Phase2MaxTimeout:       4 * time.Second,
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/v1/covers/search", s.handleSearch)
	mux.HandleFunc("/v1/covers/asset/", s.handleAsset)
	s.mux = mux
	return s, nil
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// Capabilities reports enabled upstream sources as booleans (never exposing secret values).
func (s *Server) Capabilities() map[string]bool {
	return map[string]bool{
		"steamGridDB":       strings.TrimSpace(s.cfg.SteamGridDBAPIKey) != "",
		"igdb":              strings.TrimSpace(s.cfg.IGDBClientID) != "" && strings.TrimSpace(s.cfg.IGDBClientSecret) != "",
		"steam":             true,
		"vndb":              true,
		"ymgal":             true,
		"cngal":             true,
		"bangumi":           true,
		"officialWebSearch": strings.TrimSpace(s.cfg.BraveSearchAPIKey) != "" || (strings.TrimSpace(s.cfg.GoogleCSEAPIKey) != "" && strings.TrimSpace(s.cfg.GoogleCSECX) != ""),
	}
}

func (s *Server) checkAuth(r *http.Request) bool {
	tok := strings.TrimSpace(s.cfg.AccessToken)
	if tok == "" {
		return true
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(auth, "Bearer ") {
		return false
	}
	got := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	return subtle.ConstantTimeCompare([]byte(got), []byte(tok)) == 1
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkAuth(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
		return
	}
	entries, assets := s.store.Stats()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"version":       s.cfg.Version,
		"uptimeSeconds": int64(s.nowFunc().Sub(s.startedAt).Seconds()),
		"capabilities":  s.Capabilities(),
		"cache": map[string]int{
			"entries": entries,
			"assets":  assets,
		},
	})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if !s.checkAuth(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}

	now := s.nowFunc()
	clientIP := extractClientIP(r, s.cfg.TrustProxy)
	if allowed, retrySec := s.limiter.Allow(clientIP, now); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(retrySec))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":      "rate_limited",
			"retryAfter": retrySec,
		})
		return
	}

	var req cover.GatewaySearchRequest
	switch r.Method {
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_json"})
			return
		}
	case http.MethodGet:
		q := r.URL.Query()
		req.Title = strings.TrimSpace(q.Get("title"))
		req.OriginalTitle = strings.TrimSpace(q.Get("originalTitle"))
		req.MetadataSource = strings.TrimSpace(q.Get("metadataSource"))
		req.MetadataSourceID = strings.TrimSpace(q.Get("metadataSourceId"))
		if id, err := strconv.Atoi(strings.TrimSpace(q.Get("steamAppId"))); err == nil && id > 0 {
			req.SteamAppID = id
		}
		req.ForceRefresh = q.Get("forceRefresh") == "1" || strings.EqualFold(q.Get("forceRefresh"), "true")
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if strings.TrimSpace(req.Title) == "" && strings.TrimSpace(req.OriginalTitle) == "" && req.SteamAppID <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing_title"})
		return
	}

	start := time.Now()
	cacheKey := buildCanonicalCacheKey(req)

	// Respect server-side forceRefresh cooldown so public callers cannot bypass cache to spam upstream keys.
	if cached, ok := s.store.Read(cacheKey, now); ok {
		allowBypass := req.ForceRefresh && now.Sub(cached.UpdatedAt) >= s.cfg.ForceRefreshCooldown
		if !allowBypass {
			writeJSON(w, http.StatusOK, cover.GatewaySearchResponse{
				Cached:     true,
				TookMs:     time.Since(start).Milliseconds(),
				Candidates: s.formatCandidateURLs(cached.Candidates),
			})
			return
		}
	}

	candidates, err, shared := s.sf.Do(cacheKey, func() ([]cover.GatewayCandidate, error) {
		// Give parent context a 2s grace cushion beyond orchestrator.OverallTimeout so
		// internal search deadlines always flush partial hits cleanly instead of cancelling early.
		ctx, cancel := context.WithTimeout(r.Context(), s.cfg.UpstreamTimeout+2*time.Second)
		defer cancel()

		game := buildSearchGame(req, cacheKey)
		settings := s.upstreamSettings()
		rawCands, findErr := s.orchestrator.FindCandidates(ctx, game, settings, cover.SearchOptions{
			ForceRefresh: true,
			SkipGateway:  true,
		})
		if findErr != nil && len(rawCands) == 0 {
			return nil, findErr
		}

		out := make([]cover.GatewayCandidate, 0, len(rawCands))
		for _, c := range rawCands {
			if c.Path == "" {
				continue
			}
			assetName, storeErr := s.store.StoreAssetFile(c.Path)
			if storeErr != nil {
				continue
			}
			out = append(out, cover.GatewayCandidate{
				ID:         c.ID,
				Title:      c.Title,
				Source:     c.Source,
				ProviderID: c.ProviderID,
				Width:      c.Width,
				Height:     c.Height,
				Score:      c.Score,
				Reason:     c.Reason,
				ImageURL:   "/v1/covers/asset/" + assetName,
			})
		}

		_ = s.store.Write(cacheEntry{
			Key:        cacheKey,
			UpdatedAt:  s.nowFunc(),
			Candidates: out,
		})
		return out, nil
	})

	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "upstream_failed", "message": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, cover.GatewaySearchResponse{
		Cached:     shared,
		TookMs:     time.Since(start).Milliseconds(),
		Candidates: s.formatCandidateURLs(candidates),
	})
}

func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/v1/covers/asset/")
	fullPath, ok := s.store.ResolveAssetPath(name)
	if !ok {
		http.NotFound(w, r)
		return
	}

	etag := `"` + name + `"`
	w.Header().Set("Content-Type", contentTypeForAsset(name))
	w.Header().Set("Cache-Control", "public, max-age=2592000, immutable")
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if r.Method == http.MethodHead {
		if info, err := os.Stat(fullPath); err == nil {
			w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	http.ServeFile(w, r, fullPath)
}

func (s *Server) upstreamSettings() domain.ProviderSettings {
	ps := domain.DefaultProviderSettings()
	ps.SteamGridDBAPIKey = s.cfg.SteamGridDBAPIKey
	ps.IGDBClientID = s.cfg.IGDBClientID
	ps.IGDBClientSecret = s.cfg.IGDBClientSecret
	ps.BraveSearchAPIKey = s.cfg.BraveSearchAPIKey
	ps.GoogleCSEAPIKey = s.cfg.GoogleCSEAPIKey
	ps.GoogleCSECX = s.cfg.GoogleCSECX
	return ps
}

func (s *Server) formatCandidateURLs(list []cover.GatewayCandidate) []cover.GatewayCandidate {
	base := strings.TrimRight(strings.TrimSpace(s.cfg.PublicBaseURL), "/")
	out := make([]cover.GatewayCandidate, len(list))
	for i, c := range list {
		if base != "" && strings.HasPrefix(c.ImageURL, "/") {
			c.ImageURL = base + c.ImageURL
		}
		out[i] = c
	}
	return out
}

func buildCanonicalCacheKey(req cover.GatewaySearchRequest) string {
	parts := []string{
		"t=" + strings.ToLower(strings.TrimSpace(req.Title)),
		"o=" + strings.ToLower(strings.TrimSpace(req.OriginalTitle)),
		"s=" + strings.ToLower(strings.TrimSpace(req.MetadataSource)),
		"id=" + strings.ToLower(strings.TrimSpace(req.MetadataSourceID)),
		"app=" + strconv.Itoa(req.SteamAppID),
	}
	if len(req.Aliases) > 0 {
		aliases := make([]string, 0, len(req.Aliases))
		for _, a := range req.Aliases {
			if cleaned := strings.ToLower(strings.TrimSpace(a)); cleaned != "" {
				aliases = append(aliases, cleaned)
			}
		}
		sort.Strings(aliases)
		parts = append(parts, "a="+strings.Join(aliases, "|"))
	}
	return strings.Join(parts, ";")
}

func buildSearchGame(req cover.GatewaySearchRequest, key string) domain.Game {
	aliases := make([]domain.TitleAlias, 0, len(req.Aliases))
	for _, a := range req.Aliases {
		if cleaned := strings.TrimSpace(a); cleaned != "" {
			aliases = append(aliases, domain.TitleAlias{Title: cleaned})
		}
	}
	game := domain.Game{
		ID:               fmt.Sprintf("gw-%x", len(key)),
		Title:            strings.TrimSpace(req.Title),
		OriginalTitle:    strings.TrimSpace(req.OriginalTitle),
		TitleAliases:     aliases,
		MetadataSource:   strings.TrimSpace(req.MetadataSource),
		MetadataSourceID: strings.TrimSpace(req.MetadataSourceID),
	}
	if req.SteamAppID > 0 && game.MetadataSource == "" {
		game.MetadataSource = "steam"
		game.MetadataSourceID = strconv.Itoa(req.SteamAppID)
	}
	return game
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
