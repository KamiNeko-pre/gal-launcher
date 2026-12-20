package metadata

import (
	"context"
	"strconv"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/netclient"
)

const (
	bangumiNoMatchTTL     = 7 * 24 * time.Hour
	bangumiNetworkRetry   = 30 * time.Second
	bangumiRateLimitRetry = 5 * time.Minute
)

// GetRatingLookupState classifies whether a game's Bangumi rating record is
// "backoff", "fresh", or "stale".
func GetRatingLookupState(game domain.Game, now time.Time) string {
	if game.BgmRatingNextRetryAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, game.BgmRatingNextRetryAt); err == nil && t.After(now) {
			return "backoff"
		}
	}
	_, checkedErr := time.Parse(time.RFC3339Nano, game.BgmRatingCheckedAt)
	if game.BgmRatingStatus == domain.BgmRatingSuccess && checkedErr == nil {
		return "fresh"
	}
	if game.BgmRatingStatus == domain.BgmRatingNoMatch && checkedErr == nil {
		return "stale"
	}
	if game.BgmRatingStatus == "" && game.BgmID != nil && *game.BgmID > 0 && game.BgmScoreCount != nil && *game.BgmScoreCount > 0 && checkedErr == nil {
		return "fresh"
	}
	return "stale"
}

// RatingPatchForFailure creates a system patch recording retry state without
// overwriting existing BgmScore/BgmID or marking CheckedAt.
func RatingPatchForFailure(status domain.BgmRatingStatus, now time.Time) domain.GamePatch {
	delay := bangumiNetworkRetry
	if status == domain.BgmRatingRateLimited {
		delay = bangumiRateLimitRetry
	}
	attemptAt := now.UTC().Format(time.RFC3339Nano)
	nextRetry := now.Add(delay).UTC().Format(time.RFC3339Nano)
	return domain.GamePatch{
		Mode:                   domain.PatchModeSystem,
		BgmRatingStatus:        &status,
		BgmRatingLastAttemptAt: &attemptAt,
		BgmRatingNextRetryAt:   &nextRetry,
	}
}

// RatingPatchForNoMatch creates a patch recording a verified no-match with bounded TTL.
func RatingPatchForNoMatch(now time.Time) domain.GamePatch {
	zeroF := 0.0
	zeroI := 0
	status := domain.BgmRatingNoMatch
	checked := now.UTC().Format(time.RFC3339Nano)
	nextRetry := now.Add(bangumiNoMatchTTL).UTC().Format(time.RFC3339Nano)
	return domain.GamePatch{
		Mode:                   domain.PatchModeSystem,
		BgmScore:               &zeroF,
		BgmScoreCount:          &zeroI,
		BgmRank:                &zeroI,
		BgmID:                  &zeroI,
		BgmRatingStatus:        &status,
		BgmRatingCheckedAt:     &checked,
		BgmRatingLastAttemptAt: &checked,
		BgmRatingNextRetryAt:   &nextRetry,
	}
}

// RatingPatchForMatch records a matched Bangumi rating and clears retry backoff.
func RatingPatchForMatch(id int, score float64, scoreCount, rank int, now time.Time) domain.GamePatch {
	status := domain.BgmRatingSuccess
	checked := now.UTC().Format(time.RFC3339Nano)
	empty := ""
	return domain.GamePatch{
		Mode:                   domain.PatchModeSystem,
		BgmScore:               &score,
		BgmScoreCount:          &scoreCount,
		BgmRank:                &rank,
		BgmID:                  &id,
		BgmRatingStatus:        &status,
		BgmRatingCheckedAt:     &checked,
		BgmRatingLastAttemptAt: &checked,
		BgmRatingNextRetryAt:   &empty,
	}
}

