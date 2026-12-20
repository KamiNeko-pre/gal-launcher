package metadata

import (
	"context"
	"sort"
	"strings"

	"gal-launcher-v2/internal/domain"
)

// ProviderIDForSource normalizes legacy or localized source names into a canonical provider ID.
func ProviderIDForSource(source string) string {
	label := strings.ToLower(strings.TrimSpace(source))
	switch label {
	case "steam", "steam hero", "steam 截图":
		return "steam"
	case "steamgriddb", "steamgriddb hero", "steamgriddb 宽卡", "sgdb":
		return "steamgriddb"
	case "igdb", "igdb 原画", "igdb 截图":
		return "igdb"
	case "cngal", "cngal 资料站":
		return "cngal"
	case "ymgal", "月幕", "月幕主图", "月幕galgame":
		return "ymgal"
	case "vndb", "vndb截图", "vndb封面", "vndb(official)", "vndb(image)", "官网", "官网主视觉":
		return "vndb"
	case "bangumi", "bangumi封面", "bgm":
		return "bangumi"
	case "lzacg", "量子acg", "dlsite", "2dfan", "galgamewiki", "官方图搜", "聚合网关":
		return "community"
	case "本地文件夹", "当前横版图", "local":
		return "local"
	default:
		return ""
	}
}

// RunProvider enforces capability & provider enablement before invoking fn.
// Disabled providers or capabilities produce zero calls and return served=false.
func RunProvider[T any](
	ctx context.Context,
	settings domain.ProviderSettings,
	providerID string,
	capability domain.MetadataCapability,
	fn func(context.Context) ([]T, error),
) ([]T, bool, error) {
	if !domain.CanProviderServe(settings, providerID, capability) {
		return nil, false, nil
	}
	res, err := fn(ctx)
	return res, true, err
}

// FilterMetadataCandidates strips candidates belonging to any disabled
// provider or capability (including previously cached entries).
func FilterMetadataCandidates(
	settings domain.ProviderSettings,
	capability domain.MetadataCapability,
	candidates []domain.MetadataCandidate,
) []domain.MetadataCandidate {
	out := make([]domain.MetadataCandidate, 0, len(candidates))
	for _, c := range candidates {
		pid := c.ProviderID
		if pid == "" {
			pid = ProviderIDForSource(c.Source)
		}
		if pid == "local" || (pid != "" && domain.CanProviderServe(settings, pid, capability)) {
			c.ProviderID = pid
			out = append(out, c)
		}
	}
	return out
}

// OrderMetadataCandidates filters by capability and orders by user priority,
// breaking ties by candidate confidence descending.
func OrderMetadataCandidates(
	settings domain.ProviderSettings,
	capability domain.MetadataCapability,
	candidates []domain.MetadataCandidate,
) []domain.MetadataCandidate {
	filtered := FilterMetadataCandidates(settings, capability, candidates)
	rank := priorityRankMap(settings, capability)
	sort.SliceStable(filtered, func(i, j int) bool {
		ri, oki := rank[filtered[i].ProviderID]
		if !oki {
			ri = int(^uint(0) >> 1)
		}
		rj, okj := rank[filtered[j].ProviderID]
		if !okj {
			rj = int(^uint(0) >> 1)
		}
		if ri != rj {
			return ri < rj
		}
		return filtered[i].Confidence > filtered[j].Confidence
	})
	return filtered
}

// FilterCoverCandidates removes cached or fresh cover candidates whose remote
// provider or image capability is disabled. Local candidates are always kept.
func FilterCoverCandidates(
	settings domain.ProviderSettings,
	candidates []domain.CoverCandidate,
) []domain.CoverCandidate {
	out := make([]domain.CoverCandidate, 0, len(candidates))
	for _, c := range candidates {
		pid := c.ProviderID
		if pid == "" {
			pid = ProviderIDForSource(c.Source)
		}
		if pid == "local" || (pid != "" && domain.CanProviderServe(settings, pid, domain.CapabilityImage)) {
			c.ProviderID = pid
			out = append(out, c)
		}
	}
	return out
}

// OrderCoverCandidates filters by image capability. When the user explicitly configured
// provider priorities, it sorts by those priorities first; otherwise it preserves the
// artwork-quality ranking produced by the cover orchestrator (so clean widescreen heroes
// and artworks are not buried behind lower-scoring dialogue screenshots).
func OrderCoverCandidates(
	settings domain.ProviderSettings,
	candidates []domain.CoverCandidate,
) []domain.CoverCandidate {
	filtered := FilterCoverCandidates(settings, candidates)
	if len(settings.Priority) == 0 {
		return filtered
	}
	rank := priorityRankMap(settings, domain.CapabilityImage)
	sort.SliceStable(filtered, func(i, j int) bool {
		ri, oki := rank[filtered[i].ProviderID]
		if !oki {
			ri = int(^uint(0) >> 1)
		}
		rj, okj := rank[filtered[j].ProviderID]
		if !okj {
			rj = int(^uint(0) >> 1)
		}
		if ri != rj {
			return ri < rj
		}
		return filtered[i].Score > filtered[j].Score
	})
	return filtered
}

func priorityRankMap(settings domain.ProviderSettings, capability domain.MetadataCapability) map[string]int {
	active := domain.ActiveProvidersFor(settings, capability)
	rank := make(map[string]int, len(active))
	for i, p := range active {
		rank[p.ID] = i
	}
	return rank
}
