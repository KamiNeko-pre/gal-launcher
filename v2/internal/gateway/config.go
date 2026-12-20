package gateway

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config configures the standalone caching cover aggregation gateway.
type Config struct {
	ListenAddr            string
	PublicBaseURL         string
	DataDir               string
	AccessToken           string
	Version               string
	SteamGridDBAPIKey     string
	IGDBClientID          string
	IGDBClientSecret      string
	BraveSearchAPIKey     string
	GoogleCSEAPIKey       string
	GoogleCSECX           string
	CacheTTL              time.Duration
	NegativeCacheTTL      time.Duration
	ForceRefreshCooldown  time.Duration
	RateLimitRPM          int
	RateLimitBurst        int
	TrustProxy            bool
	UpstreamTimeout       time.Duration
	MaxCachedAssetsBytes  int64
}

// DefaultConfig returns sensible production defaults for a 1C1G Linux server.
func DefaultConfig() Config {
	return Config{
		ListenAddr:           ":8787",
		DataDir:              "./data",
		Version:              "2.1.0",
		CacheTTL:             14 * 24 * time.Hour,
		NegativeCacheTTL:     6 * time.Hour,
		ForceRefreshCooldown: 10 * time.Minute,
		RateLimitRPM:         30,
		RateLimitBurst:       10,
		TrustProxy:           true,
		UpstreamTimeout:      18 * time.Second,
		MaxCachedAssetsBytes: 2 << 30, // 2 GiB default disk budget
	}
}

// LoadDotEnvFile loads KEY=VALUE lines from path into process env without overwriting
// already-set environment variables. Missing files are silently ignored.
func LoadDotEnvFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.TrimSpace(line[idx+1:])
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}

// ConfigFromEnv loads Config from environment variables over DefaultConfig.
func ConfigFromEnv() Config {
	cfg := DefaultConfig()
	if v := strings.TrimSpace(os.Getenv("LISTEN_ADDR")); v != "" {
		cfg.ListenAddr = v
	}
	if v := strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")), "/"); v != "" {
		cfg.PublicBaseURL = v
	}
	if v := strings.TrimSpace(os.Getenv("DATA_DIR")); v != "" {
		cfg.DataDir = v
	}
	cfg.AccessToken = strings.TrimSpace(os.Getenv("GATEWAY_ACCESS_TOKEN"))
	cfg.SteamGridDBAPIKey = strings.TrimSpace(os.Getenv("STEAMGRIDDB_API_KEY"))
	cfg.IGDBClientID = strings.TrimSpace(os.Getenv("IGDB_CLIENT_ID"))
	cfg.IGDBClientSecret = strings.TrimSpace(os.Getenv("IGDB_CLIENT_SECRET"))
	cfg.BraveSearchAPIKey = strings.TrimSpace(os.Getenv("BRAVE_SEARCH_API_KEY"))
	cfg.GoogleCSEAPIKey = strings.TrimSpace(os.Getenv("GOOGLE_CSE_API_KEY"))
	cfg.GoogleCSECX = strings.TrimSpace(os.Getenv("GOOGLE_CSE_CX"))

	if hours, err := strconv.Atoi(strings.TrimSpace(os.Getenv("CACHE_TTL_HOURS"))); err == nil && hours > 0 {
		cfg.CacheTTL = time.Duration(hours) * time.Hour
	}
	if hours, err := strconv.Atoi(strings.TrimSpace(os.Getenv("NEGATIVE_CACHE_TTL_HOURS"))); err == nil && hours > 0 {
		cfg.NegativeCacheTTL = time.Duration(hours) * time.Hour
	}
	if rpm, err := strconv.Atoi(strings.TrimSpace(os.Getenv("RATE_LIMIT_RPM"))); err == nil && rpm > 0 {
		cfg.RateLimitRPM = rpm
	}
	if burst, err := strconv.Atoi(strings.TrimSpace(os.Getenv("RATE_LIMIT_BURST"))); err == nil && burst > 0 {
		cfg.RateLimitBurst = burst
	}
	if raw := strings.ToLower(strings.TrimSpace(os.Getenv("TRUST_PROXY"))); raw != "" {
		cfg.TrustProxy = raw == "1" || raw == "true" || raw == "yes"
	}
	if sec, err := strconv.Atoi(strings.TrimSpace(os.Getenv("UPSTREAM_TIMEOUT_SEC"))); err == nil && sec >= 5 && sec <= 60 {
		cfg.UpstreamTimeout = time.Duration(sec) * time.Second
	}
	return cfg
}
