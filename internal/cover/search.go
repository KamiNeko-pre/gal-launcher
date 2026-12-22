package cover

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"
	"gal-launcher-v2/internal/netclient"
)

const (
	overallSearchTimeout       = 16 * time.Second
	coreSourceTimeout          = 14 * time.Second
	communitySourceTimeout     = 10 * time.Second
	phase2MinRemaining         = 2 * time.Second
	phase2MaxTimeout           = 4 * time.Second
	candidateDownloadTimeoutMs = 6500
)

// SearchStatus classifies overall cover search outcome.
type SearchStatus string

const (
	SearchStatusCandidates   SearchStatus = "candidates"
	SearchStatusNetworkError SearchStatus = "network_error"
	SearchStatusNoMatch      SearchStatus = "no_match"
)

// SearchSummary summarizes a cover search run across attempted providers.
type SearchSummary struct {
	Status SearchStatus
}

// SummarizeCoverSearch distinguishes candidates, genuine no-match, and total
// upstream network failure (all attempted requests failed and 0 candidates).
func SummarizeCoverSearch(candidateCount int, attempts []AttemptRecord) SearchSummary {
	if candidateCount > 0 {
		return SearchSummary{Status: SearchStatusCandidates}
	}
	if len(attempts) > 0 {
		allFailed := true
		for _, a := range attempts {
			if a.OK {
				allFailed = false
				break
			}
		}
		if allFailed {
			return SearchSummary{Status: SearchStatusNetworkError}
		}
	}
	return SearchSummary{Status: SearchStatusNoMatch}
}

// SearchOptions configures cover search behavior.
type SearchOptions struct {
	ForceRefresh bool
	SkipGateway  bool
}

// Orchestrator runs multi-source cover candidate search obeying provider image
// capability toggles, priority ordering, landscape eligibility, and caching.
type Orchestrator struct {
	Client                 *netclient.Client
	Cache                  *CacheStore
	Gateway                *GatewayCoverSource
	Steam                  *SteamCoverSource
	SteamGridDB            *SteamGridDBCoverSource
	IGDB                   *IGDBCoverSource
	CnGal                  *CnGalCoverSource
	YmGal                  *YmGalCoverSource
	VNDB                   *VNDBCoverSource
	Bangumi                *BangumiCoverSource
	Community              *CommunityCoverSource
	WebSearch              *WebSearchCoverSource
	OverallTimeout         time.Duration
	CoreSourceTimeout      time.Duration
	CommunitySourceTimeout time.Duration
	Phase2MaxTimeout       time.Duration
}

func (o *Orchestrator) overallTimeout() time.Duration {
	if o != nil && o.OverallTimeout > 0 {
		return o.OverallTimeout
	}
	return overallSearchTimeout
}

func (o *Orchestrator) coreTimeout() time.Duration {
	if o != nil && o.CoreSourceTimeout > 0 {
		return o.CoreSourceTimeout
	}
	return coreSourceTimeout
}

func (o *Orchestrator) communityTimeout() time.Duration {
	if o != nil && o.CommunitySourceTimeout > 0 {
		return o.CommunitySourceTimeout
	}
	return communitySourceTimeout
}

func (o *Orchestrator) phase2Timeout() time.Duration {
	if o != nil && o.Phase2MaxTimeout > 0 {
		return o.Phase2MaxTimeout
	}
	return phase2MaxTimeout
}

func coverSourcePriority(source string) float64 {
	lower := strings.ToLower(source)
	switch {
	case strings.Contains(lower, "igdb 原画"):
		return 94
	case strings.Contains(lower, "官网") || strings.Contains(lower, "official"):
		return 92
	case strings.Contains(lower, "月幕") || strings.Contains(lower, "ymgal"):
		return 88
	case strings.Contains(lower, "cngal"):
		return 86
	case strings.Contains(lower, "官方图搜") || strings.Contains(lower, "聚合网关"):
		return 76
	case strings.Contains(lower, "dlsite"):
		return 74
	case lower == "steamgriddb" || strings.Contains(lower, "steamgriddb hero"):
		return 68
	case strings.Contains(lower, "steamgriddb"):
		return 66
	case lower == "steam" || strings.Contains(lower, "steam hero"):
		return 68
	case strings.Contains(lower, "2dfan"):
		return 56
	case strings.Contains(lower, "量子") || strings.Contains(lower, "lzacg"):
		return 50
	case strings.Contains(lower, "本地") || strings.Contains(lower, "当前横版图"):
		return 44
	case strings.Contains(lower, "steam 截图") || strings.Contains(lower, "igdb 截图"):
		return 38
	case strings.Contains(lower, "vndb"):
		return 34
	case strings.Contains(lower, "bangumi"):
		return 30
	default:
		return 0
	}
}