// LookupRating fetches Bangumi rating for game if CapabilityRating is enabled.
func (c *BangumiClient) LookupRating(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
	now time.Time,
) (domain.GamePatch, netclient.Outcome) {
	if !domain.CanProviderServe(settings, "bangumi", domain.CapabilityRating) {
		return domain.GamePatch{}, netclient.Outcome{Status: domain.NetStatusNoMatch}
	}

	if game.BgmID != nil && *game.BgmID > 0 {
		subj, out := c.GetSubject(ctx, *game.BgmID)
		if out.OK() && subj != nil {
			if subj.Rating.Score > 0 && subj.Rating.Total > 0 {
				rank := subj.Rating.Rank
				if rank == 0 {
					rank = subj.Rank
				}
				return RatingPatchForMatch(subj.ID, subj.Rating.Score, subj.Rating.Total, rank, now), out
			}
		} else if out.Status != domain.NetStatusNoMatch {
			if out.Status == domain.NetStatusCancelled {
				return domain.GamePatch{}, out
			}
			return RatingPatchForFailure(mapNetToBgmFailure(out.Status), now), out
		}
	}

	gameTitles := CollectTitleVariants(game)
	queries := RawTitleQueriesFor(game)
	if len(queries) > 8 {
		queries = queries[:8]
	}
	if len(queries) == 0 {
		return RatingPatchForNoMatch(now), netclient.Outcome{Status: domain.NetStatusNoMatch}
	}

	const exactConfidenceStop = 1.25
	var (
		best         *BangumiSearchItem
		fulfilled    int
		failed       int
		sawRateLimit bool
	)
	recordOutcome := func(items []BangumiSearchItem, out netclient.Outcome, countFailure bool) bool {
		if out.OK() {
			fulfilled++
			best = pickBestBangumiItem(best, rescoreBangumiItems(gameTitles, items))
			return best != nil && best.Confidence >= exactConfidenceStop && best.Score > 0 && best.ScoreCount >= 1
		}
		if countFailure && out.Status != domain.NetStatusNoMatch {
			failed++
			if out.Status == domain.NetStatusRateLimited {
				sawRateLimit = true
			}
		}
		return false
	}

	for _, q := range queries {
		if ctx.Err() != nil {
			return domain.GamePatch{}, netclient.Outcome{Status: domain.NetStatusCancelled, Err: ctx.Err()}
		}
		var (
			wg          sync.WaitGroup
			apiItems    []BangumiSearchItem
			apiOut      netclient.Outcome
			legacyItems []BangumiSearchItem
			legacyOut   netclient.Outcome
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			apiItems, apiOut = c.SearchAPIItems(ctx, q)
		}()
		go func() {
			defer wg.Done()
			legacyItems, legacyOut = c.SearchLegacyItems(ctx, q)
		}()
		wg.Wait()

		if recordOutcome(apiItems, apiOut, true) {
			break
		}
		if recordOutcome(legacyItems, legacyOut, false) {
			break
		}

		webItems, webOut := c.SearchWeb(ctx, q)
		if recordOutcome(webItems, webOut, true) {
			break
		}
	}

	if fulfilled == 0 || (failed > 0 && best == nil) {
		failStatus := domain.BgmRatingNetworkErr
		netStatus := domain.NetStatusNetworkErr
		if sawRateLimit {
			failStatus = domain.BgmRatingRateLimited
			netStatus = domain.NetStatusRateLimited
		}
		return RatingPatchForFailure(failStatus, now), netclient.Outcome{Status: netStatus}
	}

	if best == nil || best.Confidence < 0.72 || best.Score <= 0 || best.ScoreCount < 1 {
		return RatingPatchForNoMatch(now), netclient.Outcome{Status: domain.NetStatusNoMatch}
	}
	return RatingPatchForMatch(best.ID, best.Score, best.ScoreCount, best.Rank, now), netclient.Outcome{Status: domain.NetStatusSuccess}
}

func rescoreBangumiItems(gameTitles []string, items []BangumiSearchItem) []BangumiSearchItem {
	if len(items) == 0 || len(gameTitles) == 0 {
		return items
	}
	rescored := make([]BangumiSearchItem, len(items))
	for i, it := range items {
		bestConf := 0.0
		for _, t := range gameTitles {
			if c := scoreBangumiMatch(t, it.Subtitle, it.Title, it.ScoreCount); c > bestConf {
				bestConf = c
			}
		}
		it.Confidence = bestConf
		rescored[i] = it
	}
	return rescored
}

func pickBestBangumiItem(current *BangumiSearchItem, items []BangumiSearchItem) *BangumiSearchItem {
	for i := 0; i < len(items); i++ {
		cand := items[i]
		if cand.Score <= 0 || cand.ScoreCount < 1 {
			continue
		}
		if current == nil || cand.Confidence > current.Confidence || (cand.Confidence == current.Confidence && cand.ScoreCount > current.ScoreCount) {
			cp := cand
			current = &cp
		}
	}
	return current
}

