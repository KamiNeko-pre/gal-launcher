package cover

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
)

type ymgalMatchedItem struct {
	item metadata.YmGalSearchItem
	conf float64
}

// ResolvedIdentity captures canonical cross-database metadata discovered in a single
// concurrent pass so downstream cover sources (Steam, SteamGridDB, IGDB, Official sites,
// CnGal, VNDB, YmGal) avoid duplicate searches and can query with script-appropriate titles
// and verified Steam AppIDs.
type ResolvedIdentity struct {
	EnrichedGame    domain.Game
	EnglishQueries  []string
	JapaneseQueries []string
	ChineseQueries  []string
	SteamAppIDs     []int
	OfficialURLs    []string
	VNDBMatches     []vndbMatchedVN
	YmGalMatches    []ymgalMatchedItem
	YmGalDetail     *metadata.YmGalGameDetail
}

// DefaultIdentity constructs a baseline ResolvedIdentity from the local Game record alone.
func DefaultIdentity(game domain.Game) ResolvedIdentity {
	id := ResolvedIdentity{
		EnrichedGame: game,
	}
	if game.MetadataSource == "steam" {
		if appID, err := strconv.Atoi(strings.TrimSpace(game.MetadataSourceID)); err == nil && appID > 0 {
			id.SteamAppIDs = append(id.SteamAppIDs, appID)
		}
	}
	id.rebuildScriptQueries(nil, nil, nil)
	return id
}

func (id *ResolvedIdentity) rebuildScriptQueries(extraEN, extraJA, extraZH []string) {
	base := coverTitleQueries(id.EnrichedGame, 8)
	var enRaw, jaRaw, zhRaw []string
	enRaw = append(enRaw, extraEN...)
	jaRaw = append(jaRaw, extraJA...)
	zhRaw = append(zhRaw, extraZH...)

	for _, q := range base {
		if hasLatinLetter(q) && !hasHan(q) && !hasKana(q) {
			enRaw = append(enRaw, q)
		}
		if hasKana(q) {
			jaRaw = append(jaRaw, q)
		}
		if hasHan(q) && !hasKana(q) {
			zhRaw = append(zhRaw, q)
		}
	}
	// Preserve fallback cross-script coverage when a script-specific list is sparse.
	enRaw = append(enRaw, jaRaw...)
	enRaw = append(enRaw, base...)
	jaRaw = append(jaRaw, base...)
	zhRaw = append(zhRaw, base...)

	id.EnglishQueries = dedupeCoverQueries(enRaw, 5)
	id.JapaneseQueries = dedupeCoverQueries(jaRaw, 5)
	id.ChineseQueries = dedupeCoverQueries(zhRaw, 5)
}

// ResolveIdentity queries VNDB and YmGal concurrently (respecting CapabilityImage toggles)
// to normalize multilingual titles, Steam AppIDs, and official website links before the
// main multi-source cover fan-out.
func ResolveIdentity(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
	vndbSrc *VNDBCoverSource,
	ymgalSrc *YmGalCoverSource,
	record func(AttemptRecord),
) ResolvedIdentity {
	id := DefaultIdentity(game)
	if ctx.Err() != nil {
		return id
	}

	var (
		wg          sync.WaitGroup
		vndbMatches []vndbMatchedVN
		ymMatches   []ymgalMatchedItem
		ymDetail    *metadata.YmGalGameDetail
	)

	if vndbSrc != nil && vndbSrc.VNDB != nil && domain.CanProviderServe(settings, "vndb", domain.CapabilityImage) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			vndbMatches = vndbSrc.searchMatches(ctx, game, 0.58, 4, record)
		}()
	}

	if ymgalSrc != nil && ymgalSrc.YmGal != nil && domain.CanProviderServe(settings, "ymgal", domain.CapabilityImage) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ymMatches, ymDetail = ymgalSrc.resolveMatches(ctx, game, record)
		}()
	}

	wg.Wait()
	return BuildIdentityFromMatches(game, settings, vndbMatches, ymMatches, ymDetail)
}

