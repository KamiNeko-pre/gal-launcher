package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/steamimport"
)

// ScanLocalSteamGames detects local Steam libraries, appmanifests, and localconfig.vdf playtimes.
func (s *ImportService) ScanLocalSteamGames() (domain.SteamScanResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.SteamScanResult{}, bErr
	}
	return s.scanSteamAccount("", repo.ListGames)
}

func (s *ImportService) ScanLocalSteamAccount(accountID string) (domain.SteamScanResult, error) {
	repo, err := s.c.requireRepo()
	if err != nil {
		return domain.SteamScanResult{}, err
	}
	return s.scanSteamAccount(accountID, repo.ListGames)
}

func (s *ImportService) scanSteamAccount(accountID string, listGames func(context.Context) ([]domain.Game, error)) (domain.SteamScanResult, error) {
	res, err := steamimport.ScanLocalSteamAccount(steamimport.DetectSteamPath(), accountID)
	if err != nil {
		return domain.SteamScanResult{}, err
	}
	return s.annotateSteamCandidates(s.c.Context(), listGames, res)
}

// FetchSteamOwnedGames queries the official Steam Web API IPlayerService/GetOwnedGames/v0001.
func (s *ImportService) FetchSteamOwnedGames(steamId, apiKey string) (domain.SteamScanResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.SteamScanResult{}, bErr
	}
	ctx := s.c.Context()
	res, err := steamimport.FetchOwnedGames(ctx, s.c.Net, "", steamId, apiKey)
	if err != nil {
		return domain.SteamScanResult{}, err
	}
	return s.annotateSteamCandidates(ctx, repo.ListGames, res)
}

// ScanLocalSteamGamesFromPath supports testing local VDF scanning through ImportService without touching Registry.
func (s *ImportService) ScanLocalSteamGamesFromPath(steamPath string) (domain.SteamScanResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.SteamScanResult{}, bErr
	}
	res, err := steamimport.ScanLocalSteam(steamPath)
	if err != nil {
		return domain.SteamScanResult{}, err
	}
	return s.annotateSteamCandidates(s.c.Context(), repo.ListGames, res)
}

// FetchSteamOwnedGamesFromBaseURL supports offline httptest Web API verification through ImportService.
func (s *ImportService) FetchSteamOwnedGamesFromBaseURL(baseURL, steamId, apiKey string) (domain.SteamScanResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.SteamScanResult{}, bErr
	}
	ctx := s.c.Context()
	res, err := steamimport.FetchOwnedGames(ctx, s.c.Net, baseURL, steamId, apiKey)
	if err != nil {
		return domain.SteamScanResult{}, err
	}
	return s.annotateSteamCandidates(ctx, repo.ListGames, res)
}

// Title aliases are suggestions only when exactly one unbound local game and
// one Steam identity own the name. The byID lookup reflects earlier batch updates.
type steamMatchIndex struct {
	byID          map[string]domain.Game
	byApp         map[int]string
	byTitle       map[string]string
	sourceByTitle map[string]int
}

func indexSteamGames(existing []domain.Game) *steamMatchIndex {
	ix := &steamMatchIndex{map[string]domain.Game{}, map[int]string{}, map[string]string{}, map[string]int{}}
	for _, g := range existing {
		ix.record(g)
		if g.SteamAppID > 0 {
			continue
		}
		for _, k := range steamTitleKeys(g.Title, g.OriginalTitle, g.TitleAliases) {
			if prior, ok := ix.byTitle[k]; ok && prior != g.ID {
				ix.byTitle[k] = ""
			} else {
				ix.byTitle[k] = g.ID
			}
		}
	}
	return ix
}
func (ix *steamMatchIndex) record(g domain.Game) {
	ix.byID[g.ID] = g
	if g.SteamAppID > 0 {
		ix.byApp[g.SteamAppID] = g.ID
	}
}
func (ix *steamMatchIndex) observe(id int, name string) {
	if id <= 0 {
		return
	}
	k := normalizeSteamTitleKey(name)
	if prior, ok := ix.sourceByTitle[k]; ok && prior != id {
		ix.sourceByTitle[k] = 0
	} else {
		ix.sourceByTitle[k] = id
	}
}
func (ix *steamMatchIndex) match(id int, name string) (domain.Game, bool) {
	if g, ok := ix.byID[ix.byApp[id]]; ok {
		return g, true
	}
	k := normalizeSteamTitleKey(name)
	if k != "" && ix.sourceByTitle[k] == id {
		if g, ok := ix.byID[ix.byTitle[k]]; ok && g.SteamAppID == 0 {
			return g, true
		}
	}
	return domain.Game{}, false
}