func candidateAspectAdjustment(width, height int) float64 {
	if width <= 0 || height <= 0 {
		return 0
	}
	ratio := float64(width) / float64(height)
	switch {
	case ratio >= 1.45 && ratio <= 1.95:
		return 45
	case (ratio >= 1.25 && ratio < 1.45) || (ratio > 1.95 && ratio <= 2.25):
		return 25
	case ratio > 2.25:
		return -45
	default:
		return 0
	}
}

func candidateRankScore(c domain.CoverCandidate) float64 {
	return c.Score + coverSourcePriority(c.Source) + candidateAspectAdjustment(c.Width, c.Height)
}

func isCleanArtworkCandidate(c domain.CoverCandidate) bool {
	if c.Width < 1000 || c.Score < 150 {
		return false
	}
	if c.Height > 0 && float64(c.Width)/float64(c.Height) > 2.25 {
		return false
	}
	lower := strings.ToLower(c.Source)
	return !strings.Contains(lower, "截图") && !strings.Contains(lower, "screenshot")
}

func mergeCoverCandidates(groups ...[]domain.CoverCandidate) []domain.CoverCandidate {
	byPath := make(map[string]domain.CoverCandidate)
	for _, grp := range groups {
		for _, c := range grp {
			if c.Path == "" {
				continue
			}
			if prev, ok := byPath[c.Path]; !ok || candidateRankScore(c) > candidateRankScore(prev) {
				byPath[c.Path] = c
			}
		}
	}
	out := make([]domain.CoverCandidate, 0, len(byPath))
	for _, c := range byPath {
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		li := candidateRankScore(out[i])
		lj := candidateRankScore(out[j])
		if li != lj {
			return li > lj
		}
		return out[i].Width*out[i].Height > out[j].Width*out[j].Height
	})
	if len(out) > maxCachedCoverCandidates {
		out = out[:maxCachedCoverCandidates]
	}
	return out
}

func tagProvider(providerID string, list []domain.CoverCandidate) []domain.CoverCandidate {
	out := make([]domain.CoverCandidate, len(list))
	for i, c := range list {
		if c.ProviderID == "" {
			c.ProviderID = providerID
		}
		out[i] = c
	}
	return out
}

func hasLatinTitle(game domain.Game) bool {
	if hasLatinLetter(game.Title) && !hasHan(game.Title) && !hasKana(game.Title) {
		return true
	}
	if hasLatinLetter(game.OriginalTitle) && !hasHan(game.OriginalTitle) && !hasKana(game.OriginalTitle) {
		return true
	}
	for _, a := range game.TitleAliases {
		if hasLatinLetter(a.Title) && !hasHan(a.Title) && !hasKana(a.Title) {
			return true
		}
	}
	return false
}

// FindCandidates runs a zero-barrier concurrent cover search:
// all independent sources launch immediately at t=0 with full core budget, while VNDB
// and YmGal stream newly discovered Steam AppIDs, English/Romaji titles, and official
// homepage URLs into follow-up enrichment workers as soon as either responds.
func (o *Orchestrator) FindCandidates(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
	opts SearchOptions,
) ([]domain.CoverCandidate, error) {
	cands, _, err := o.FindCandidatesWithDiagnostics(ctx, game, settings, opts)
	return cands, err
}

