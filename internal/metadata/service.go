package metadata

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const (
	// Bulk match confidence thresholds matching legacy bulk-match-policy.
	AutoApplyConfidence   = 0.85
	ReviewConfidence      = 0.65
	ClearLeadMargin       = 0.12
	MaxReviewCandidates   = 3
	exactSearchConfidence = 0.92
	maxSearchCandidates   = 12
)

// ClassifyBulkCandidates decides whether search candidates can be auto-applied,
// require manual review, or are unmatched.
func ClassifyBulkCandidates(candidates []domain.MetadataCandidate) domain.BulkMetadataEnrichmentResult {
	ranked := make([]domain.MetadataCandidate, 0, len(candidates))
	for _, c := range candidates {
		if c.Confidence >= 0 {
			ranked = append(ranked, c)
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		return ranked[i].Confidence > ranked[j].Confidence
	})
	if len(ranked) > MaxReviewCandidates {
		ranked = ranked[:MaxReviewCandidates]
	}
	if len(ranked) == 0 || ranked[0].Confidence < ReviewConfidence {
		conf := 0.0
		if len(ranked) > 0 {
			conf = ranked[0].Confidence
		}
		return domain.BulkMetadataEnrichmentResult{Kind: "unmatched", Confidence: conf}
	}

	best := ranked[0]
	clearlyLeading := len(ranked) == 1 || best.Confidence-ranked[1].Confidence >= ClearLeadMargin
	if best.Confidence >= AutoApplyConfidence && clearlyLeading {
		return domain.BulkMetadataEnrichmentResult{
			Kind:       "apply",
			Candidates: []domain.MetadataCandidate{best},
			Confidence: best.Confidence,
		}
	}
	return domain.BulkMetadataEnrichmentResult{
		Kind:       "review",
		Candidates: ranked,
		Confidence: best.Confidence,
	}
}

// Service coordinates capability-aware metadata search, hydration, and
// description retranslation across VNDB, YmGal, Bangumi, Steam, DLsite, and GalgameWiki.
type Service struct {
	VNDB        *VNDBClient
	YmGal       *YmGalClient
	Bangumi     *BangumiClient
	Steam       *SteamClient
	DLsite      *DLsiteClient
	GalgameWiki *GalgameWikiClient
	Translator  *Translator
	Now         func() time.Time
}

func (s *Service) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// SearchCandidates searches enabled basic-metadata providers in priority order.
// Returns ErrValidation if all basic providers are disabled (zero network calls).
func (s *Service) SearchCandidates(
	ctx context.Context,
	game domain.Game,
	keyword string,
	settings domain.ProviderSettings,
) ([]domain.MetadataCandidate, error) {
	cands, _, err := s.SearchCandidatesWithDiagnostics(ctx, game, keyword, settings)
	return cands, err
}

