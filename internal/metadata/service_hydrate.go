package metadata

import (
	"context"
	"strconv"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
)

// HydrateCandidate fetches full details for candidate and produces a
// MetadataRebind GamePatch respecting all capability toggles.
func (s *Service) HydrateCandidate(
	ctx context.Context,
	game domain.Game,
	candidate domain.MetadataCandidate,
	settings domain.ProviderSettings,
	forceTranslation bool,
) (domain.GamePatch, error) {
	providerID := candidate.ProviderID
	if providerID == "" {
		providerID = ProviderIDForSource(candidate.Source)
	}
	if !domain.CanProviderServe(settings, providerID, domain.CapabilityBasic) {
		return domain.GamePatch{}, domain.NewError(domain.ErrValidation, "该资料来源已关闭，无法应用候选")
	}
	if forceTranslation && !domain.CanProviderServe(settings, providerID, domain.CapabilityTranslation) {
		return domain.GamePatch{}, domain.NewError(domain.ErrValidation, "该资料来源的简介翻译已关闭")
	}

	var patch domain.GamePatch
	switch strings.ToLower(strings.TrimSpace(candidate.Source)) {
	case "ymgal":
		if s.YmGal == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrValidation, "月幕 Galgame 客户端未配置")
		}
		var detail *YmGalGameDetail
		_, _, err := RunProvider(ctx, settings, "ymgal", domain.CapabilityBasic, func(ctx context.Context) ([]int, error) {
			res, out := s.YmGal.GetByID(ctx, candidate.SourceID)
			if !out.OK() || res == nil {
				if out.Status == domain.NetStatusNoMatch {
					return nil, nil
				}
				return nil, classifyNetOutcomeError("月幕 Galgame", out, nil)
			}
			detail = res
			return []int{1}, nil
		})
		if err != nil {
			return domain.GamePatch{}, err
		}
		if detail == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrNoMatch, "未找到月幕候选条目")
		}
		now := s.now()
		srcID := strconv.FormatInt(detail.GID, 10)
		patch = ToYmGalPatch(game, *detail, candidate.Confidence, settings, now)
		applyHydrateDescription(ctx, &patch, game, "ymgal", srcID, CleanText(StripMarkup(detail.Introduction)), settings, s.Translator, forceTranslation, now)
		invalidateOldRating(&patch, game, "ymgal", srcID)

	case "steam":
		if s.Steam == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrValidation, "Steam 客户端未配置")
		}
		appID, err := strconv.Atoi(strings.TrimSpace(candidate.SourceID))
		if err != nil || appID <= 0 {
			return domain.GamePatch{}, domain.NewError(domain.ErrValidation, "无效的 Steam AppID")
		}
		var detail *SteamAppDetail
		_, _, err = RunProvider(ctx, settings, "steam", domain.CapabilityBasic, func(ctx context.Context) ([]int, error) {
			res, out := s.Steam.GetAppDetails(ctx, appID)
			if !out.OK() || res == nil {
				if out.Status == domain.NetStatusNoMatch {
					return nil, nil
				}
				return nil, classifyNetOutcomeError("Steam", out, nil)
			}
			detail = res
			return []int{1}, nil
		})
		if err != nil {
			return domain.GamePatch{}, err
		}
		if detail == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrNoMatch, "未找到 Steam 候选条目")
		}
		now := s.now()
		srcID := strconv.Itoa(detail.AppID)
		patch = ToSteamPatch(game, *detail, candidate.Confidence, settings, now)
		desc := CleanText(StripMarkup(detail.ShortDescription))
		if desc == "" {
			desc = CleanText(StripMarkup(detail.AboutTheGame))
		}
		applyHydrateDescription(ctx, &patch, game, "steam", srcID, desc, settings, s.Translator, forceTranslation, now)
		invalidateOldRating(&patch, game, "steam", srcID)

	case "dlsite":
		if s.DLsite == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrValidation, "DLsite 客户端未配置")
		}
		var prod *DLsiteProduct
		_, _, err := RunProvider(ctx, settings, "community", domain.CapabilityBasic, func(ctx context.Context) ([]int, error) {
			res, out := s.DLsite.GetByWorkID(ctx, candidate.SourceID)
			if !out.OK() || res == nil {
				if out.Status == domain.NetStatusNoMatch {
					return nil, nil
				}
				return nil, classifyNetOutcomeError("DLsite", out, nil)
			}
			prod = res
			return []int{1}, nil
		})
		if err != nil {
			return domain.GamePatch{}, err
		}
		if prod == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrNoMatch, "未找到 DLsite 候选条目")
		}
		now := s.now()
		patch = ToDLsitePatch(game, *prod, candidate.Confidence, settings, now)
		applyHydrateDescription(ctx, &patch, game, "dlsite", prod.WorkNo, prod.IntroS, settings, s.Translator, forceTranslation, now)
		invalidateOldRating(&patch, game, "dlsite", prod.WorkNo)

	case "galgamewiki":
		if s.GalgameWiki == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrValidation, "GalgameWiki 客户端未配置")
		}
		var detail *GalgameWikiDetail
		_, _, err := RunProvider(ctx, settings, "community", domain.CapabilityBasic, func(ctx context.Context) ([]int, error) {
			d, _, derr := s.GalgameWiki.GetByID(ctx, candidate.SourceID)
			if derr != nil {
				return nil, derr
			}
			detail = d
			return []int{1}, nil
		})
		if err != nil {
			return domain.GamePatch{}, err
		}
		if detail == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrNoMatch, "未找到 GalgameWiki 候选条目")
		}
		patch = ToGalgameWikiPatch(game, *detail, candidate.Confidence, settings, s.now())
		invalidateOldRating(&patch, game, "galgamewiki", detail.ID)

	case "bangumi":
		if s.Bangumi == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrValidation, "Bangumi 客户端未配置")
		}
		subjID, err := strconv.Atoi(strings.TrimSpace(candidate.SourceID))
		if err != nil || subjID <= 0 {
			return domain.GamePatch{}, domain.NewError(domain.ErrValidation, "无效的 Bangumi 条目")
		}
		var subj *BangumiSubject
		_, _, err = RunProvider(ctx, settings, "bangumi", domain.CapabilityBasic, func(ctx context.Context) ([]int, error) {
			res, out := s.Bangumi.GetSubject(ctx, subjID)
			if !out.OK() || res == nil {
				if out.Status == domain.NetStatusNoMatch {
					return nil, nil
				}
				return nil, classifyNetOutcomeError("Bangumi", out, nil)
			}
			subj = res
			return []int{1}, nil
		})
		if err != nil {
			return domain.GamePatch{}, err
		}
		if subj == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrNoMatch, "未找到 Bangumi 候选条目")
		}
		patch = ToBangumiPatch(ctx, game, *subj, candidate.Confidence, settings, s.Translator, forceTranslation, s.now())

	default:
		if s.VNDB == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrValidation, "VNDB 客户端未配置")
		}
		var vn *VNDBVisualNovel
		_, _, err := RunProvider(ctx, settings, "vndb", domain.CapabilityBasic, func(ctx context.Context) ([]int, error) {
			res, out := s.VNDB.GetByID(ctx, candidate.SourceID)
			if out.OK() && res != nil {
				vn = res
				return []int{1}, nil
			}
			if candidate.Title != "" {
				list, sout := s.VNDB.Search(ctx, candidate.Title)
				if sout.OK() {
					for i := range list {
						if list[i].ID == candidate.SourceID {
							vn = &list[i]
							return []int{1}, nil
						}
					}
				}
			}
			if !out.OK() && out.Status != domain.NetStatusNoMatch {
				return nil, classifyNetOutcomeError("VNDB", out, nil)
			}
			return nil, nil
		})
		if err != nil {
			return domain.GamePatch{}, err
		}
		if vn == nil {
			return domain.GamePatch{}, domain.NewError(domain.ErrNoMatch, "未找到 VNDB 候选条目")
		}
		patch = ToVNDBPatch(ctx, game, *vn, candidate.Confidence, settings, s.Translator, forceTranslation, s.now())
		invalidateOldRating(&patch, game, "vndb", vn.ID)
	}

	emptyReview := []domain.MetadataCandidate{}
	emptyQueued := ""
	patch.MetadataReviewCandidates = &emptyReview
	patch.MetadataReviewQueuedAt = &emptyQueued
	return patch, nil
}