// FindCandidatesWithDiagnostics runs cover search and returns per-source failure diagnostics.
func (o *Orchestrator) FindCandidatesWithDiagnostics(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
	opts SearchOptions,
) ([]domain.CoverCandidate, domain.SearchDiagnosticsEvent, error) {
	emptyDiag := domain.SearchDiagnosticsEvent{
		GameID:        game.ID,
		Scope:         "cover",
		FailedSources: []domain.SourceFailureDiagnostic{},
	}
	if !opts.ForceRefresh && o.Cache != nil {
		cached := metadata.OrderCoverCandidates(settings, o.Cache.ReadCandidates(game))
		if len(cached) > 0 {
			return cached, emptyDiag, nil
		}
	}

	searchCtx, cancelSearch := context.WithTimeout(ctx, o.overallTimeout())
	defer cancelSearch()

	var mu sync.Mutex
	var attempts []AttemptRecord
	record := func(a AttemptRecord) {
		mu.Lock()
		attempts = append(attempts, a)
		mu.Unlock()
	}
	recordFor := func(sourceLabel, providerID string) func(AttemptRecord) {
		return func(a AttemptRecord) {
			if a.Source == "" {
				a.Source = sourceLabel
			}
			if a.ProviderID == "" {
				a.ProviderID = providerID
			}
			record(a)
		}
	}

	download := func(dlCtx context.Context, rawURL, source string, sourceWeight float64, reason string) *domain.CoverCandidate {
		if rawURL == "" || o.Client == nil || o.Cache == nil || dlCtx.Err() != nil {
			return nil
		}
		destPath := o.Cache.CandidateImagePath(game, rawURL, source)
		info, err := os.Stat(destPath)
		var w, h int
		needFetch := err != nil || info.IsDir() || info.Size() == 0
		if !needFetch {
			var dimErr error
			w, h, dimErr = FileImageDimensions(destPath)
			if dimErr != nil || w <= 0 || h <= 0 {
				needFetch = true
			}
		}
		if needFetch {
			if err == nil && !info.IsDir() {
				_ = os.Remove(destPath)
			}
			data, _, out := o.Client.FetchBytes(dlCtx, http.MethodGet, rawURL, nil, domain.NetRequestOptions{TimeoutMs: candidateDownloadTimeoutMs})
			if (!out.OK() || len(data) == 0) && out.HTTPStatus != http.StatusNotFound && dlCtx.Err() == nil {
				for _, mirrorURL := range steamCDNMirrorFallbackURLs(rawURL) {
					if dlCtx.Err() != nil {
						break
					}
					mData, _, mOut := o.Client.FetchBytes(dlCtx, http.MethodGet, mirrorURL, nil, domain.NetRequestOptions{TimeoutMs: candidateDownloadTimeoutMs})
					if mOut.OK() && len(mData) > 0 {
						data, out = mData, mOut
						break
					}
				}
			}
			rec := attemptFromOutcome(out)
			rec.Source = source
			rec.ProviderID = metadata.ProviderIDForSource(source)
			rec.IsImageDownload = true
			if out.HTTPStatus == http.StatusNotFound {
				rec.NoMatch = true
			}
			if !out.OK() {
				record(rec)
				return nil
			}
			if len(data) == 0 {
				rec.OK = false
				rec.NoMatch = false
				rec.Status = domain.NetStatusParseError
				rec.ErrorKind = "parse"
				rec.Err = errors.New("empty image body")
				record(rec)
				return nil
			}
			dw, dh, dimErr := DecodeImageDimensions(data)
			if dimErr != nil || dw <= 0 || dh <= 0 {
				rec.OK = false
				rec.NoMatch = false
				rec.Status = domain.NetStatusParseError
				rec.ErrorKind = "parse"
				if dimErr == nil {
					dimErr = errors.New("invalid image dimensions")
				}
				rec.Err = dimErr
				record(rec)
				return nil
			}
			if saveErr := o.Cache.SaveImageFile(destPath, data); saveErr != nil {
				rec.OK = false
				rec.NoMatch = false
				rec.Status = domain.NetStatusNetworkErr
				rec.ErrorKind = "io"
				rec.Err = saveErr
				record(rec)
				return nil
			}
			rec.OK = true
			record(rec)
			w, h = dw, dh
		}
		score, ok := ScoreCandidateDimensions(w, h, destPath, sourceWeight+URLHintScore(rawURL))
		if !ok {
			return nil
		}
		return &domain.CoverCandidate{
			ID:     candidateID(source, rawURL),
			Title:  filepath.Base(destPath),
			Source: source,
			Path:   destPath,
			Width:  w,
			Height: h,
			Score:  score,
			Reason: reason,
		}
	}

	var local []domain.CoverCandidate
	if existing := ExistingLocalCandidate(game); existing != nil {
		local = append(local, *existing)
	}
	local = append(local, LocalDirectoryCandidates(game)...)

	// Optional Gateway-first fast path with automatic fallback on error or scarcity.
	var gatewayCands []domain.CoverCandidate
	if !opts.SkipGateway && o.Gateway != nil && strings.TrimSpace(settings.CoverGatewayURL) != "" {
		gwCands, gwOK := o.Gateway.FindCandidates(searchCtx, game, settings, opts.ForceRefresh, download, recordFor("聚合网关", "gateway"))
		gatewayCands = gwCands
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, emptyDiag, ctx.Err()
		}
		if gwOK && len(gwCands) >= 3 {
			merged := mergeCoverCandidates(local, gwCands)
			ordered := metadata.OrderCoverCandidates(settings, merged)
			mu.Lock()
			snap := append([]AttemptRecord(nil), attempts...)
			mu.Unlock()
			diag := buildCoverDiagnostics(game.ID, snap)
			if len(ordered) > 0 && o.Cache != nil {
				if err := o.Cache.WriteCandidates(game, ordered); err != nil {
					return ordered, diag, err
				}
			}
			return ordered, diag, nil
		}
	}

	runBudgeted := func(budget time.Duration, providerID string, fn func(context.Context) []domain.CoverCandidate) []domain.CoverCandidate {
		srcCtx, cancel := context.WithTimeout(searchCtx, budget)
		defer cancel()
		cands, _, _ := metadata.RunProvider(srcCtx, settings, providerID, domain.CapabilityImage, func(runCtx context.Context) ([]domain.CoverCandidate, error) {
			return tagProvider(providerID, fn(runCtx)), nil
		})
		return cands
	}

	coreBudget := o.coreTimeout()
	commBudget := o.communityTimeout()
	baseID := DefaultIdentity(game)
	baseHasSteam := len(baseID.SteamAppIDs) > 0
	baseHasLatin := hasLatinTitle(game)

	var (
		candsMu    sync.Mutex
		allGroups  [][]domain.CoverCandidate
		appendCands = func(grp []domain.CoverCandidate) {
			if len(grp) == 0 {
				return
			}
			candsMu.Lock()
			allGroups = append(allGroups, grp)
			candsMu.Unlock()
		}
	)
	appendCands(local)
	appendCands(gatewayCands)

	type ymRes struct {
		matches []ymgalMatchedItem
		detail  *metadata.YmGalGameDetail
	}
	vndbDoneCh := make(chan []vndbMatchedVN, 1)
	ymDoneCh := make(chan ymRes, 1)

	var wg sync.WaitGroup

	// 1. VNDB (full coreBudget, t=0): single search pass -> immediately streams matches to
	// enrichment AND downloads VNDB screenshots/covers concurrently.
	wg.Add(1)
	go func() {
		defer wg.Done()
		var matches []vndbMatchedVN
		if o.VNDB != nil && o.VNDB.VNDB != nil && domain.CanProviderServe(settings, "vndb", domain.CapabilityImage) {
			vCtx, cancel := context.WithTimeout(searchCtx, coreBudget)
			defer cancel()
			matches = o.VNDB.searchMatches(vCtx, game, 0.58, 4, recordFor("VNDB", "vndb"))
			vndbDoneCh <- matches
			if len(matches) > 0 {
				appendCands(tagProvider("vndb", o.VNDB.FindFromMatches(vCtx, matches, download)))
			}
			return
		}
		vndbDoneCh <- nil
	}()

	// 2. YmGal (full coreBudget, t=0): single search+detail pass -> immediately streams detail
	// to enrichment AND downloads YmGal main visuals concurrently.
	wg.Add(1)
	go func() {
		defer wg.Done()
		if o.YmGal != nil && o.YmGal.YmGal != nil && domain.CanProviderServe(settings, "ymgal", domain.CapabilityImage) {
			yCtx, cancel := context.WithTimeout(searchCtx, coreBudget)
			defer cancel()
			ymRecord := recordFor("月幕 Galgame", "ymgal")
			matches, detail := o.YmGal.resolveMatches(yCtx, game, ymRecord)
			ymDoneCh <- ymRes{matches: matches, detail: detail}
			if len(matches) > 0 || detail != nil {
				appendCands(tagProvider("ymgal", o.YmGal.FindFromResolved(yCtx, game, matches, detail, settings, download, ymRecord, o.Steam == nil)))
			}
			return
		}
		ymDoneCh <- ymRes{}
	}()

	// 3. Steam (full coreBudget, t=0): never blocked waiting on VNDB/YmGal.
	wg.Add(1)
	go func() {
		defer wg.Done()
		if o.Steam == nil {
			return
		}
		appendCands(runBudgeted(coreBudget, "steam", func(sCtx context.Context) []domain.CoverCandidate {
			return o.Steam.FindCandidatesWithIdentity(sCtx, baseID, download, recordFor("Steam", "steam"))
		}))
	}()

	// 4. SteamGridDB (t=0 when SteamAppID or Latin title is already known).
	if o.SteamGridDB != nil && strings.TrimSpace(settings.SteamGridDBAPIKey) != "" && (baseHasSteam || baseHasLatin) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			appendCands(runBudgeted(coreBudget, "steamgriddb", func(sCtx context.Context) []domain.CoverCandidate {
				return o.SteamGridDB.FindCandidatesWithIdentity(sCtx, baseID, settings, download, recordFor("SteamGridDB", "steamgriddb"))
			}))
		}()
	}

	// 5. IGDB (t=0 when Latin title is already known).
	if o.IGDB != nil && strings.TrimSpace(settings.IGDBClientID) != "" && strings.TrimSpace(settings.IGDBClientSecret) != "" && baseHasLatin {
		wg.Add(1)
		go func() {
			defer wg.Done()
			appendCands(runBudgeted(coreBudget, "igdb", func(sCtx context.Context) []domain.CoverCandidate {
				return o.IGDB.FindCandidates(sCtx, baseID, settings, download, recordFor("IGDB", "igdb"))
			}))
		}()
	}

	// 6. CnGal (full coreBudget, t=0).
	wg.Add(1)
	go func() {
		defer wg.Done()
		if o.CnGal == nil {
			return
		}
		appendCands(runBudgeted(coreBudget, "cngal", func(sCtx context.Context) []domain.CoverCandidate {
			return o.CnGal.FindCandidates(sCtx, game, nil, download, recordFor("CnGal", "cngal"))
		}))
	}()

	// 7. Bangumi (full coreBudget, t=0).
	wg.Add(1)
	go func() {
		defer wg.Done()
		if o.Bangumi == nil {
			return
		}
		appendCands(runBudgeted(coreBudget, "bangumi", func(sCtx context.Context) []domain.CoverCandidate {
			return o.Bangumi.FindCandidates(sCtx, game, download, recordFor("Bangumi", "bangumi"))
		}))
	}()

	// 8-10. Community sources (Lzacg, DLsite, 2DFan — all parallel at t=0).
	wg.Add(3)
	go func() {
		defer wg.Done()
		if o.Community == nil {
			return
		}
		appendCands(runBudgeted(commBudget, "community", func(sCtx context.Context) []domain.CoverCandidate {
			return o.Community.FindLzacgCandidates(sCtx, game, true, settings, download, recordFor("量子ACG", "community"))
		}))
	}()
	go func() {
		defer wg.Done()
		if o.Community == nil {
			return
		}
		appendCands(runBudgeted(commBudget, "community", func(sCtx context.Context) []domain.CoverCandidate {
			return o.Community.FindDLsiteCandidates(sCtx, game, download, recordFor("DLsite", "community"))
		}))
	}()
	go func() {
		defer wg.Done()
		if o.Community == nil {
			return
		}
		appendCands(runBudgeted(commBudget, "community", func(sCtx context.Context) []domain.CoverCandidate {
			return o.Community.Find2DFanCandidates(sCtx, game, download, recordFor("2DFan", "community"))
		}))
	}()

	// 11. Streaming Cross-DB Enrichment Dispatcher:
	// As soon as VNDB and/or YmGal return matches, immediately fan out Official Homepage
	// key visuals, newly discovered cross-linked Steam AppIDs, and English/Romaji queries
	// for SteamGridDB and IGDB without blocking any t=0 sources!
	var resolvedIdentity ResolvedIdentity
	wg.Add(1)
	go func() {
		defer wg.Done()
		var vndbMatches []vndbMatchedVN
		var ym ymgalResHolder
		vndbDone, ymDone := false, false
		var seenSteam = make(map[int]struct{})
		for _, id := range baseID.SteamAppIDs {
			seenSteam[id] = struct{}{}
		}
		var seenOfficial = make(map[string]struct{})
		ranSGDBEnriched := false
		ranIGDBEnriched := false

		var enrichWG sync.WaitGroup
		triggerFromCurrent := func() {
			if searchCtx.Err() != nil {
				return
			}
			cur := BuildIdentityFromMatches(game, settings, vndbMatches, ym.matches, ym.detail)
			resolvedIdentity = cur

			// Official homepage key visuals (promoted to main wave!).
			var newOfficial []string
			for _, u := range cur.OfficialURLs {
				if _, dup := seenOfficial[u]; !dup {
					seenOfficial[u] = struct{}{}
					newOfficial = append(newOfficial, u)
				}
			}
			if len(newOfficial) > 0 && o.VNDB != nil {
				enrichWG.Add(1)
				urlsCopy := newOfficial
				go func() {
					defer enrichWG.Done()
					appendCands(runBudgeted(coreBudget, "vndb", func(sCtx context.Context) []domain.CoverCandidate {
						return o.VNDB.FindOfficialFromURLs(sCtx, urlsCopy, download, recordFor("官网主视觉", "vndb"))
					}))
				}()
			}

			// Newly discovered cross-linked Steam AppIDs (e.g., from VNDB/YmGal extlinks).
			var newSteamIDs []int
			for _, appID := range cur.SteamAppIDs {
				if _, dup := seenSteam[appID]; !dup {
					seenSteam[appID] = struct{}{}
					newSteamIDs = append(newSteamIDs, appID)
				}
			}
			if len(newSteamIDs) > 0 && o.Steam != nil {
				for _, appID := range newSteamIDs {
					idCopy := appID
					enrichWG.Add(1)
					go func() {
						defer enrichWG.Done()
						appendCands(runBudgeted(coreBudget, "steam", func(sCtx context.Context) []domain.CoverCandidate {
							return o.Steam.FindByAppID(sCtx, idCopy, cur.EnrichedGame.Title, download, recordFor("Steam", "steam"))
						}))
					}()
				}
			}

			// SteamGridDB enriched pass only when a NEW SteamAppID or a REAL Latin/English title is newly discovered.
			discoveredLatin := !baseHasLatin && hasLatinTitle(cur.EnrichedGame)
			if !ranSGDBEnriched && (len(newSteamIDs) > 0 || (!baseHasSteam && discoveredLatin)) && o.SteamGridDB != nil && strings.TrimSpace(settings.SteamGridDBAPIKey) != "" {
				ranSGDBEnriched = true
				idCopy := cur
				enrichWG.Add(1)
				go func() {
					defer enrichWG.Done()
					appendCands(runBudgeted(coreBudget, "steamgriddb", func(sCtx context.Context) []domain.CoverCandidate {
						return o.SteamGridDB.FindCandidatesWithIdentity(sCtx, idCopy, settings, download, recordFor("SteamGridDB", "steamgriddb"))
					}))
				}()
			}

			// IGDB enriched pass only when a REAL Latin/English title is newly discovered.
			if !ranIGDBEnriched && discoveredLatin && o.IGDB != nil &&
				strings.TrimSpace(settings.IGDBClientID) != "" && strings.TrimSpace(settings.IGDBClientSecret) != "" {
				ranIGDBEnriched = true
				idCopy := cur
				enrichWG.Add(1)
				go func() {
					defer enrichWG.Done()
					appendCands(runBudgeted(coreBudget, "igdb", func(sCtx context.Context) []domain.CoverCandidate {
						return o.IGDB.FindCandidates(sCtx, idCopy, settings, download, recordFor("IGDB", "igdb"))
					}))
				}()
			}
		}

		for !vndbDone || !ymDone {
			select {
			case m := <-vndbDoneCh:
				vndbMatches = m
				vndbDone = true
				triggerFromCurrent()
			case r := <-ymDoneCh:
				ym.matches = r.matches
				ym.detail = r.detail
				ymDone = true
				triggerFromCurrent()
			case <-searchCtx.Done():
				vndbDone = true
				ymDone = true
			}
		}
		if resolvedIdentity.EnrichedGame.Title == "" {
			resolvedIdentity = baseID
		}
		enrichWG.Wait()
	}()

	wg.Wait()

	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, emptyDiag, ctx.Err()
	}

	candidates := mergeCoverCandidates(allGroups...)

	cleanArtworkCount := 0
	for _, c := range candidates {
		if isCleanArtworkCandidate(c) {
			cleanArtworkCount++
		}
	}

	// On-demand fallback when clean high-res artwork is still scarce and budget remains.
	deadline, _ := searchCtx.Deadline()
	remaining := time.Until(deadline)
	needWebFallback := cleanArtworkCount < 4 && o.WebSearch != nil && HasConfiguredWebSearchAPI(settings)
	needSlowComm := cleanArtworkCount < 2 && len(candidates) < 3 && o.Community != nil

	if (needWebFallback || needSlowComm) && ctx.Err() == nil && searchCtx.Err() == nil && remaining >= phase2MinRemaining {
		p2Budget := remaining
		if maxP2 := o.phase2Timeout(); p2Budget > maxP2 {
			p2Budget = maxP2
		}
		var (
			wg2      sync.WaitGroup
			webCands []domain.CoverCandidate
			commSlow []domain.CoverCandidate
		)
		if needWebFallback {
			wg2.Add(1)
			go func() {
				defer wg2.Done()
				webCands = runBudgeted(p2Budget, "community", func(sCtx context.Context) []domain.CoverCandidate {
					return o.WebSearch.FindCandidates(sCtx, resolvedIdentity, settings, download, recordFor("网页图搜", "community"))
				})
			}()
		}
		if needSlowComm {
			wg2.Add(1)
			go func() {
				defer wg2.Done()
				commSlow = runBudgeted(p2Budget, "community", func(sCtx context.Context) []domain.CoverCandidate {
					return o.Community.FindLzacgCandidates(sCtx, resolvedIdentity.EnrichedGame, false, settings, download, recordFor("量子ACG", "community"))
				})
			}()
		}
		wg2.Wait()
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, emptyDiag, ctx.Err()
		}
		candidates = mergeCoverCandidates(candidates, webCands, commSlow)
	}

	mu.Lock()
	snapAttempts := append([]AttemptRecord(nil), attempts...)
	mu.Unlock()
	diag := buildCoverDiagnostics(game.ID, snapAttempts)

	remoteCount := 0
	for _, c := range candidates {
		if c.ProviderID != "local" {
			remoteCount++
		}
	}

	activeImg := domain.ActiveProvidersFor(settings, domain.CapabilityImage)
	allDisabled := len(activeImg) == 0 && strings.TrimSpace(settings.CoverGatewayURL) == "" && !HasConfiguredWebSearchAPI(settings)
	if allDisabled {
		diag.FailedSources = append(diag.FailedSources, domain.SourceFailureDiagnostic{
			Source:  "全部图源",
			Status:  "disabled",
			Message: "所有横版图图源均已关闭",
		})
		if len(candidates) == 0 {
			return nil, diag, domain.WrapError(domain.ErrValidation, "provider_disabled", "所有横版图图源均已关闭，请在设置中至少启用一个图源", "", nil)
		}
	}

	missingKeysOnly := len(snapAttempts) == 0 && len(activeImg) > 0 && o.missingRequiredAPIKeysOnly(settings, activeImg)
	if missingKeysOnly && !allDisabled {
		var missingDiag []domain.SourceFailureDiagnostic
		for _, p := range activeImg {
			if !o.isImageSourceConfigured(p.ID) {
				continue
			}
			missingDiag = append(missingDiag, domain.SourceFailureDiagnostic{
				Source:  p.Label,
				Status:  "auth_failed",
				Message: "未配置 API Key",
			})
		}
		diag.FailedSources = missingDiag
		diag.TotalSources = len(missingDiag)
		if len(candidates) == 0 {
			return nil, diag, nil
		}
	}

	summary := SummarizeCoverSearch(remoteCount, snapAttempts)
	allExternalFailed := summary.Status == SearchStatusNetworkError || (remoteCount == 0 && hasUnrecoveredImageDownloadFailure(snapAttempts))
	if allExternalFailed && len(candidates) == 0 {
		return nil, diag, classifyCoverSearchError(diag)
	}

	ordered := metadata.OrderCoverCandidates(settings, candidates)
	shouldCache := len(ordered) > 0 && remoteCount > 0 && !allDisabled && !missingKeysOnly && !allExternalFailed
	if shouldCache && o.Cache != nil {
		if err := o.Cache.WriteCandidates(game, ordered); err != nil {
			return ordered, diag, err
		}
	}
	return ordered, diag, nil
}