// SearchCandidatesWithDiagnostics searches enabled basic-metadata providers and returns
// per-source failure diagnostics for partial or total failures.
func (s *Service) SearchCandidatesWithDiagnostics(
	ctx context.Context,
	game domain.Game,
	keyword string,
	settings domain.ProviderSettings,
) ([]domain.MetadataCandidate, domain.SearchDiagnosticsEvent, error) {
	diag := domain.SearchDiagnosticsEvent{
		GameID:        game.ID,
		Scope:         "metadata",
		FailedSources: []domain.SourceFailureDiagnostic{},
	}
	providers := domain.ActiveProvidersFor(settings, domain.CapabilityBasic)
	if len(providers) == 0 {
		diag.FailedSources = []domain.SourceFailureDiagnostic{{
			Source:  "全部资料源",
			Status:  "disabled",
			Message: "所有基础资料源均已关闭",
		}}
		return nil, diag, domain.WrapError(domain.ErrValidation, "provider_disabled", "所有基础资料源都已关闭，请至少开启一个来源", "", nil)
	}

	if ref, ok := ParseDirectSourceInput(keyword); ok {
		cands, err := s.searchDirectSource(ctx, ref, CleanText(keyword), settings)
		if err != nil {
			if code, hasCode := domain.ErrorCodeOf(err); !hasCode || code != domain.ErrCancelled {
				st, msg := classifyDomainErrForDiagnostic(err)
				diag.TotalSources = 1
				diag.FailedSources = []domain.SourceFailureDiagnostic{{
					Source:  providerLabelForID(ref.ProviderID),
					Status:  st,
					Message: msg,
				}}
			}
		} else {
			diag.TotalSources = 1
			diag.SucceededSources = 1
		}
		return cands, diag, err
	}

	var queries []string
	if kw := CleanText(keyword); kw != "" {
		tmp := game
		tmp.Title = kw
		tmp.OriginalTitle = kw
		queries = dedupeStrings(append([]string{kw}, TitleQueriesFor(tmp)...))
	} else {
		queries = TitleQueriesFor(game)
	}
	if len(queries) > 10 {
		queries = queries[:10]
	}
	if len(queries) == 0 {
		return nil, diag, nil
	}

	var completedQueries atomic.Int64
	merged := make([]domain.MetadataCandidate, 0, maxSearchCandidates)
	idxByKey := make(map[string]int, maxSearchCandidates)
	mergeCands := func(cands []domain.MetadataCandidate) {
		for _, c := range cands {
			key := strings.ToLower(strings.TrimSpace(c.Source)) + ":" + strings.TrimSpace(c.SourceID)
			if idx, exists := idxByKey[key]; exists {
				if c.Confidence > merged[idx].Confidence {
					merged[idx] = c
				}
			} else {
				idxByKey[key] = len(merged)
				merged = append(merged, c)
			}
		}
	}

	type providerQueryTracker struct {
		mu        sync.Mutex
		succeeded int
		failures  []netclient.Outcome
	}
	recordOutcome := func(tr *providerQueryTracker, out netclient.Outcome) {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		if out.OK() || out.Status == domain.NetStatusNoMatch {
			tr.succeeded++
			return
		}
		if out.Status == domain.NetStatusCancelled && !errors.Is(out.Err, context.DeadlineExceeded) && out.Diagnostic.ErrorKind != "timeout" {
			return
		}
		tr.failures = append(tr.failures, out)
	}

	for providerIdx, provider := range providers {
		if ctx.Err() != nil {
			return nil, diag, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", ctx.Err())
		}
		var (
			cands []domain.MetadataCandidate
			ok    bool
			err   error
			tr    providerQueryTracker
		)
		switch provider.ID {
		case "vndb":
			if s.VNDB == nil {
				continue
			}
			cands, ok, err = RunProvider(ctx, settings, "vndb", domain.CapabilityBasic, func(ctx context.Context) ([]domain.MetadataCandidate, error) {
				includeImg := domain.CanProviderServe(settings, "vndb", domain.CapabilityImage)
				bestByID, err := runConcurrentMetadataQueries(ctx, queries, 4, &completedQueries, func(qCtx context.Context, q string) ([]domain.MetadataCandidate, bool, error) {
					results, out := s.VNDB.Search(qCtx, q)
					if out.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
						return nil, false, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", qCtx.Err())
					}
					recordOutcome(&tr, out)
					if !out.OK() {
						return nil, false, nil
					}
					var items []domain.MetadataCandidate
					for _, vn := range results {
						conf := ScoreVNDBCandidate(q, vn)
						if conf < 0.5 {
							continue
						}
						items = append(items, ToVNDBCandidate(q, vn, conf, includeImg))
					}
					return items, true, nil
				})
				if err != nil {
					return nil, err
				}
				return topSortedCandidates(bestByID, maxSearchCandidates), nil
			})

		case "ymgal":
			if s.YmGal == nil {
				continue
			}
			cands, ok, err = RunProvider(ctx, settings, "ymgal", domain.CapabilityBasic, func(ctx context.Context) ([]domain.MetadataCandidate, error) {
				includeImg := domain.CanProviderServe(settings, "ymgal", domain.CapabilityImage)
				limit := len(queries)
				if limit > 4 {
					limit = 4
				}
				bestByID, err := runConcurrentMetadataQueries(ctx, queries[:limit], 4, &completedQueries, func(qCtx context.Context, q string) ([]domain.MetadataCandidate, bool, error) {
					items, out := s.YmGal.Search(qCtx, q)
					if out.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
						return nil, false, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", qCtx.Err())
					}
					recordOutcome(&tr, out)
					if !out.OK() {
						return nil, false, nil
					}
					var outList []domain.MetadataCandidate
					for _, item := range items {
						conf := ScoreYmGalItem(q, item)
						if conf < 0.5 {
							continue
						}
						outList = append(outList, ToYmGalCandidate(q, item, conf, includeImg))
					}
					return outList, true, nil
				})
				if err != nil {
					return nil, err
				}
				return topSortedCandidates(bestByID, maxSearchCandidates), nil
			})

		case "steam":
			if s.Steam == nil {
				continue
			}
			cands, ok, err = RunProvider(ctx, settings, "steam", domain.CapabilityBasic, func(ctx context.Context) ([]domain.MetadataCandidate, error) {
				includeImg := domain.CanProviderServe(settings, "steam", domain.CapabilityImage)
				limit := len(queries)
				if limit > 4 {
					limit = 4
				}
				bestByID, err := runConcurrentMetadataQueries(ctx, queries[:limit], 4, &completedQueries, func(qCtx context.Context, q string) ([]domain.MetadataCandidate, bool, error) {
					items, out := s.Steam.Search(qCtx, q)
					if out.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
						return nil, false, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", qCtx.Err())
					}
					recordOutcome(&tr, out)
					if !out.OK() {
						return nil, false, nil
					}
					var outList []domain.MetadataCandidate
					for _, item := range items {
						conf := Similarity(q, item.Name)
						if conf < 0.5 {
							continue
						}
						outList = append(outList, ToSteamCandidate(q, item, conf, includeImg, s.Steam.cdnBase()))
					}
					return outList, true, nil
				})
				if err != nil {
					return nil, err
				}
				return topSortedCandidates(bestByID, maxSearchCandidates), nil
			})

		case "community":
			if s.GalgameWiki == nil {
				continue
			}
			cands, ok, err = RunProvider(ctx, settings, "community", domain.CapabilityBasic, func(ctx context.Context) ([]domain.MetadataCandidate, error) {
				includeImg := domain.CanProviderServe(settings, "community", domain.CapabilityImage)
				details, out, err := s.GalgameWiki.Search(ctx, queries[0])
				if out.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
					return nil, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", ctx.Err())
				}
				recordOutcome(&tr, out)
				if err != nil {
					return nil, err
				}
				completedQueries.Add(1)
				var outCands []domain.MetadataCandidate
				for _, d := range details {
					cand := ToGalgameWikiCandidate(queries[0], d, includeImg)
					if cand.Confidence >= 0.5 {
						outCands = append(outCands, cand)
					}
				}
				sort.SliceStable(outCands, func(i, j int) bool { return outCands[i].Confidence > outCands[j].Confidence })
				if len(outCands) > maxSearchCandidates {
					outCands = outCands[:maxSearchCandidates]
				}
				return outCands, nil
			})

		case "bangumi":
			if s.Bangumi == nil {
				continue
			}
			cands, ok, err = RunProvider(ctx, settings, "bangumi", domain.CapabilityBasic, func(ctx context.Context) ([]domain.MetadataCandidate, error) {
				includeImg := domain.CanProviderServe(settings, "bangumi", domain.CapabilityImage)
				limit := len(queries)
				if limit > 4 {
					limit = 4
				}
				bestByID, err := runConcurrentMetadataQueries(ctx, queries[:limit], 4, &completedQueries, func(qCtx context.Context, q string) ([]domain.MetadataCandidate, bool, error) {
					subjects, out := s.Bangumi.SearchSubjects(qCtx, q)
					if out.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
						return nil, false, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", qCtx.Err())
					}
					v0OK := out.OK() || out.Status == domain.NetStatusNoMatch
					bySubjectID := make(map[string]domain.MetadataCandidate)
					hasExact := false
					if out.OK() {
						for _, subj := range subjects {
							cand := ToBangumiCandidate(q, subj, includeImg)
							if cand.Confidence < 0.5 {
								continue
							}
							if cand.Confidence >= exactSearchConfidence {
								hasExact = true
							}
							mergeBangumiCandidate(bySubjectID, cand)
						}
					}

					// Unauthenticated /v0/search/subjects omits some R18/CJK series entries;
					// fall back to or supplement from SearchLegacyItems when v0 fails,
					// yields too few/no high-confidence hits, or an unnumbered series query
					// has not yet saturated the candidate pool.
					needLegacy := !v0OK || len(bySubjectID) == 0 || !hasExact || (EditionSignature(q) == "" && len(bySubjectID) < maxSearchCandidates)
					legacyOK := false
					var legacyOut netclient.Outcome
					if needLegacy {
						legacyItems, lOut := s.Bangumi.SearchLegacyItems(qCtx, q)
						legacyOut = lOut
						if legacyOut.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
							return nil, false, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", qCtx.Err())
						}
						if legacyOut.OK() || legacyOut.Status == domain.NetStatusNoMatch {
							legacyOK = true
						}
						if legacyOut.OK() {
							for _, item := range legacyItems {
								cand := ToBangumiLegacyCandidate(q, item, includeImg)
								if cand.Confidence < 0.5 {
									continue
								}
								mergeBangumiCandidate(bySubjectID, cand)
							}
						}
					}

					if !v0OK && !legacyOK {
						if !out.OK() {
							recordOutcome(&tr, out)
						}
						if needLegacy && !legacyOut.OK() {
							recordOutcome(&tr, legacyOut)
						}
						return nil, false, nil
					}
					tr.mu.Lock()
					tr.succeeded++
					tr.mu.Unlock()
					outList := make([]domain.MetadataCandidate, 0, len(bySubjectID))
					for _, cand := range bySubjectID {
						outList = append(outList, cand)
					}
					return outList, true, nil
				})
				if err != nil {
					return nil, err
				}
				return topSortedCandidates(bestByID, maxSearchCandidates), nil
			})
		}

		if code, hasCode := domain.ErrorCodeOf(err); hasCode && code == domain.ErrCancelled {
			return nil, diag, err
		}

		tr.mu.Lock()
		succ := tr.succeeded
		fails := append([]netclient.Outcome(nil), tr.failures...)
		tr.mu.Unlock()

		if succ > 0 || (ok && err == nil && len(fails) == 0) {
			diag.TotalSources++
			diag.SucceededSources++
		} else if len(fails) > 0 || err != nil {
			st, msg := pickMetadataProviderFailure(fails, err)
			diag.TotalSources++
			diag.FailedSources = append(diag.FailedSources, domain.SourceFailureDiagnostic{
				Source:  provider.Label,
				Status:  st,
				Message: msg,
			})
		}

		if ok && len(cands) > 0 {
			mergeCands(cands)
			if s.shouldStopCandidateSearch(merged, providers, providerIdx) {
				return sortAndCapCandidates(merged, maxSearchCandidates), diag, nil
			}
		}
	}

	if ctx.Err() != nil {
		return nil, diag, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", ctx.Err())
	}
	if len(merged) > 0 {
		return sortAndCapCandidates(merged, maxSearchCandidates), diag, nil
	}
	if len(diag.FailedSources) > 0 && diag.SucceededSources == 0 {
		return nil, diag, classifyMetadataSearchError(diag)
	}
	if completedQueries.Load() == 0 && diag.SucceededSources == 0 {
		return nil, diag, domain.WrapError(domain.ErrNetwork, "all_sources_failed", "资料搜索失败：所有启用的资料源均不可用，请检查网络后重试", "", nil)
	}
	return nil, diag, nil
}

