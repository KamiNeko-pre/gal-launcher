package steamimport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const defaultSteamWebAPIBase = "https://api.steampowered.com"

type ownedGamesAPIResponse struct {
	Response struct {
		GameCount int `json:"game_count"`
		Games     []struct {
			AppID           int    `json:"appid"`
			Name            string `json:"name"`
			PlaytimeForever *int64 `json:"playtime_forever"`
			ImgIconURL      string `json:"img_icon_url"`
			RTimeLastPlayed int64  `json:"rtime_last_played"`
		} `json:"games"`
	} `json:"response"`
}

// FetchOwnedGames queries Steam Web API IPlayerService/GetOwnedGames/v0001 via netclient.
// baseURL defaults to https://api.steampowered.com when empty (mockable in tests).
func FetchOwnedGames(
	ctx context.Context,
	client *netclient.Client,
	baseURL, steamID, apiKey string,
) (domain.SteamScanResult, error) {
	sid := strings.TrimSpace(steamID)
	key := strings.TrimSpace(apiKey)
	if sid == "" || key == "" {
		return domain.SteamScanResult{}, domain.NewError(domain.ErrValidation, "请填写 SteamID64 与 Steam Web API Key")
	}
	if client == nil {
		return domain.SteamScanResult{}, domain.NewError(domain.ErrIO, "网络客户端未初始化")
	}

	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = defaultSteamWebAPIBase
	}

	params := url.Values{}
	params.Set("key", key)
	params.Set("steamid", sid)
	params.Set("include_appinfo", "1")
	params.Set("include_played_free_games", "1")
	params.Set("format", "json")

	endpoint := fmt.Sprintf("%s/IPlayerService/GetOwnedGames/v0001/?%s", base, params.Encode())
	payload, _, out := client.FetchBytes(ctx, http.MethodGet, endpoint, nil, domain.NetRequestOptions{
		TimeoutMs: 15000,
	})
	if !out.OK() {
		msg := strings.TrimSpace(out.Diagnostic.Message)
		if msg == "" && out.Err != nil {
			msg = out.Err.Error()
		}
		msg = sanitizeSteamKey(msg, key)
		if out.HTTPStatus == http.StatusUnauthorized || out.HTTPStatus == http.StatusForbidden {
			return domain.SteamScanResult{}, domain.WrapError(domain.ErrValidation, "steam_auth_failed", "Steam API Key 无效或无权访问该库（请检查隐私设置）", "", out.Err)
		}
		if out.Status == domain.NetStatusRateLimited || out.HTTPStatus == http.StatusTooManyRequests {
			return domain.SteamScanResult{}, domain.WrapError(domain.ErrRateLimited, "rate_limited", "Steam Web API 请求过于频繁，请稍后重试", "", out.Err)
		}
		return domain.SteamScanResult{}, domain.WrapError(domain.ErrNetwork, "network_error", "拉取 Steam 游戏库失败: "+msg, "", out.Err)
	}

	var parsed ownedGamesAPIResponse
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return domain.SteamScanResult{}, domain.WrapError(domain.ErrIO, "steam-webapi-parse", "解析 Steam Web API 返回失败", "", err)
	}

	games := make([]domain.SteamGameCandidate, 0, len(parsed.Response.Games))
	for _, g := range parsed.Response.Games {
		if g.AppID <= 0 || g.AppID == steamworksCommonRedistAppID {
			continue
		}
		name := strings.TrimSpace(g.Name)
		if name == "" {
			name = fmt.Sprintf("Steam App %d", g.AppID)
		}
		var iconURL string
		if strings.TrimSpace(g.ImgIconURL) != "" {
			iconURL = fmt.Sprintf("https://media.steampowered.com/steamcommunity/public/images/apps/%d/%s.jpg", g.AppID, strings.TrimSpace(g.ImgIconURL))
		}
		var lastPlayed string
		if g.RTimeLastPlayed > 0 {
			lastPlayed = time.Unix(g.RTimeLastPlayed, 0).UTC().Format(time.RFC3339)
		}
		var minutes int64
		known := g.PlaytimeForever != nil && *g.PlaytimeForever >= 0
		if known {
			minutes = *g.PlaytimeForever
		}
		games = append(games, domain.SteamGameCandidate{
			AppID:           g.AppID,
			Name:            name,
			LaunchURL:       fmt.Sprintf("steam://rungameid/%d", g.AppID),
			HasPlaytime:     known,
			PlaytimeMinutes: minutes,
			PlaytimeSeconds: minutes * 60,
			LastPlayedAt:    lastPlayed,
			IconURL:         iconURL,
			HeaderImageURL:  fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%d/header.jpg", g.AppID),
			IsVisualNovel:   looksLikeVisualNovel(name, nil),
			Source:          "webapi",
		})
	}

	sort.Slice(games, func(i, j int) bool {
		if games[i].PlaytimeSeconds != games[j].PlaytimeSeconds {
			return games[i].PlaytimeSeconds > games[j].PlaytimeSeconds
		}
		return strings.ToLower(games[i].Name) < strings.ToLower(games[j].Name)
	})

	var warnings []string
	if len(games) == 0 {
		warnings = append(warnings, "Steam 返回游戏数为 0，请确认资料与游戏详情设置为公开")
	}

	return domain.SteamScanResult{
		Source:   "webapi",
		Games:    games,
		Warnings: warnings,
	}, nil
}

func sanitizeSteamKey(msg, key string) string {
	cleaned := netclient.SanitizeDiagnosticMessage(msg)
	if key != "" {
		cleaned = strings.ReplaceAll(cleaned, key, "[REDACTED]")
		cleaned = strings.ReplaceAll(cleaned, url.QueryEscape(key), "[REDACTED]")
	}
	return cleaned
}
