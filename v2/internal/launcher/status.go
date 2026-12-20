package launcher

import (
	"context"
	"path/filepath"
	"strings"
	"sync"

	"gal-launcher-v2/internal/domain"
)

// TargetInspection describes whether a launch executable/ISO source is reachable.
type TargetInspection struct {
	Available      bool   `json:"available"`
	Reason         string `json:"reason,omitempty"` // "" | "missing-executable" | "location-unavailable"
	ExecutablePath string `json:"executablePath,omitempty"`
}

// StatusDependencies holds injectable OS probes for installation status inspection.
type StatusDependencies struct {
	FS           FSAdapter
	ReadShortcut ShortcutReader
}

// InspectLaunchTarget distinguishes a deleted/moved executable ("missing-executable") from
// a disconnected drive or offline network share ("location-unavailable").
func InspectLaunchTarget(executablePath string, fsAdapter FSAdapter) TargetInspection {
	if fsAdapter == nil {
		fsAdapter = OSFS{}
	}
	cleaned := strings.TrimSpace(executablePath)
	if cleaned == "" {
		return TargetInspection{Available: false, Reason: string(domain.LaunchReasonMissingExecutable)}
	}
	if _, err := fsAdapter.Stat(cleaned); err == nil {
		return TargetInspection{Available: true, ExecutablePath: cleaned}
	}

	root := volumeRootPath(cleaned)
	rootAvailable := true
	if root != "" {
		if _, err := fsAdapter.Stat(root); err != nil {
			rootAvailable = false
		}
	}
	if rootAvailable {
		return TargetInspection{Available: false, Reason: string(domain.LaunchReasonMissingExecutable)}
	}
	return TargetInspection{Available: false, Reason: string(domain.LaunchReasonLocationUnavailable)}
}

func volumeRootPath(p string) string {
	vol := filepath.VolumeName(p)
	if vol != "" {
		return vol + `\`
	}
	if strings.HasPrefix(p, `/`) {
		return "/"
	}
	return ""
}

// IsValidSteamLaunchURL reports whether raw strictly matches steam://rungameid/<digits>.
func IsValidSteamLaunchURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	const prefix = "steam://rungameid/"
	if len(trimmed) <= len(prefix) || !strings.EqualFold(trimmed[:len(prefix)], prefix) {
		return false
	}
	appIDPart := trimmed[len(prefix):]
	for i := 0; i < len(appIDPart); i++ {
		if appIDPart[i] < '0' || appIDPart[i] > '9' {
			return false
		}
	}
	return true
}

// DeriveInstallationStatus computes transient availability without modifying persisted game fields.
// ISO entries derive availability from ISOPath (not unmounted internal drive paths), and .lnk
// files follow their resolved target when reachable.
func DeriveInstallationStatus(game domain.Game, deps StatusDependencies) string {
	if game.Archived {
		return "archived"
	}
	if deps.FS == nil {
		deps.FS = OSFS{}
	}
	isoPath := strings.TrimSpace(game.ISOPath)
	exePath := strings.TrimSpace(game.ExecutablePath)
	if game.Status == domain.StatusWantToPlay && exePath == "" && isoPath == "" {
		return "wishlist"
	}
	if IsValidSteamLaunchURL(exePath) {
		return "available"
	}
	if isoPath != "" {
		res := InspectLaunchTarget(isoPath, deps.FS)
		if res.Available {
			return "available"
		}
		return res.Reason
	}

	if exePath == "" {
		return ""
	}
	target := InspectLaunchTarget(exePath, deps.FS)
	if !target.Available {
		return target.Reason
	}

	if strings.EqualFold(filepath.Ext(exePath), ".lnk") {
		targetPath := strings.TrimSpace(game.LaunchTargetPath)
		if deps.ReadShortcut != nil {
			sc, err := deps.ReadShortcut(exePath)
			if err == nil && strings.TrimSpace(sc.TargetPath) != "" {
				targetPath = strings.TrimSpace(sc.TargetPath)
			} else if err != nil && targetPath == "" {
				return string(domain.LaunchReasonMissingExecutable)
			}
		}
		if targetPath != "" {
			scTarget := InspectLaunchTarget(targetPath, deps.FS)
			if !scTarget.Available {
				return scTarget.Reason
			}
		}
	}
	return "available"
}

// StatusResult pairs a game ID with its asynchronously derived installation status.
type StatusResult struct {
	GameID string `json:"gameId"`
	Status string `json:"status"`
}

// InspectBatchAsync runs installation checks concurrently off the cold-start critical path,
// cancelling cleanly if ctx is cancelled.
func InspectBatchAsync(ctx context.Context, games []domain.Game, workers int, deps StatusDependencies) []StatusResult {
	if len(games) == 0 {
		return nil
	}
	if workers <= 0 {
		workers = 4
	}
	if workers > len(games) {
		workers = len(games)
	}

	results := make([]StatusResult, len(games))
	jobs := make(chan int, len(games))
	for i := range games {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				g := games[idx]
				results[idx] = StatusResult{
					GameID: g.ID,
					Status: DeriveInstallationStatus(g, deps),
				}
			}
		}()
	}
	wg.Wait()

	if ctx.Err() != nil {
		var partial []StatusResult
		for _, r := range results {
			if r.GameID != "" {
				partial = append(partial, r)
			}
		}
		return partial
	}
	return results
}