func mergeBangumiCandidate(dst map[string]domain.MetadataCandidate, cand domain.MetadataCandidate) {
	prev, exists := dst[cand.SourceID]
	if !exists {
		dst[cand.SourceID] = cand
		return
	}
	best, other := prev, cand
	if cand.Confidence > prev.Confidence {
		best, other = cand, prev
	}
	if best.DescriptionPreview == "" {
		best.DescriptionPreview = other.DescriptionPreview
	}
	if best.CoverURL == "" {
		best.CoverURL = other.CoverURL
	}
	if best.ReleaseDate == "" {
		best.ReleaseDate = other.ReleaseDate
	}
	if best.Title == "" {
		best.Title = other.Title
	}
	if best.OriginalTitle == "" {
		best.OriginalTitle = other.OriginalTitle
	}
	dst[cand.SourceID] = best
}

func isChineseMetadataSource(source string) bool {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "ymgal", "bangumi", "galgamewiki", "community":
		return true
	default:
		return false
	}
}

func (s *Service) isProviderConfigured(providerID string) bool {
	switch providerID {
	case "vndb":
		return s.VNDB != nil
	case "ymgal":
		return s.YmGal != nil
	case "bangumi":
		return s.Bangumi != nil
	case "steam":
		return s.Steam != nil
	case "community":
		return s.GalgameWiki != nil
	default:
		return false
	}
}

