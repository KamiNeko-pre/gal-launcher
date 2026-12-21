package metadata

import (
	"regexp"
	"strings"
)

// DirectSourceRef identifies an explicit metadata provider entry parsed from a pasted ID or URL.
type DirectSourceRef struct {
	Source     string
	ProviderID string
	SourceID   string
}

var (
	reDirectVNDBURL    = regexp.MustCompile(`(?i)vndb\.org/(v\d+)`)
	reDirectVNDBID     = regexp.MustCompile(`(?i)^(?:vndb:)?(v\d+)$`)
	reDirectBangumiURL = regexp.MustCompile(`(?i)(?:bgm\.tv|bangumi\.tv|chii\.in)/subject/(\d+)`)
	reDirectBangumiID  = regexp.MustCompile(`(?i)^(?:bgm|bangumi):(\d+)$`)
	reDirectYmGalURL   = regexp.MustCompile(`(?i)ymgal\.games/(?:ga|game/)(\d+)`)
	reDirectYmGalID    = regexp.MustCompile(`(?i)^(?:ga|ymgal:)(\d+)$`)
	reDirectSteamURL   = regexp.MustCompile(`(?i)store\.steampowered\.com/app/(\d+)`)
	reDirectSteamID    = regexp.MustCompile(`(?i)^steam:(\d+)$`)
	reDirectDLsiteURL  = regexp.MustCompile(`(?i)dlsite\.com/[^/\s]+/work/=/product_id/((?:RJ|VJ|BJ)\d+)`)
	reDirectDLsiteID   = regexp.MustCompile(`(?i)^(?:dlsite:)?((?:RJ|VJ|BJ)\d{4,10})$`)
)

// ParseDirectSourceInput parses pasted provider URLs or explicit IDs (VNDB, Bangumi,
// YmGal, Steam, DLsite) so users can bind exact entries without fuzzy title collisions.
func ParseDirectSourceInput(raw string) (DirectSourceRef, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DirectSourceRef{}, false
	}

	if m := reDirectVNDBURL.FindStringSubmatch(trimmed); len(m) >= 2 {
		return DirectSourceRef{Source: "vndb", ProviderID: "vndb", SourceID: strings.ToLower(m[1])}, true
	}
	if m := reDirectVNDBID.FindStringSubmatch(trimmed); len(m) >= 2 {
		return DirectSourceRef{Source: "vndb", ProviderID: "vndb", SourceID: strings.ToLower(m[1])}, true
	}
	if m := reDirectBangumiURL.FindStringSubmatch(trimmed); len(m) >= 2 {
		return DirectSourceRef{Source: "bangumi", ProviderID: "bangumi", SourceID: m[1]}, true
	}
	if m := reDirectBangumiID.FindStringSubmatch(trimmed); len(m) >= 2 {
		return DirectSourceRef{Source: "bangumi", ProviderID: "bangumi", SourceID: m[1]}, true
	}
	if m := reDirectYmGalURL.FindStringSubmatch(trimmed); len(m) >= 2 {
		return DirectSourceRef{Source: "ymgal", ProviderID: "ymgal", SourceID: m[1]}, true
	}
	if m := reDirectYmGalID.FindStringSubmatch(trimmed); len(m) >= 2 {
		return DirectSourceRef{Source: "ymgal", ProviderID: "ymgal", SourceID: m[1]}, true
	}
	if m := reDirectSteamURL.FindStringSubmatch(trimmed); len(m) >= 2 {
		return DirectSourceRef{Source: "steam", ProviderID: "steam", SourceID: m[1]}, true
	}
	if m := reDirectSteamID.FindStringSubmatch(trimmed); len(m) >= 2 {
		return DirectSourceRef{Source: "steam", ProviderID: "steam", SourceID: m[1]}, true
	}
	if m := reDirectDLsiteURL.FindStringSubmatch(trimmed); len(m) >= 2 {
		return DirectSourceRef{Source: "dlsite", ProviderID: "community", SourceID: strings.ToUpper(m[1])}, true
	}
	if m := reDirectDLsiteID.FindStringSubmatch(trimmed); len(m) >= 2 {
		return DirectSourceRef{Source: "dlsite", ProviderID: "community", SourceID: strings.ToUpper(m[1])}, true
	}
	return DirectSourceRef{}, false
}