// steamCDNMirrorFallbackURLs generates verified domestic/multi-CDN fallback URLs
// for Steam artwork assets when the primary CDN host is unreachable without a proxy.
func steamCDNMirrorFallbackURLs(rawURL string) []string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "cdn.cloudflare.steamstatic.com",
		"shared.akamai.steamstatic.com",
		"shared.fastly.steamstatic.com",
		"cdn.akamai.steamstatic.com",
		"media.st.dl.eccdnx.com":
	default:
		return nil
	}
	idx := strings.Index(strings.ToLower(u.Path), "/steam/apps/")
	if idx < 0 {
		return nil
	}
	assetPath := u.Path[idx:]
	if u.RawQuery != "" {
		assetPath += "?" + u.RawQuery
	}
	candidates := []string{
		"https://media.st.dl.eccdnx.com" + assetPath,
		"https://shared.akamai.steamstatic.com/store_item_assets" + assetPath,
		"https://shared.fastly.steamstatic.com/store_item_assets" + assetPath,
		"https://cdn.cloudflare.steamstatic.com" + assetPath,
	}
	out := make([]string, 0, len(candidates))
	for _, cand := range candidates {
		if !strings.EqualFold(cand, rawURL) {
			out = append(out, cand)
		}
	}
	return out
}

func (o *Orchestrator) isImageSourceConfigured(providerID string) bool {
	switch providerID {
	case "steam":
		return o.Steam != nil
	case "steamgriddb":
		return o.SteamGridDB != nil
	case "igdb":
		return o.IGDB != nil
	case "cngal":
		return o.CnGal != nil
	case "ymgal":
		return o.YmGal != nil && o.YmGal.YmGal != nil
	case "vndb":
		return o.VNDB != nil && o.VNDB.VNDB != nil
	case "bangumi":
		return o.Bangumi != nil && o.Bangumi.Bangumi != nil
	case "community":
		return o.Community != nil
	default:
		return false
	}
}