func (s *Service) hasRemainingProvider(providers []domain.ProviderDefinition, coreChineseOnly bool) bool {
	for _, p := range providers {
		if !s.isProviderConfigured(p.ID) {
			continue
		}
		if coreChineseOnly {
			if p.ID == "ymgal" || p.ID == "bangumi" {
				return true
			}
		} else if isChineseMetadataSource(p.ID) {
			return true
		}
	}
	return false
}

// shouldStopCandidateSearch prevents a single early high-scoring hit from
// short-circuiting series installments or blocking Chinese-source enrichment.
func (s *Service) shouldStopCandidateSearch(
	merged []domain.MetadataCandidate,
	providers []domain.ProviderDefinition,
	currentIdx int,
) bool {
	if currentIdx >= len(providers)-1 || len(merged) == 0 {
		return false
	}
	exactSources := make(map[string]struct{})
	hasChinese := false
	for _, c := range merged {
		src := strings.ToLower(strings.TrimSpace(c.Source))
		if isChineseMetadataSource(src) {
			hasChinese = true
		}
		if c.Confidence >= exactSearchConfidence {
			exactSources[src] = struct{}{}
		}
	}
	if len(exactSources) == 0 {
		return false
	}
	remaining := providers[currentIdx+1:]
	if s.hasRemainingProvider(remaining, true) {
		return false
	}
	if len(merged) >= maxSearchCandidates {
		return hasChinese || !s.hasRemainingProvider(remaining, false)
	}
	if len(exactSources) < 2 {
		return false
	}
	return hasChinese
}