func hasAnyRatingState(game domain.Game) bool {
	return game.BgmScore != nil ||
		game.BgmScoreCount != nil ||
		game.BgmRank != nil ||
		game.BgmID != nil ||
		game.BgmRatingStatus != "" ||
		game.BgmRatingCheckedAt != "" ||
		game.BgmRatingLastAttemptAt != "" ||
		game.BgmRatingNextRetryAt != ""
}

func invalidateOldRating(patch *domain.GamePatch, game domain.Game, source, sourceID string) {
	if !hasAnyRatingState(game) {
		return
	}
	if game.MetadataSource == source && game.MetadataSourceID == sourceID {
		if source != "bangumi" {
			return
		}
		expectedID, err := strconv.Atoi(strings.TrimSpace(sourceID))
		if err != nil || game.BgmID == nil || *game.BgmID == expectedID {
			return
		}
	}
	zeroF := 0.0
	zeroI := 0
	emptyStatus := domain.BgmRatingStatus("")
	emptyStr := ""
	if game.BgmScore != nil {
		patch.BgmScore = &zeroF
	}
	if game.BgmScoreCount != nil {
		patch.BgmScoreCount = &zeroI
	}
	if game.BgmRank != nil {
		patch.BgmRank = &zeroI
	}
	if game.BgmID != nil {
		patch.BgmID = &zeroI
	}
	if game.BgmRatingStatus != "" {
		patch.BgmRatingStatus = &emptyStatus
	}
	if game.BgmRatingCheckedAt != "" {
		patch.BgmRatingCheckedAt = &emptyStr
	}
	if game.BgmRatingLastAttemptAt != "" {
		patch.BgmRatingLastAttemptAt = &emptyStr
	}
	if game.BgmRatingNextRetryAt != "" {
		patch.BgmRatingNextRetryAt = &emptyStr
	}
}