func (o *Orchestrator) missingRequiredAPIKeysOnly(settings domain.ProviderSettings, active []domain.ProviderDefinition) bool {
	hasConfigured := false
	for _, p := range active {
		if !o.isImageSourceConfigured(p.ID) {
			continue
		}
		hasConfigured = true
		switch p.ID {
		case "steamgriddb":
			if strings.TrimSpace(settings.SteamGridDBAPIKey) != "" {
				return false
			}
		case "igdb":
			if strings.TrimSpace(settings.IGDBClientID) != "" && strings.TrimSpace(settings.IGDBClientSecret) != "" {
				return false
			}
		default:
			return false
		}
	}
	return hasConfigured
}

func classifyCoverAttemptFailure(rec AttemptRecord) (status, msg string) {
	if errors.Is(rec.Err, context.DeadlineExceeded) || rec.ErrorKind == "timeout" {
		return "timeout", "请求超时"
	}
	if rec.Status == domain.NetStatusRateLimited || rec.HTTPStatus == http.StatusTooManyRequests {
		return "rate_limited", "请求过于频繁（HTTP 429 限流）"
	}
	if rec.HTTPStatus == http.StatusUnauthorized || rec.HTTPStatus == http.StatusForbidden {
		return "auth_failed", fmt.Sprintf("API Key 无效或无权访问（HTTP %d）", rec.HTTPStatus)
	}
	if rec.HTTPStatus >= 400 {
		return "failed", fmt.Sprintf("服务返回 HTTP %d", rec.HTTPStatus)
	}
	if rec.ErrorKind == "invalid_url" {
		return "failed", "搜图网关地址格式无效（需以 http:// 或 https:// 开头）"
	}
	if rec.ErrorKind == "io" {
		return "failed", "写入候选图片缓存失败"
	}
	if rec.Status == domain.NetStatusParseError || rec.ErrorKind == "parse" {
		return "failed", "响应数据解析失败"
	}
	return "failed", "网络连接失败或代理不可达"
}

