package cover

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

// GatewaySearchRequest is the wire payload exchanged between the desktop launcher
// and a self-hosted cover-gateway server.
type GatewaySearchRequest struct {
	Title            string   `json:"title"`
	OriginalTitle    string   `json:"originalTitle,omitempty"`
	Aliases          []string `json:"aliases,omitempty"`
	MetadataSource   string   `json:"metadataSource,omitempty"`
	MetadataSourceID string   `json:"metadataSourceId,omitempty"`
	SteamAppID       int      `json:"steamAppId,omitempty"`
	ForceRefresh     bool     `json:"forceRefresh,omitempty"`
}

// GatewayCandidate describes one landscape cover returned by a cover-gateway server.
type GatewayCandidate struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Source     string  `json:"source"`
	ProviderID string  `json:"providerId,omitempty"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Score      float64 `json:"score"`
	Reason     string  `json:"reason,omitempty"`
	ImageURL   string  `json:"imageUrl"`
}

// GatewaySearchResponse is returned by POST /v1/covers/search.
type GatewaySearchResponse struct {
	Cached     bool               `json:"cached"`
	TookMs     int64              `json:"tookMs"`
	Candidates []GatewayCandidate `json:"candidates"`
}

// NormalizeGatewayBaseURL validates and normalizes an http(s) gateway base URL.
func NormalizeGatewayBaseURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", domain.NewError(domain.ErrValidation, "搜图网关地址格式无效")
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return "", domain.NewError(domain.ErrValidation, "搜图网关地址必须以 http:// 或 https:// 开头")
	}
	return trimmed, nil
}

// GatewayCoverSource delegates cover search to a self-hosted caching cover gateway
// and downloads returned image assets concurrently into the local cache store.
type GatewayCoverSource struct {
	Client *netclient.Client
}

// FindCandidates queries the configured cover gateway and downloads returned assets in parallel.
// Returns (candidates, true) when the gateway responded cleanly, or (nil, false) to trigger local fallback.
func (g *GatewayCoverSource) FindCandidates(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
	forceRefresh bool,
	download DownloadFunc,
	record func(AttemptRecord),
) ([]domain.CoverCandidate, bool) {
	if g == nil || g.Client == nil || ctx.Err() != nil {
		return nil, false
	}
	baseURL, err := NormalizeGatewayBaseURL(settings.CoverGatewayURL)
	if err != nil {
		if record != nil {
			record(AttemptRecord{
				Source:     "聚合网关",
				ProviderID: "gateway",
				Status:     domain.NetStatusNetworkErr,
				ErrorKind:  "invalid_url",
				Err:        err,
			})
		}
		return nil, false
	}
	if baseURL == "" {
		return nil, false
	}

	aliases := make([]string, 0, len(game.TitleAliases))
	for _, a := range game.TitleAliases {
		if t := strings.TrimSpace(a.Title); t != "" {
			aliases = append(aliases, t)
		}
	}
	reqPayload := GatewaySearchRequest{
		Title:            game.Title,
		OriginalTitle:    game.OriginalTitle,
		Aliases:          aliases,
		MetadataSource:   game.MetadataSource,
		MetadataSourceID: game.MetadataSourceID,
		ForceRefresh:     forceRefresh,
	}
	if game.MetadataSource == "steam" {
		if appID, convErr := strconv.Atoi(strings.TrimSpace(game.MetadataSourceID)); convErr == nil && appID > 0 {
			reqPayload.SteamAppID = appID
		}
	}
	body, err := json.Marshal(reqPayload)
	if err != nil {
		return nil, false
	}

	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}
	if tok := strings.TrimSpace(settings.CoverGatewayToken); tok != "" {
		headers["Authorization"] = "Bearer " + tok
	}

	var resp GatewaySearchResponse
	out := g.Client.RequestJSON(ctx, http.MethodPost, baseURL+"/v1/covers/search", body, domain.NetRequestOptions{
		TimeoutMs: 12000,
		Headers:   headers,
	}, &resp)
	if record != nil {
		record(attemptFromOutcome(out))
	}
	if !out.OK() {
		return nil, false
	}
	if len(resp.Candidates) == 0 {
		return nil, true
	}

	// Resolve relative asset paths against gateway baseURL and download in parallel (8 workers).
	baseParsed, _ := url.Parse(baseURL + "/")
	tasks := make([]downloadTask, 0, len(resp.Candidates))
	metaByURL := make(map[string]GatewayCandidate, len(resp.Candidates))
	for _, c := range resp.Candidates {
		imgURL := strings.TrimSpace(c.ImageURL)
		if imgURL == "" {
			continue
		}
		if baseParsed != nil && !strings.HasPrefix(strings.ToLower(imgURL), "http") {
			if ref, parseErr := url.Parse(imgURL); parseErr == nil {
				imgURL = baseParsed.ResolveReference(ref).String()
			}
		}
		if _, dup := metaByURL[imgURL]; dup {
			continue
		}
		metaByURL[imgURL] = c
		srcLabel := strings.TrimSpace(c.Source)
		if srcLabel == "" {
			srcLabel = "聚合网关"
		}
		tasks = append(tasks, downloadTask{
			url:          imgURL,
			source:       srcLabel,
			sourceWeight: 145,
			reason:       c.Reason,
		})
	}

	// Preserve gateway-provided providerId & score ordering when downloading.
	downloaded := downloadParallel(ctx, 8, 16, tasks, func(dlCtx context.Context, rawURL, source string, weight float64, reason string) *domain.CoverCandidate {
		cand := download(dlCtx, rawURL, source, weight, reason)
		if cand == nil {
			return nil
		}
		if gw, ok := metaByURL[rawURL]; ok {
			if gw.ProviderID != "" {
				cand.ProviderID = gw.ProviderID
			}
			if gw.Score > cand.Score {
				cand.Score = gw.Score
			}
		}
		if cand.ProviderID == "" {
			cand.ProviderID = "steamgriddb"
		}
		return cand
	})
	return downloaded, true
}

// ProbeGatewayHealth calls GET /healthz on a cover gateway server to verify reachability
// and inspect which upstream official artwork providers are enabled server-side.
func ProbeGatewayHealth(
	ctx context.Context,
	client *netclient.Client,
	rawURL string,
	token string,
) (domain.GatewayHealthStatus, error) {
	baseURL, err := NormalizeGatewayBaseURL(rawURL)
	if err != nil {
		return domain.GatewayHealthStatus{OK: false, URL: rawURL, Message: err.Error()}, err
	}
	if baseURL == "" {
		return domain.GatewayHealthStatus{OK: false, Message: "请先输入搜图网关地址"}, domain.NewError(domain.ErrValidation, "请先输入搜图网关地址")
	}
	if client == nil {
		return domain.GatewayHealthStatus{OK: false, URL: baseURL, Message: "网络客户端未初始化"}, domain.NewError(domain.ErrNetwork, "网络客户端未初始化")
	}

	headers := map[string]string{"Accept": "application/json"}
	if tok := strings.TrimSpace(token); tok != "" {
		headers["Authorization"] = "Bearer " + tok
	}

	start := time.Now()
	var payload struct {
		OK           bool            `json:"ok"`
		Version      string          `json:"version"`
		Capabilities map[string]bool `json:"capabilities"`
		Cache        struct {
			Entries int `json:"entries"`
			Assets  int `json:"assets"`
		} `json:"cache"`
	}
	out := client.RequestJSON(ctx, http.MethodGet, baseURL+"/healthz", nil, domain.NetRequestOptions{
		TimeoutMs: 6000,
		Headers:   headers,
	}, &payload)
	latency := time.Since(start).Milliseconds()

	if !out.OK() || !payload.OK {
		msg := fmt.Sprintf("连接网关失败 (HTTP %d)", out.HTTPStatus)
		if out.HTTPStatus == 0 {
			msg = "无法连接到搜图网关，请检查域名、HTTPS 证书或服务状态"
		} else if out.HTTPStatus == http.StatusUnauthorized {
			msg = "网关访问令牌无效 (HTTP 401)"
		}
		return domain.GatewayHealthStatus{
			OK:        false,
			URL:       baseURL,
			LatencyMs: latency,
			Message:   msg,
		}, nil
	}

	return domain.GatewayHealthStatus{
		OK:            true,
		URL:           baseURL,
		Version:       payload.Version,
		LatencyMs:     latency,
		Capabilities:  payload.Capabilities,
		CachedEntries: payload.Cache.Entries,
		CachedAssets:  payload.Cache.Assets,
		Message:       "连接正常",
	}, nil
}