func runConcurrentMetadataQueries(
	ctx context.Context,
	queries []string,
	workers int,
	completed *atomic.Int64,
	fn func(context.Context, string) ([]domain.MetadataCandidate, bool, error),
) (map[string]domain.MetadataCandidate, error) {
	bestByID := make(map[string]domain.MetadataCandidate)
	if len(queries) == 0 {
		return bestByID, nil
	}
	if workers <= 0 || workers > len(queries) {
		workers = len(queries)
	}
	var (
		mu       sync.Mutex
		firstErr error
		nextIdx  atomic.Int64
		wg       sync.WaitGroup
	)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				idx := int(nextIdx.Add(1) - 1)
				if idx >= len(queries) {
					return
				}
				list, ok, err := fn(ctx, queries[idx])
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					return
				}
				if !ok {
					continue
				}
				completed.Add(1)
				mu.Lock()
				for _, cand := range list {
					if prev, exists := bestByID[cand.SourceID]; !exists || prev.Confidence < cand.Confidence {
						bestByID[cand.SourceID] = cand
					}
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if ctx.Err() != nil {
		return nil, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", ctx.Err())
	}
	return bestByID, nil
}

func sortAndCapCandidates(items []domain.MetadataCandidate, maxCount int) []domain.MetadataCandidate {
	if len(items) == 0 {
		return nil
	}
	out := make([]domain.MetadataCandidate, len(items))
	copy(out, items)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Confidence > out[j].Confidence })
	if maxCount > 0 && len(out) > maxCount {
		out = out[:maxCount]
	}
	return out
}

func topSortedCandidates(byID map[string]domain.MetadataCandidate, maxCount int) []domain.MetadataCandidate {
	if len(byID) == 0 {
		return nil
	}
	out := make([]domain.MetadataCandidate, 0, len(byID))
	for _, c := range byID {
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Confidence > out[j].Confidence })
	if len(out) > maxCount {
		out = out[:maxCount]
	}
	return out
}