// EnrichBulk runs candidate search, applies bulk match policy, and hydrates
// automatic high-confidence matches.
func (s *Service) EnrichBulk(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
) (domain.BulkMetadataEnrichmentResult, error) {
	candidates, err := s.SearchCandidates(ctx, game, "", settings)
	if err != nil {
		return domain.BulkMetadataEnrichmentResult{}, err
	}
	decision := ClassifyBulkCandidates(candidates)
	if decision.Kind != "apply" || len(decision.Candidates) == 0 {
		return decision, nil
	}
	patch, err := s.HydrateCandidate(ctx, game, decision.Candidates[0], settings, false)
	if err != nil {
		return domain.BulkMetadataEnrichmentResult{}, err
	}
	return domain.BulkMetadataEnrichmentResult{
		Kind:       "apply",
		Metadata:   &patch,
		Confidence: decision.Confidence,
	}, nil
}

// RefreshTranslation retranslates a game's existing original description using
// PatchModeMetadataRetranslate so manualFields and bgmScore are never altered.
func (s *Service) RefreshTranslation(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
) (domain.GamePatch, error) {
	patch, _, err := s.RefreshTranslationWithOutcome(ctx, game, settings)
	return patch, err
}

// RefreshTranslationWithOutcome behaves like RefreshTranslation while also
// returning the full TranslationOutcome (including provider failure details).
func (s *Service) RefreshTranslationWithOutcome(
	ctx context.Context,
	game domain.Game,
	settings domain.ProviderSettings,
) (domain.GamePatch, TranslationOutcome, error) {
	providerID := ProviderIDForSource(game.MetadataSource)
	if providerID != "" {
		if !domain.CanProviderServe(settings, providerID, domain.CapabilityTranslation) {
			return domain.GamePatch{}, TranslationOutcome{}, domain.NewError(domain.ErrValidation, "该资料来源的简介翻译已关闭")
		}
	} else if len(domain.ActiveProvidersFor(settings, domain.CapabilityTranslation)) == 0 {
		return domain.GamePatch{}, TranslationOutcome{}, domain.NewError(domain.ErrValidation, "所有资料源的简介翻译已关闭")
	}
	sourceText := game.DescriptionOriginal
	if sourceText == "" {
		sourceText = game.Description
	}
	if s.Translator == nil {
		return domain.GamePatch{}, TranslationOutcome{}, domain.NewError(domain.ErrValidation, "翻译器未配置")
	}
	out := s.Translator.TranslateDescription(ctx, settings, providerID, sourceText, game.DescriptionZh, true)
	updatedAt := s.now().UTC().Format(time.RFC3339)
	return domain.GamePatch{
		Mode:                  domain.PatchModeMetadataRetranslate,
		DescriptionOriginal:   &out.Original,
		DescriptionZh:         &out.DescriptionZh,
		TranslationStatus:     &out.Status,
		TranslationUpdatedAt:  &out.UpdatedAt,
		DescriptionSourceHash: &out.SourceHash,
		UpdatedAt:             &updatedAt,
	}, out, nil
}

func isDifferentMetadataWork(game domain.Game, source, sourceID string) bool {
	oldSrc := strings.ToLower(strings.TrimSpace(game.MetadataSource))
	oldID := strings.TrimSpace(game.MetadataSourceID)
	if oldSrc == "" && oldID == "" {
		return false
	}
	nextSrc := strings.ToLower(strings.TrimSpace(source))
	nextID := strings.TrimSpace(sourceID)
	return oldSrc != nextSrc || oldID != nextID
}