func mapNetToBgmFailure(status domain.NetStatusCode) domain.BgmRatingStatus {
	switch status {
	case domain.NetStatusRateLimited:
		return domain.BgmRatingRateLimited
	case domain.NetStatusParseError:
		return domain.BgmRatingParseError
	default:
		return domain.BgmRatingNetworkErr
	}
}

// ToBangumiCandidate converts a BangumiSubject into a MetadataCandidate.
func ToBangumiCandidate(query string, subj BangumiSubject, includeImage bool) domain.MetadataCandidate {
	conf := Similarity(query, subj.Name)
	if cn := Similarity(query, subj.NameCN); cn > conf {
		conf = cn
	}
	title := CleanText(subj.NameCN)
	if title == "" {
		title = CleanText(subj.Name)
	}
	cover := ""
	if includeImage {
		cover = CleanText(subj.Images.Large)
		if cover == "" {
			cover = CleanText(subj.Images.Common)
		}
	}
	return domain.MetadataCandidate{
		Source:             "bangumi",
		ProviderID:         "bangumi",
		SourceID:           strconv.Itoa(subj.ID),
		Confidence:         conf,
		MatchedQuery:       query,
		Title:              title,
		OriginalTitle:      CleanText(subj.Name),
		Developer:          "",
		ReleaseDate:        CleanText(subj.Date),
		DescriptionPreview: truncateRunes(StripMarkup(subj.Summary), 220),
		CoverURL:           cover,
	}
}

// ToBangumiLegacyCandidate converts a BangumiSearchItem from SearchLegacyItems
// into a normalized MetadataCandidate using pure [0, 1] title similarity.
func ToBangumiLegacyCandidate(query string, item BangumiSearchItem, includeImage bool) domain.MetadataCandidate {
	conf := Similarity(query, item.Subtitle)
	if cn := Similarity(query, item.Title); cn > conf {
		conf = cn
	}
	title := CleanText(item.Title)
	if title == "" {
		title = CleanText(item.Subtitle)
	}
	cover := ""
	if includeImage {
		cover = CleanText(item.CoverURL)
	}
	return domain.MetadataCandidate{
		Source:             "bangumi",
		ProviderID:         "bangumi",
		SourceID:           strconv.Itoa(item.ID),
		Confidence:         conf,
		MatchedQuery:       query,
		Title:              title,
		OriginalTitle:      CleanText(item.Subtitle),
		Developer:          "",
		ReleaseDate:        CleanText(item.Info),
		DescriptionPreview: truncateRunes(StripMarkup(item.Summary), 220),
		CoverURL:           cover,
	}
}