func (s *Service) searchDirectSource(
	ctx context.Context,
	ref DirectSourceRef,
	rawQuery string,
	settings domain.ProviderSettings,
) ([]domain.MetadataCandidate, error) {
	if !domain.CanProviderServe(settings, ref.ProviderID, domain.CapabilityBasic) {
		return nil, domain.NewError(domain.ErrValidation, fmt.Sprintf("直连来源 %s 已关闭，请先在设置中启用", ref.ProviderID))
	}
	includeImg := domain.CanProviderServe(settings, ref.ProviderID, domain.CapabilityImage)

	cands, _, err := RunProvider(ctx, settings, ref.ProviderID, domain.CapabilityBasic, func(ctx context.Context) ([]domain.MetadataCandidate, error) {
		switch ref.Source {
		case "vndb":
			if s.VNDB == nil {
				return nil, domain.NewError(domain.ErrValidation, "VNDB 客户端未配置")
			}
			vn, out := s.VNDB.GetByID(ctx, ref.SourceID)
			if out.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
				return nil, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", ctx.Err())
			}
			if !out.OK() || vn == nil {
				if out.Status == domain.NetStatusNoMatch {
					return nil, nil
				}
				return nil, classifyNetOutcomeError("VNDB", out, nil)
			}
			return []domain.MetadataCandidate{ToVNDBCandidate(rawQuery, *vn, 1.0, includeImg)}, nil

		case "bangumi":
			if s.Bangumi == nil {
				return nil, domain.NewError(domain.ErrValidation, "Bangumi 客户端未配置")
			}
			subjID, parseErr := strconv.Atoi(ref.SourceID)
			if parseErr != nil || subjID <= 0 {
				return nil, domain.NewError(domain.ErrValidation, "无效的 Bangumi 条目 ID")
			}
			subj, out := s.Bangumi.GetSubject(ctx, subjID)
			if out.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
				return nil, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", ctx.Err())
			}
			if !out.OK() || subj == nil {
				if out.Status == domain.NetStatusNoMatch {
					return nil, nil
				}
				return nil, classifyNetOutcomeError("Bangumi", out, nil)
			}
			cand := ToBangumiCandidate(rawQuery, *subj, includeImg)
			cand.Confidence = 1.0
			return []domain.MetadataCandidate{cand}, nil

		case "ymgal":
			if s.YmGal == nil {
				return nil, domain.NewError(domain.ErrValidation, "月幕 Galgame 客户端未配置")
			}
			detail, out := s.YmGal.GetByID(ctx, ref.SourceID)
			if out.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
				return nil, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", ctx.Err())
			}
			if !out.OK() || detail == nil {
				if out.Status == domain.NetStatusNoMatch {
					return nil, nil
				}
				return nil, classifyNetOutcomeError("月幕 Galgame", out, nil)
			}
			return []domain.MetadataCandidate{ToYmGalDetailCandidate(rawQuery, *detail, 1.0, includeImg)}, nil

		case "steam":
			if s.Steam == nil {
				return nil, domain.NewError(domain.ErrValidation, "Steam 客户端未配置")
			}
			appID, parseErr := strconv.Atoi(ref.SourceID)
			if parseErr != nil || appID <= 0 {
				return nil, domain.NewError(domain.ErrValidation, "无效的 Steam AppID")
			}
			detail, out := s.Steam.GetAppDetails(ctx, appID)
			if out.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
				return nil, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", ctx.Err())
			}
			if !out.OK() || detail == nil {
				if out.Status == domain.NetStatusNoMatch {
					return nil, nil
				}
				return nil, classifyNetOutcomeError("Steam", out, nil)
			}
			return []domain.MetadataCandidate{ToSteamDetailCandidate(rawQuery, *detail, 1.0, includeImg)}, nil

		case "dlsite":
			if s.DLsite == nil {
				return nil, domain.NewError(domain.ErrValidation, "DLsite 客户端未配置")
			}
			prod, out := s.DLsite.GetByWorkID(ctx, ref.SourceID)
			if out.Status == domain.NetStatusCancelled && errors.Is(ctx.Err(), context.Canceled) {
				return nil, domain.WrapError(domain.ErrCancelled, "cancelled", "资料搜索已取消", "", ctx.Err())
			}
			if !out.OK() || prod == nil {
				if out.Status == domain.NetStatusNoMatch {
					return nil, nil
				}
				return nil, classifyNetOutcomeError("DLsite", out, nil)
			}
			return []domain.MetadataCandidate{ToDLsiteCandidate(rawQuery, *prod, 1.0, includeImg)}, nil
		}
		return nil, nil
	})
	return cands, err
}

func providerLabelForID(id string) string {
	for _, p := range domain.DefaultProviders {
		if p.ID == id {
			return p.Label
		}
	}
	return id
}