// BuildIdentityFromMatches merges pre-fetched VNDB and YmGal matches into a
// canonical ResolvedIdentity without performing any network requests.
func BuildIdentityFromMatches(
	game domain.Game,
	settings domain.ProviderSettings,
	vndbMatches []vndbMatchedVN,
	ymMatches []ymgalMatchedItem,
	ymDetail *metadata.YmGalGameDetail,
) ResolvedIdentity {
	id := DefaultIdentity(game)
	id.VNDBMatches = vndbMatches
	id.YmGalMatches = ymMatches
	id.YmGalDetail = ymDetail

	var extraEN, extraJA, extraZH []string
	var extraAliases []string
	steamSeen := make(map[int]struct{})
	for _, appID := range id.SteamAppIDs {
		steamSeen[appID] = struct{}{}
	}
	addSteam := func(rawURL string) {
		sm := reSteamExtAppID.FindStringSubmatch(rawURL)
		if len(sm) < 2 {
			return
		}
		if appID, err := strconv.Atoi(sm[1]); err == nil && appID > 0 {
			if _, dup := steamSeen[appID]; !dup {
				steamSeen[appID] = struct{}{}
				id.SteamAppIDs = append(id.SteamAppIDs, appID)
			}
		}
	}

	officialSeen := make(map[string]struct{})
	addOfficial := func(rawURL, label string) {
		u := strings.TrimSpace(rawURL)
		if !strings.HasPrefix(strings.ToLower(u), "http") {
			return
		}
		addSteam(u)
		if reSteamExtAppID.MatchString(u) {
			return
		}
		if !isExtLinkAllowed(settings, u, label) {
			return
		}
		if reOfficialExtLabel.MatchString(label) || reOfficialExtURL.MatchString(u) || label == "ymgal-website" {
			if _, dup := officialSeen[u]; !dup {
				officialSeen[u] = struct{}{}
				id.OfficialURLs = append(id.OfficialURLs, u)
			}
		}
	}

	// Collect multilingual aliases & external links from high-confidence VNDB matches.
	for i, m := range vndbMatches {
		if i >= 2 || m.conf < 0.65 {
			continue
		}
		if t := strings.TrimSpace(m.vn.Title); t != "" {
			extraEN = append(extraEN, t)
			extraAliases = append(extraAliases, t)
		}
		if t := strings.TrimSpace(m.vn.AltTitle); t != "" {
			extraJA = append(extraJA, t)
			extraAliases = append(extraAliases, t)
		}
		for _, tt := range m.vn.Titles {
			lang := strings.ToLower(strings.TrimSpace(tt.Lang))
			title := strings.TrimSpace(tt.Title)
			latin := strings.TrimSpace(tt.Latin)
			if title != "" {
				extraAliases = append(extraAliases, title)
				switch {
				case lang == "en":
					extraEN = append(extraEN, title)
				case lang == "ja":
					extraJA = append(extraJA, title)
				case strings.HasPrefix(lang, "zh"):
					extraZH = append(extraZH, title)
				}
			}
			if latin != "" {
				extraEN = append(extraEN, latin)
				extraAliases = append(extraAliases, latin)
			}
		}
		for _, ext := range m.vn.ExtLinks {
			addOfficial(ext.URL, ext.Label+" "+ext.Name)
		}
	}

	// Collect multilingual titles & external links from YmGal match/detail.
	if ymDetail != nil {
		if t := strings.TrimSpace(ymDetail.ChineseName); t != "" {
			extraZH = append(extraZH, t)
			extraAliases = append(extraAliases, t)
		}
		if t := strings.TrimSpace(ymDetail.Name); t != "" {
			if hasKana(t) {
				extraJA = append(extraJA, t)
			} else if hasLatinLetter(t) && !hasHan(t) {
				extraEN = append(extraEN, t)
			}
			extraAliases = append(extraAliases, t)
		}
		for _, extName := range ymDetail.ExtensionName {
			if t := strings.TrimSpace(extName.Name); t != "" {
				extraAliases = append(extraAliases, t)
				if hasLatinLetter(t) && !hasHan(t) && !hasKana(t) {
					extraEN = append(extraEN, t)
				} else if hasKana(t) {
					extraJA = append(extraJA, t)
				} else if hasHan(t) {
					extraZH = append(extraZH, t)
				}
			}
		}
		for _, w := range ymDetail.Websites {
			addOfficial(w.Link, "ymgal-website")
		}
	} else if len(ymMatches) > 0 && ymMatches[0].conf >= 0.65 {
		if t := strings.TrimSpace(ymMatches[0].item.ChineseName); t != "" {
			extraZH = append(extraZH, t)
			extraAliases = append(extraAliases, t)
		}
		if t := strings.TrimSpace(ymMatches[0].item.Name); t != "" {
			extraJA = append(extraJA, t)
			extraAliases = append(extraAliases, t)
		}
	}

	// Merge discovered aliases into EnrichedGame.TitleAliases without mutating caller's Game slice.
	aliasSeen := make(map[string]struct{}, len(game.TitleAliases)+len(extraAliases))
	mergedAliases := make([]domain.TitleAlias, 0, len(game.TitleAliases)+len(extraAliases))
	for _, a := range game.TitleAliases {
		cleaned := metadata.CleanText(a.Title)
		if cleaned == "" {
			continue
		}
		k := strings.ToLower(cleaned)
		if _, dup := aliasSeen[k]; dup {
			continue
		}
		aliasSeen[k] = struct{}{}
		mergedAliases = append(mergedAliases, a)
	}
	for _, a := range extraAliases {
		cleaned := metadata.CleanText(a)
		if cleaned == "" {
			continue
		}
		k := strings.ToLower(cleaned)
		if _, dup := aliasSeen[k]; dup {
			continue
		}
		aliasSeen[k] = struct{}{}
		mergedAliases = append(mergedAliases, domain.TitleAlias{Title: cleaned})
	}
	id.EnrichedGame.TitleAliases = mergedAliases
	if id.EnrichedGame.OriginalTitle == "" && len(extraJA) > 0 {
		id.EnrichedGame.OriginalTitle = extraJA[0]
	}

	id.rebuildScriptQueries(extraEN, extraJA, extraZH)
	return id
}