// ToBangumiPatch hydrates a BangumiSubject into a MetadataRebind GamePatch.
func ToBangumiPatch(
	ctx context.Context,
	game domain.Game,
	subj BangumiSubject,
	confidence float64,
	settings domain.ProviderSettings,
	translator *Translator,
	forceTranslation bool,
	now time.Time,
) domain.GamePatch {
	title := CleanText(subj.NameCN)
	if title == "" {
		title = CleanText(subj.Name)
	}
	origTitle := CleanText(subj.Name)
	descOrig := StripMarkup(subj.Summary)
	descHash := HashDescription(descOrig)

	var transOut TranslationOutcome
	if !domain.CanProviderServe(settings, "bangumi", domain.CapabilityTranslation) {
		transOut = TranslationOutcome{
			Text: descOrig, Original: descOrig, DescriptionZh: game.DescriptionZh,
			SourceHash: descHash, Status: domain.TranslationEmpty, UpdatedAt: now.UTC().Format(time.RFC3339),
		}
	} else if !forceTranslation && game.DescriptionSourceHash == descHash && game.DescriptionZh != "" {
		transOut = TranslationOutcome{
			Text: game.DescriptionZh, Original: descOrig, DescriptionZh: game.DescriptionZh,
			SourceHash: descHash, Status: domain.TranslationSuccess, UpdatedAt: now.UTC().Format(time.RFC3339),
		}
	} else if translator != nil {
		transOut = translator.TranslateDescription(ctx, settings, "bangumi", descOrig, game.DescriptionZh, forceTranslation)
	} else {
		transOut = TranslationOutcome{
			Text: descOrig, Original: descOrig, DescriptionZh: game.DescriptionZh,
			SourceHash: descHash, Status: domain.TranslationFailed, UpdatedAt: now.UTC().Format(time.RFC3339),
		}
	}

	displayDesc := transOut.DescriptionZh
	if displayDesc == "" || transOut.Status == domain.TranslationEmpty || transOut.Status == domain.TranslationFailed {
		if transOut.Status == domain.TranslationFailed && game.DescriptionZh != "" {
			displayDesc = game.DescriptionZh
		} else {
			displayDesc = descOrig
		}
	}

	var loc *domain.LocalizedTitles
	if CleanText(subj.NameCN) != "" {
		loc = &domain.LocalizedTitles{Zh: CleanText(subj.NameCN)}
	}
	var aliases []domain.TitleAlias
	if origTitle != "" {
		aliases = append(aliases, domain.TitleAlias{Title: origTitle})
	}
	if CleanText(subj.NameCN) != "" && CleanText(subj.NameCN) != origTitle {
		aliases = append(aliases, domain.TitleAlias{Title: CleanText(subj.NameCN), Language: "zh"})
	}

	src := "bangumi"
	srcID := strconv.Itoa(subj.ID)
	conf := confidence
	updatedAt := now.UTC().Format(time.RFC3339)

	patch := domain.GamePatch{
		Mode:                  domain.PatchModeMetadataRebind,
		Title:                 strPtrIfNonEmpty(title),
		OriginalTitle:         strPtrIfNonEmpty(origTitle),
		LocalizedTitles:       loc,
		ReleaseDate:           strPtrIfNonEmpty(CleanText(subj.Date)),
		Description:           &displayDesc,
		DescriptionOriginal:   &descOrig,
		DescriptionZh:         &transOut.DescriptionZh,
		TranslationStatus:     &transOut.Status,
		TranslationUpdatedAt:  &transOut.UpdatedAt,
		DescriptionSourceHash: &descHash,
		MetadataSource:        &src,
		MetadataSourceID:      &srcID,
		MetadataConfidence:    &conf,
		UpdatedAt:             &updatedAt,
	}
	if len(aliases) > 0 {
		patch.TitleAliases = &aliases
	}
	if domain.CanProviderServe(settings, "bangumi", domain.CapabilityImage) {
		cover := CleanText(subj.Images.Large)
		if cover == "" {
			cover = CleanText(subj.Images.Common)
		}
		if cover != "" && game.CoverPath == "" {
			patch.CoverPath = &cover
		}
	}

	if domain.CanProviderServe(settings, "bangumi", domain.CapabilityRating) && subj.Rating.Score > 0 && subj.Rating.Total > 0 {
		rank := subj.Rating.Rank
		if rank == 0 {
			rank = subj.Rank
		}
		rPatch := RatingPatchForMatch(subj.ID, subj.Rating.Score, subj.Rating.Total, rank, now)
		patch.BgmScore = rPatch.BgmScore
		patch.BgmScoreCount = rPatch.BgmScoreCount
		patch.BgmRank = rPatch.BgmRank
		patch.BgmID = rPatch.BgmID
		patch.BgmRatingStatus = rPatch.BgmRatingStatus
		patch.BgmRatingCheckedAt = rPatch.BgmRatingCheckedAt
		patch.BgmRatingLastAttemptAt = rPatch.BgmRatingLastAttemptAt
		patch.BgmRatingNextRetryAt = rPatch.BgmRatingNextRetryAt
	} else if domain.CanProviderServe(settings, "bangumi", domain.CapabilityRating) && subj.ID > 0 {
		id := subj.ID
		checked := now.UTC().Format(time.RFC3339Nano)
		status := domain.BgmRatingSuccess
		empty := ""
		patch.BgmID = &id
		patch.BgmRatingStatus = &status
		patch.BgmRatingCheckedAt = &checked
		patch.BgmRatingLastAttemptAt = &checked
		patch.BgmRatingNextRetryAt = &empty
	} else if game.MetadataSource != "bangumi" || game.MetadataSourceID != srcID || (game.BgmID != nil && *game.BgmID != subj.ID) {
		invalidateOldRating(&patch, game, "bangumi", srcID)
	}
	return patch
}