func classifyNetOutcomeForDiagnostic(out netclient.Outcome, err error) (status, msg string) {
	if errors.Is(out.Err, context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || out.Diagnostic.ErrorKind == "timeout" {
		return "timeout", "请求超时"
	}
	if out.Status == domain.NetStatusRateLimited || out.HTTPStatus == http.StatusTooManyRequests {
		return "rate_limited", "请求过于频繁（HTTP 429 限流）"
	}
	if out.HTTPStatus == http.StatusUnauthorized || out.HTTPStatus == http.StatusForbidden {
		return "auth_failed", fmt.Sprintf("凭据无效或无权访问（HTTP %d）", out.HTTPStatus)
	}
	if out.HTTPStatus >= 400 {
		return "failed", fmt.Sprintf("服务返回 HTTP %d", out.HTTPStatus)
	}
	if out.Status == domain.NetStatusParseError || out.Diagnostic.ErrorKind == "parse" {
		return "failed", "响应数据解析失败"
	}
	if err != nil {
		var de *domain.DomainError
		if errors.As(err, &de) && de.Message != "" {
			return "failed", de.Message
		}
	}
	return "failed", "网络连接失败或代理不可达"
}

func classifyDomainErrForDiagnostic(err error) (status, msg string) {
	var de *domain.DomainError
	if errors.As(err, &de) && de != nil {
		switch {
		case de.Code == domain.ErrRateLimited || de.Kind == "rate_limited":
			return "rate_limited", de.Message
		case de.Kind == "provider_auth_failed":
			return "auth_failed", de.Message
		case de.Kind == "timeout":
			return "timeout", de.Message
		case de.Kind == "provider_disabled":
			return "disabled", de.Message
		default:
			return "failed", de.Message
		}
	}
	return "failed", err.Error()
}

func pickMetadataProviderFailure(outcomes []netclient.Outcome, fallbackErr error) (status, msg string) {
	bestPrio := 0
	bestStatus := "failed"
	bestMsg := "网络连接失败或代理不可达"
	prioOf := func(st string) int {
		switch st {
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
	for _, out := range outcomes {
		st, m := classifyNetOutcomeForDiagnostic(out, fallbackErr)
		if p := prioOf(st); p > bestPrio {
			bestPrio = p
			bestStatus = st
			bestMsg = m
		}
	}
	if bestPrio == 0 && fallbackErr != nil {
		return classifyDomainErrForDiagnostic(fallbackErr)
	}
	return bestStatus, bestMsg
}

func classifyMetadataSearchError(diag domain.SearchDiagnosticsEvent) error {
	if len(diag.FailedSources) == 0 {
		return domain.WrapError(domain.ErrNetwork, "all_sources_failed", "资料搜索失败：所有启用的资料源均不可用，请检查网络后重试", "", nil)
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
		return domain.WrapError(domain.ErrValidation, "provider_auth_failed", "资料搜索失败：资料源凭据无效或无权访问（"+summary+"）", "", nil)
	}
	if allRate {
		return domain.WrapError(domain.ErrRateLimited, "rate_limited", "资料搜索失败：资料源触发请求限流（"+summary+"），请稍后重试", "", nil)
	}
	return domain.WrapError(domain.ErrNetwork, "all_sources_failed", "资料搜索失败：所有启用的资料源均请求失败（"+summary+"），请检查网络或代理后重试", "", nil)
}

func classifyNetOutcomeError(sourceLabel string, out netclient.Outcome, fallbackErr error) *domain.DomainError {
	st, msg := classifyNetOutcomeForDiagnostic(out, fallbackErr)
	switch st {
	case "rate_limited":
		return domain.WrapError(domain.ErrRateLimited, "rate_limited", sourceLabel+" "+msg+"，请稍后重试", "", out.Err)
	case "auth_failed":
		return domain.WrapError(domain.ErrValidation, "provider_auth_failed", sourceLabel+" "+msg, "", out.Err)
	case "timeout":
		return domain.WrapError(domain.ErrNetwork, "timeout", sourceLabel+" 请求超时，请检查网络或代理后重试", "", out.Err)
	default:
		return domain.WrapError(domain.ErrNetwork, "network_error", sourceLabel+" 查询失败（"+msg+"），请检查网络或代理后重试", "", out.Err)
	}
}