func (s *ImportService) annotateSteamCandidates(
	ctx context.Context,
	listGames func(context.Context) ([]domain.Game, error),
	res domain.SteamScanResult,
) (domain.SteamScanResult, error) {
	existing, err := listGames(ctx)
	if err != nil {
		return domain.SteamScanResult{}, err
	}
	ix := indexSteamGames(existing)
	for _, c := range res.Games {
		ix.observe(c.AppID, c.Name)
	}
	for i := range res.Games {
		c := &res.Games[i]
		if g, ok := ix.match(c.AppID, c.Name); ok {
			c.MatchedGameID = g.ID
			c.MatchedGameTitle = g.Title
			c.AlreadyImported = g.SteamAppID == c.AppID
		}
	}
	return res, nil
}

// ImportSteamGames imports new Steam titles or idempotently updates SteamAppID / SteamPlaySeconds / SteamSyncedAt
// on existing library entries without ever adding SteamPlaySeconds into TotalPlaySeconds.
func (s *ImportService) ImportSteamGames(items []domain.SteamImportSelection) (domain.SteamImportApplyResult, error) {
	s.steamMu.Lock()
	defer s.steamMu.Unlock()
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.SteamImportApplyResult{}, bErr
	}
	ctx := s.c.Context()
	existing, err := repo.ListGames(ctx)
	if err != nil {
		return domain.SteamImportApplyResult{}, err
	}

	ix := indexSteamGames(existing)
	for _, it := range items {
		ix.observe(it.AppID, it.Name)
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	out := domain.SteamImportApplyResult{
		Created: []domain.Game{},
		Updated: []domain.Game{},
	}
	var syncErrs []string
	var firstSyncErr error
	recordSyncErr := func(appID int, title string, err error) {
		if err == nil {
			return
		}
		if firstSyncErr == nil {
			firstSyncErr = err
		}
		label := strings.TrimSpace(title)
		if label == "" {
			label = fmt.Sprintf("App %d", appID)
		}
		syncErrs = append(syncErrs, fmt.Sprintf("%s (%d): %v", label, appID, err))
	}

	for _, item := range items {
		if item.AppID <= 0 {
			out.Skipped++
			continue
		}

		target, matched := ix.match(item.AppID, item.Name)
		if id := strings.TrimSpace(item.TargetGameID); id != "" {
			explicit, ok := ix.byID[id]
			if !ok || (explicit.SteamAppID != 0 && explicit.SteamAppID != item.AppID) || (ix.byApp[item.AppID] != "" && ix.byApp[item.AppID] != id) {
				out.Skipped++
				continue
			}
			target, matched = explicit, true
		}
		var secs int64
		syncedAt := ""
		known := item.PlaytimeSeconds != nil && *item.PlaytimeSeconds >= 0
		if known {
			secs = *item.PlaytimeSeconds
			syncedAt = nowStr
		}
		exePath := fmt.Sprintf("steam://rungameid/%d", item.AppID)
		workDir := ""
		if strings.EqualFold(item.LaunchMode, "exe") && strings.TrimSpace(item.ExecutablePath) != "" {
			exePath = strings.TrimSpace(item.ExecutablePath)
			workDir = filepath.Dir(exePath)
		} else if strings.TrimSpace(item.InstallDir) != "" {
			workDir = strings.TrimSpace(item.InstallDir)
		}
		if matched {
			appID := item.AppID
			patch := domain.GamePatch{Mode: domain.PatchModeSystem, SteamAppID: &appID}
			if known {
				patch.SteamPlaySeconds = &secs
				patch.SteamSyncedAt = &syncedAt
			}
			if target.InstallPath == "" && strings.TrimSpace(item.InstallDir) != "" {
				inst := strings.TrimSpace(item.InstallDir)
				patch.InstallPath = &inst
			}
			if target.ExecutablePath == "" || item.ConfigureLaunchMode {
				patch.ExecutablePath = &exePath
				if workDir != "" {
					patch.WorkingDirectory = &workDir
				}
			}
			if target.ExecutablePath == "" || item.ConfigureLaunchMode {
				trackingTarget := ""
				if strings.HasPrefix(exePath, "steam://") {
					trackingTarget = strings.TrimSpace(item.ExecutablePath)
				}
				patch.LaunchTargetPath = &trackingTarget
			}
			updated, pErr := repo.PatchGame(ctx, target.ID, patch)
			if pErr != nil {
				return out, pErr
			}
			if syncErr := repo.SyncSteamColumns(ctx, updated.ID, updated.SteamAppID, updated.SteamPlaySeconds, updated.SteamSyncedAt, updated.Archived); syncErr != nil {
				recordSyncErr(updated.SteamAppID, updated.Title, syncErr)
			}
			ix.record(updated)
			out.Updated = append(out.Updated, updated)
			continue
		}

		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = fmt.Sprintf("Steam App %d", item.AppID)
		}

		var lastPlayed *string
		if strings.TrimSpace(item.LastPlayedAt) != "" {
			lp := strings.TrimSpace(item.LastPlayedAt)
			lastPlayed = &lp
		}

		game := domain.Game{
			ID:               newUUID(),
			Title:            name,
			MetadataSource:   "steam",
			MetadataSourceID: fmt.Sprintf("%d", item.AppID),
			InstallPath:      strings.TrimSpace(item.InstallDir),
			ExecutablePath:   exePath,
			WorkingDirectory: workDir,
			CoverPath:        strings.TrimSpace(item.HeaderImageURL),
			Status:           domain.StatusNotStarted,
			Tags:             []string{},
			SteamAppID:       item.AppID,
			SteamPlaySeconds: secs,
			SteamSyncedAt:    syncedAt,
			TotalPlaySeconds: 0,
			LastPlayedAt:     lastPlayed,
			CreatedAt:        nowStr,
			UpdatedAt:        nowStr,
		}
		if strings.HasPrefix(exePath, "steam://") {
			game.LaunchTargetPath = strings.TrimSpace(item.ExecutablePath)
		}
		if err := repo.UpsertGame(ctx, game); err != nil {
			return out, err
		}
		if syncErr := repo.SyncSteamColumns(ctx, game.ID, game.SteamAppID, game.SteamPlaySeconds, game.SteamSyncedAt, game.Archived); syncErr != nil {
			recordSyncErr(game.SteamAppID, game.Title, syncErr)
		}
		ix.record(game)
		out.Created = append(out.Created, game)
	}

	if len(syncErrs) > 0 {
		return out, domain.WrapError(domain.ErrIO, "sync-steam-columns", "部分游戏 Steam 统计列同步失败："+strings.Join(syncErrs, "；"), "", firstSyncErr)
	}
	return out, nil
}

func normalizeSteamTitleKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func steamTitleKeys(title, original string, aliases []domain.TitleAlias) []string {
	var out []string
	if k := normalizeSteamTitleKey(title); k != "" {
		out = append(out, k)
	}
	if k := normalizeSteamTitleKey(original); k != "" {
		out = append(out, k)
	}
	for _, a := range aliases {
		if k := normalizeSteamTitleKey(a.Title); k != "" {
			out = append(out, k)
		}
	}
	return out
}