func coverFailurePriority(status string) int {
	switch status {
	case "auth_failed":
		return 4
	case "rate_limited":
		return 3
	case "timeout":
		return 2
	default:
		return 1
	}
}

func hasUnrecoveredImageDownloadFailure(attempts []AttemptRecord) bool {
	hasImgFail := false
	for _, a := range attempts {
		if !a.IsImageDownload {
			continue
		}
		if a.OK {
			return false
		}
		if a.NoMatch || a.HTTPStatus == http.StatusNotFound {
			continue
		}
		if errors.Is(a.Err, context.Canceled) && a.ErrorKind != "timeout" {
			continue
		}
		hasImgFail = true
	}
	return hasImgFail
}

func buildCoverDiagnostics(gameID string, attempts []AttemptRecord) domain.SearchDiagnosticsEvent {
	type srcAgg struct {
		source       string
		apiSucceeded bool
		imgSucceeded bool
		imgFailed    int
		bestAPISt    string
		bestAPIMsg   string
		bestAPIPrio  int
		bestImgSt    string
		bestImgMsg   string
		bestImgPrio  int
	}
	order := make([]string, 0)
	bySrc := make(map[string]*srcAgg)
	for _, a := range attempts {
		src := strings.TrimSpace(a.Source)
		if src == "" {
			src = "未知图源"
		}
		agg, exists := bySrc[src]
		if !exists {
			agg = &srcAgg{source: src}
			bySrc[src] = agg
			order = append(order, src)
		}
		if a.IsImageDownload {
			if a.OK {
				agg.imgSucceeded = true
				continue
			}
			if a.NoMatch || a.HTTPStatus == http.StatusNotFound {
				continue
			}
			if errors.Is(a.Err, context.Canceled) && a.ErrorKind != "timeout" {
				continue
			}
			agg.imgFailed++
			st, msg := classifyCoverAttemptFailure(a)
			prio := coverFailurePriority(st)
			if prio > agg.bestImgPrio {
				agg.bestImgPrio = prio
				agg.bestImgSt = st
				agg.bestImgMsg = "图片下载失败（" + msg + "）"
			}
			continue
		}
		if a.OK || a.NoMatch {
			agg.apiSucceeded = true
			continue
		}
		if errors.Is(a.Err, context.Canceled) && a.ErrorKind != "timeout" {
			continue
		}
		st, msg := classifyCoverAttemptFailure(a)
		prio := coverFailurePriority(st)
		if prio > agg.bestAPIPrio {
			agg.bestAPIPrio = prio
			agg.bestAPISt = st
			agg.bestAPIMsg = msg
		}
	}

	diag := domain.SearchDiagnosticsEvent{
		GameID:        gameID,
		Scope:         "cover",
		FailedSources: []domain.SourceFailureDiagnostic{},
	}
	for _, src := range order {
		agg := bySrc[src]
		if !agg.apiSucceeded && agg.bestAPIPrio > 0 {
			diag.TotalSources++
			diag.FailedSources = append(diag.FailedSources, domain.SourceFailureDiagnostic{
				Source:  agg.source,
				Status:  agg.bestAPISt,
				Message: agg.bestAPIMsg,
			})
			continue
		}
		if agg.imgFailed > 0 && !agg.imgSucceeded {
			diag.TotalSources++
			diag.FailedSources = append(diag.FailedSources, domain.SourceFailureDiagnostic{
				Source:  agg.source,
				Status:  agg.bestImgSt,
				Message: agg.bestImgMsg,
			})
			continue
		}
		if agg.apiSucceeded || agg.imgSucceeded {
			diag.TotalSources++
			diag.SucceededSources++
		}
	}
	return diag
}