func resolveRebindDescription(
	ctx context.Context,
	game domain.Game,
	source string,
	sourceID string,
	providerCapID string,
	descOrig string,
	settings domain.ProviderSettings,
	translator *Translator,
	forceTranslation bool,
	now time.Time,
) (displayDesc string, descHash string, transOut TranslationOutcome) {
	descHash = HashDescription(descOrig)
	updatedAt := now.UTC().Format(time.RFC3339)
	differentWork := isDifferentMetadataWork(game, source, sourceID)
	prevZh := game.DescriptionZh
	if differentWork {
		prevZh = ""
	}

	translationAllowed := false
	if providerCapID != "" {
		translationAllowed = domain.CanProviderServe(settings, providerCapID, domain.CapabilityTranslation)
	} else {
		translationAllowed = len(domain.ActiveProvidersFor(settings, domain.CapabilityTranslation)) > 0
	}

	if descOrig == "" {
		transOut = TranslationOutcome{
			Text:          "",
			Original:      "",
			DescriptionZh: prevZh,
			SourceHash:    descHash,
			Status:        domain.TranslationEmpty,
			UpdatedAt:     updatedAt,
		}
		return "", descHash, transOut
	}
	if IsAlreadyChinese(descOrig) {
		transOut = TranslationOutcome{
			Text:          descOrig,
			Original:      descOrig,
			DescriptionZh: descOrig,
			SourceHash:    descHash,
			Status:        domain.TranslationAlreadyZh,
			UpdatedAt:     updatedAt,
		}
		return descOrig, descHash, transOut
	}
	if !translationAllowed {
		transOut = TranslationOutcome{
			Text:          descOrig,
			Original:      descOrig,
			DescriptionZh: prevZh,
			SourceHash:    descHash,
			Status:        domain.TranslationEmpty,
			UpdatedAt:     updatedAt,
		}
	} else if !forceTranslation && !differentWork && game.DescriptionSourceHash == descHash && prevZh != "" {
		transOut = TranslationOutcome{
			Text:          prevZh,
			Original:      descOrig,
			DescriptionZh: prevZh,
			SourceHash:    descHash,
			Status:        domain.TranslationSuccess,
			UpdatedAt:     updatedAt,
		}
	} else if translator != nil {
		transOut = translator.TranslateDescription(ctx, settings, providerCapID, descOrig, prevZh, forceTranslation)
	} else {
		status := domain.TranslationFailed
		if providerCapID == "" {
			status = domain.TranslationEmpty
		}
		transOut = TranslationOutcome{
			Text:          descOrig,
			Original:      descOrig,
			DescriptionZh: prevZh,
			SourceHash:    descHash,
			Status:        status,
			UpdatedAt:     updatedAt,
		}
	}

	displayDesc = transOut.DescriptionZh
	if displayDesc == "" || transOut.Status == domain.TranslationEmpty || transOut.Status == domain.TranslationFailed {
		if transOut.Status == domain.TranslationFailed && prevZh != "" {
			displayDesc = prevZh
		} else {
			displayDesc = descOrig
		}
	}
	return displayDesc, descHash, transOut
}

func applyHydrateDescription(
	ctx context.Context,
	patch *domain.GamePatch,
	game domain.Game,
	source string,
	sourceID string,
	descOrig string,
	settings domain.ProviderSettings,
	translator *Translator,
	forceTranslation bool,
	now time.Time,
) {
	differentWork := isDifferentMetadataWork(game, source, sourceID)
	if descOrig == "" {
		if differentWork && game.DescriptionZh != "" {
			empty := ""
			emptyHash := HashDescription("")
			emptyStatus := domain.TranslationEmpty
			updatedAt := now.UTC().Format(time.RFC3339)
			patch.Description = &empty
			patch.DescriptionOriginal = &empty
			patch.DescriptionZh = &empty
			patch.DescriptionSourceHash = &emptyHash
			patch.TranslationStatus = &emptyStatus
			patch.TranslationUpdatedAt = &updatedAt
		}
		return
	}
	if IsAlreadyChinese(descOrig) {
		return
	}
	displayDesc, descHash, transOut := resolveRebindDescription(ctx, game, source, sourceID, "", descOrig, settings, translator, forceTranslation, now)
	patch.Description = &displayDesc
	patch.DescriptionOriginal = &descOrig
	patch.DescriptionZh = &transOut.DescriptionZh
	patch.TranslationStatus = &transOut.Status
	patch.TranslationUpdatedAt = &transOut.UpdatedAt
	patch.DescriptionSourceHash = &descHash
}