func classifyCoverSearchError(diag domain.SearchDiagnosticsEvent) error {
	if len(diag.FailedSources) == 0 {
		return domain.WrapError(domain.ErrNetwork, "all_sources_failed", "横版图搜索失败：外部来源均不可用，请检查网络或代理后重试", "", nil)
	}
	allAuth := true
	allRate := true
	parts := make([]string, 0, len(diag.FailedSources))
	for _, f := range diag.FailedSources {
		if f.Status != "auth_failed" {
			allAuth = false
		}
		if f.Status != "rate_limited" {
			allRate = false
		}
		parts = append(parts, fmt.Sprintf("%s（%s）", f.Source, f.Message))
	}
	summary := strings.Join(parts, "、")
	if allAuth {
		return domain.WrapError(domain.ErrValidation, "provider_auth_failed", "横版图搜索失败：图源凭据无效或无权访问："+summary+"，请在设置中检查 API Key", "", nil)
	}
	if allRate {
		return domain.WrapError(domain.ErrRateLimited, "rate_limited", "横版图搜索失败：图源请求触发限流："+summary+"，请稍后重试", "", nil)
	}
	return domain.WrapError(domain.ErrNetwork, "all_sources_failed", "横版图搜索失败：所有启用图源均请求失败（"+summary+"），请检查网络或代理后重试", "", nil)
}

type ymgalResHolder struct {
	matches []ymgalMatchedItem
	detail  *metadata.YmGalGameDetail
}
