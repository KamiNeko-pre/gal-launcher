package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"gal-launcher-v2/internal/domain"
	"gal-launcher-v2/internal/metadata"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// MetadataQueueState matches frontend MetadataServiceAPI.getMetadataQueue.
type MetadataQueueState struct {
	Summary domain.MetadataQueueSummary `json:"summary"`
	Tasks   []domain.MetadataQueueTask  `json:"tasks"`
}

// ResolveReviewPayload matches frontend MetadataServiceAPI.resolveMetadataReview.
type ResolveReviewPayload struct {
	Kind       string            `json:"kind"` // apply | unmatched | dismiss
	Metadata   *PickedLaunchFile `json:"metadata,omitempty"`
	Confidence float64           `json:"confidence,omitempty"`
}

// ResolveReviewResponse matches frontend MetadataServiceAPI.resolveMetadataReview return type.
type ResolveReviewResponse struct {
	ID     string       `json:"id"`
	Status string       `json:"status"`
	Game   *domain.Game `json:"game,omitempty"`
}

// ApplyMetadataPatchRequest matches frontend ApplyMetadataPatchRequest DTO.
type ApplyMetadataPatchRequest struct {
	GameID   string            `json:"gameId"`
	Source   string            `json:"source"`
	SourceID string            `json:"sourceId,omitempty"`
	Mode     string            `json:"mode"` // rebind | translate
	Hydrate  bool              `json:"hydrate,omitempty"`
	Patch    *PickedLaunchFile `json:"patch"`
}

// OpenBangumiResult matches frontend MetadataServiceAPI.openBangumi.
type OpenBangumiResult struct {
	Game    domain.Game `json:"game"`
	URL     string      `json:"url"`
	Matched bool        `json:"matched"`
	Error   string      `json:"error,omitempty"`
}

// MetadataService exposes Wails bindings for metadata search, hydration, translation,
// Bangumi ratings, and the resumable background metadata queue.
type MetadataService struct {
	c *Container
}

func (c *Container) emitMetadataSummary(summary domain.MetadataQueueSummary, task *domain.MetadataQueueTask) {
	payload := map[string]any{
		"total":         summary.Total,
		"processed":     summary.Processed,
		"autoCompleted": summary.AutoCompleted,
		"review":        summary.Review,
		"unmatched":     summary.Unmatched,
		"failed":        summary.Failed,
		"remaining":     summary.Remaining,
		"pending":       summary.Pending,
		"processing":    summary.Processing,
		"cancelled":     summary.Cancelled,
	}
	if task != nil {
		payload["task"] = *task
		if task.Status == domain.QueueStatusAutoCompleted ||
			task.Status == domain.QueueStatusReview ||
			task.Status == domain.QueueStatusUnmatched {
			if repo, bErr := c.requireRepo(); bErr == nil {
				if g, gErr := repo.GetGame(context.Background(), task.GameID); gErr == nil {
					payload["game"] = g
				}
			}
		}
	}
	c.emitter.Emit("metadata:progress", payload)
}

func (c *Container) startMetadataQueueBackground() {
	if c.MetaQueue == nil {
		return
	}
	go func() {
		_, runErr := c.MetaQueue.Run(context.Background(), func(p metadata.QueueProgress) {
			c.emitMetadataSummary(p.Summary, p.Task)
		})
		if runErr != nil {
			c.emitter.Emit("metadata:queueError", map[string]any{
				"message": runErr.Error(),
			})
		}
	}()
}

// EnqueueMetadata enqueues gameIds for background enrichment and starts processing asynchronously.
func (s *MetadataService) EnqueueMetadata(gameIds []string) (domain.MetadataQueueSummary, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return domain.MetadataQueueSummary{}, bErr
	}
	ctx := s.c.Context()
	if _, err := s.c.MetaQueue.Resume(ctx); err != nil {
		return domain.MetadataQueueSummary{}, err
	}
	if _, err := s.c.MetaQueue.Enqueue(ctx, gameIds); err != nil {
		return domain.MetadataQueueSummary{}, err
	}
	s.c.startMetadataQueueBackground()
	return s.c.MetaQueue.Summary(), nil
}

// GetMetadataQueue returns the current queue summary and task list.
func (s *MetadataService) GetMetadataQueue() (MetadataQueueState, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return MetadataQueueState{}, bErr
	}
	return MetadataQueueState{
		Summary: s.c.MetaQueue.Summary(),
		Tasks:   s.c.MetaQueue.Tasks(),
	}, nil
}

// CancelMetadataQueue marks the metadata queue cancelled while retaining remaining items.
func (s *MetadataService) CancelMetadataQueue() (domain.MetadataQueueSummary, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return domain.MetadataQueueSummary{}, bErr
	}
	sum, err := s.c.MetaQueue.Cancel(s.c.Context())
	if err != nil {
		return domain.MetadataQueueSummary{}, err
	}
	s.c.emitMetadataSummary(sum, nil)
	return sum, nil
}

// ResumeMetadataQueue resumes a previously cancelled metadata queue and starts processing pending items.
func (s *MetadataService) ResumeMetadataQueue() (domain.MetadataQueueSummary, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return domain.MetadataQueueSummary{}, bErr
	}
	sum, err := s.c.MetaQueue.Resume(s.c.Context())
	if err != nil {
		return domain.MetadataQueueSummary{}, err
	}
	s.c.emitMetadataSummary(sum, nil)
	if sum.Pending > 0 {
		s.c.startMetadataQueueBackground()
	}
	return sum, nil
}

// RetryMetadataFailures resets failed tasks to pending, resumes the queue, and returns retried IDs.
func (s *MetadataService) RetryMetadataFailures() ([]string, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return nil, bErr
	}
	ctx := s.c.Context()
	retried, err := s.c.MetaQueue.RetryFailed(ctx, nil)
	if err != nil {
		return nil, err
	}
	if len(retried) > 0 {
		if _, err := s.c.MetaQueue.Resume(ctx); err != nil {
			return nil, err
		}
		s.c.emitMetadataSummary(s.c.MetaQueue.Summary(), nil)
		s.c.startMetadataQueueBackground()
	}
	return retried, nil
}

// DismissMetadataTask dismisses unmatched/failed terminal tasks (when gameId is empty)
// or a single task matching gameId/taskId, emitting updated queue summary immediately.
func (s *MetadataService) DismissMetadataTask(gameId string) (domain.MetadataQueueSummary, error) {
	if _, bErr := s.c.requireRepo(); bErr != nil {
		return domain.MetadataQueueSummary{}, bErr
	}
	sum, err := s.c.MetaQueue.DismissTask(s.c.Context(), strings.TrimSpace(gameId))
	if err != nil {
		return domain.MetadataQueueSummary{}, err
	}
	s.c.emitMetadataSummary(sum, nil)
	return sum, nil
}

// ResolveMetadataReview applies a user-selected review candidate or marks the task unmatched,
// clearing stale MetadataReviewCandidates and MetadataReviewQueuedAt in both paths.
func (s *MetadataService) ResolveMetadataReview(gameId string, result ResolveReviewPayload) (ResolveReviewResponse, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return ResolveReviewResponse{}, bErr
	}
	ctx := s.c.Context()
	var payload domain.BulkMetadataEnrichmentResult
	payload.Kind = result.Kind
	payload.Confidence = result.Confidence
	if result.Kind == "apply" && result.Metadata != nil {
		patch := pickedToPatch(*result.Metadata, domain.PatchModeMetadataRebind, "", "")
		emptyReview := []domain.MetadataCandidate{}
		emptyQueued := ""
		patch.MetadataReviewCandidates = &emptyReview
		patch.MetadataReviewQueuedAt = &emptyQueued
		if patch.CoverPath != nil {
			archived, err := (&LibraryService{c: s.c}).archiveLocalImageIfPresent(*patch.CoverPath)
			if err != nil {
				return ResolveReviewResponse{}, err
			}
			patch.CoverPath = &archived
		}
		if patch.BackgroundPath != nil {
			archived, err := (&LibraryService{c: s.c}).archiveLocalImageIfPresent(*patch.BackgroundPath)
			if err != nil {
				return ResolveReviewResponse{}, err
			}
			patch.BackgroundPath = &archived
		}
		payload.Metadata = &patch
	}
	targetTaskID := gameId
	if _, ok := s.c.MetaQueue.Get(targetTaskID); !ok {
		for _, t := range s.c.MetaQueue.Tasks() {
			if t.GameID == gameId {
				targetTaskID = t.ID
				break
			}
		}
	}
	task, err := s.c.MetaQueue.ResolveReview(ctx, targetTaskID, payload)
	if err != nil {
		return ResolveReviewResponse{}, err
	}
	s.c.emitMetadataSummary(s.c.MetaQueue.Summary(), &task)
	resp := ResolveReviewResponse{
		ID:     task.ID,
		Status: string(task.Status),
	}
	if g, gErr := repo.GetGame(ctx, gameId); gErr == nil {
		resp.Game = &g
	}
	return resp, nil
}

// SearchMetadataCandidates queries enabled basic-metadata providers in priority order.
func (s *MetadataService) SearchMetadataCandidates(gameId, keyword string) ([]domain.MetadataCandidate, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return nil, bErr
	}
	ctx := s.c.Context()
	game, err := repo.GetGame(ctx, gameId)
	if err != nil {
		return nil, err
	}
	prefs, err := repo.GetMachinePreferences(ctx)
	if err != nil {
		return nil, err
	}
	cands, diag, err := s.c.Metadata.SearchCandidatesWithDiagnostics(ctx, game, keyword, prefs.MetadataProviders)
	diag.GameID = gameId
	diag.Scope = "metadata"
	if !errors.Is(err, context.Canceled) {
		if code, ok := domain.ErrorCodeOf(err); !ok || code != domain.ErrCancelled {
			s.c.emitter.Emit("metadata:searchDiagnostics", diag)
		}
	}
	return cands, err
}

// ApplyMetadataPatch applies a metadata rebind or translation patch respecting manualFields and bgmScore.
func (s *MetadataService) ApplyMetadataPatch(req ApplyMetadataPatchRequest) (domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Game{}, bErr
	}
	ctx := s.c.Context()
	if req.Patch == nil {
		return domain.Game{}, domain.NewError(domain.ErrValidation, "patch 不能为空")
	}
	mode := domain.PatchModeMetadataRebind
	if req.Mode == "translate" {
		mode = domain.PatchModeMetadataRetranslate
	}
	var patch domain.GamePatch
	hydrated := false
	if req.Hydrate && mode == domain.PatchModeMetadataRebind &&
		strings.TrimSpace(req.Source) != "" &&
		strings.TrimSpace(req.SourceID) != "" &&
		s.c.Metadata != nil {
		existing, gErr := repo.GetGame(ctx, req.GameID)
		if gErr != nil {
			return domain.Game{}, gErr
		}
		prefs, pErr := repo.GetMachinePreferences(ctx)
		if pErr != nil {
			return domain.Game{}, pErr
		}
		cand := domain.MetadataCandidate{
			Source:     req.Source,
			ProviderID: metadata.ProviderIDForSource(req.Source),
			SourceID:   req.SourceID,
			Confidence: 1.0,
			Title:      req.Patch.Title,
		}
		fullPatch, hErr := s.c.Metadata.HydrateCandidate(ctx, existing, cand, prefs.MetadataProviders, false)
		if hErr != nil {
			return domain.Game{}, hErr
		}
		patch = fullPatch
		hydrated = true
	}
	if !hydrated {
		patch = pickedToPatch(*req.Patch, mode, req.Source, req.SourceID)
	}
	if mode == domain.PatchModeMetadataRebind {
		// Clear residual review candidates without overwriting fields already set by HydrateCandidate.
		if patch.MetadataReviewCandidates == nil {
			emptyReview := []domain.MetadataCandidate{}
			patch.MetadataReviewCandidates = &emptyReview
		}
		if patch.MetadataReviewQueuedAt == nil {
			emptyQueued := ""
			patch.MetadataReviewQueuedAt = &emptyQueued
		}
	}
	if patch.CoverPath != nil {
		archived, err := (&LibraryService{c: s.c}).archiveLocalImageIfPresent(*patch.CoverPath)
		if err != nil {
			return domain.Game{}, err
		}
		patch.CoverPath = &archived
	}
	if patch.BackgroundPath != nil {
		archived, err := (&LibraryService{c: s.c}).archiveLocalImageIfPresent(*patch.BackgroundPath)
		if err != nil {
			return domain.Game{}, err
		}
		patch.BackgroundPath = &archived
	}
	updated, err := repo.PatchGame(ctx, req.GameID, patch)
	if err != nil {
		return domain.Game{}, err
	}
	if mode == domain.PatchModeMetadataRebind && s.c.MetaQueue != nil {
		changed, sum, qErr := s.c.MetaQueue.MarkCompletedForGame(ctx, req.GameID)
		if qErr != nil {
			return updated, qErr
		}
		if changed > 0 {
			s.c.emitMetadataSummary(sum, nil)
		}
	}
	return updated, nil
}

// RetranslateDescription retranslates a game's original description without wiping bgmScore or manual fields.
func (s *MetadataService) RetranslateDescription(gameId string) (domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Game{}, bErr
	}
	ctx := s.c.Context()
	game, err := repo.GetGame(ctx, gameId)
	if err != nil {
		return domain.Game{}, err
	}
	prefs, err := repo.GetMachinePreferences(ctx)
	if err != nil {
		return domain.Game{}, err
	}
	patch, transOut, err := s.c.Metadata.RefreshTranslationWithOutcome(ctx, game, prefs.MetadataProviders)
	if err != nil {
		return domain.Game{}, err
	}
	if patch.TranslationStatus != nil && *patch.TranslationStatus == domain.TranslationEmpty {
		return domain.Game{}, domain.WrapError(domain.ErrValidation, "empty_description", "暂无可供翻译的作品简介，请先匹配资料或手动填写原文", "", nil)
	}
	updated, err := repo.PatchGame(ctx, gameId, patch)
	if err != nil {
		return domain.Game{}, err
	}
	if updated.TranslationStatus == domain.TranslationFailed {
		msg := "简介翻译失败：翻译服务请求失败或超时，原有译文已保留，请检查网络/代理或 AI 翻译配置后重试"
		if reason := strings.TrimSpace(transOut.ErrMessage); reason != "" {
			msg = fmt.Sprintf("简介翻译失败：%s（原有译文已保留）", reason)
		}
		return updated, domain.WrapError(domain.ErrNetwork, "translation_failed", msg, "", nil)
	}
	return updated, nil
}

// LookupBangumiRating refreshes Bangumi score/rank if Bangumi rating capability is enabled.
func (s *MetadataService) LookupBangumiRating(gameId string) (domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Game{}, bErr
	}
	ctx := s.c.Context()
	game, err := repo.GetGame(ctx, gameId)
	if err != nil {
		return domain.Game{}, err
	}
	prefs, err := repo.GetMachinePreferences(ctx)
	if err != nil {
		return domain.Game{}, err
	}
	if !domain.CanProviderServe(prefs.MetadataProviders, "bangumi", domain.CapabilityRating) {
		return domain.Game{}, domain.NewError(domain.ErrValidation, "Bangumi 评分来源已关闭")
	}
	patch, out := s.c.Metadata.Bangumi.LookupRating(ctx, game, prefs.MetadataProviders, time.Now())
	if out.Status == domain.NetStatusCancelled {
		return domain.Game{}, domain.WrapError(domain.ErrCancelled, "cancelled", "Bangumi 评分查询已取消", "", out.Err)
	}
	updated, err := repo.PatchGame(ctx, gameId, patch)
	if err != nil {
		return domain.Game{}, err
	}
	if !out.OK() && out.Status != domain.NetStatusNoMatch {
		if out.Status == domain.NetStatusRateLimited || out.HTTPStatus == 429 {
			return updated, domain.WrapError(domain.ErrRateLimited, "rate_limited", "Bangumi 评分刷新失败：请求过于频繁（HTTP 429 限流），已进入退避并保留原有评分", "", out.Err)
		}
		return updated, domain.WrapError(domain.ErrNetwork, "network_error", "Bangumi 评分刷新失败：网络请求失败或超时，原有评分已保留，请检查网络/代理后重试", "", out.Err)
	}
	return updated, nil
}

// OpenBangumi resolves/opens the Bangumi subject page for gameId.
func (s *MetadataService) OpenBangumi(gameId string) (OpenBangumiResult, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return OpenBangumiResult{}, bErr
	}
	ctx := s.c.Context()
	game, err := repo.GetGame(ctx, gameId)
	if err != nil {
		return OpenBangumiResult{}, err
	}
	lookupErrMsg := ""
	if game.BgmID == nil || *game.BgmID <= 0 {
		prefs, pErr := repo.GetMachinePreferences(ctx)
		if pErr != nil {
			return OpenBangumiResult{}, pErr
		}
		if domain.CanProviderServe(prefs.MetadataProviders, "bangumi", domain.CapabilityRating) {
			patch, out := s.c.Metadata.Bangumi.LookupRating(ctx, game, prefs.MetadataProviders, time.Now())
			if out.Status == domain.NetStatusCancelled {
				return OpenBangumiResult{}, domain.WrapError(domain.ErrCancelled, "cancelled", "Bangumi 条目查询已取消", "", out.Err)
			}
			updated, uErr := repo.PatchGame(ctx, gameId, patch)
			if uErr != nil {
				return OpenBangumiResult{}, uErr
			}
			game = updated
			if !out.OK() && out.Status != domain.NetStatusNoMatch {
				if out.Status == domain.NetStatusRateLimited || out.HTTPStatus == 429 {
					return OpenBangumiResult{Game: game, URL: "https://bgm.tv", Matched: false, Error: "请求过于频繁（HTTP 429 限流）"}, domain.WrapError(domain.ErrRateLimited, "rate_limited", "Bangumi 条目查询失败：请求过于频繁（HTTP 429 限流），请稍后重试", "", out.Err)
				}
				if out.Status == domain.NetStatusParseError {
					return OpenBangumiResult{Game: game, URL: "https://bgm.tv", Matched: false, Error: "响应解析失败"}, domain.WrapError(domain.ErrParseError, "parse_error", "Bangumi 条目查询失败：响应数据解析失败", "", out.Err)
				}
				return OpenBangumiResult{Game: game, URL: "https://bgm.tv", Matched: false, Error: "网络请求失败或超时"}, domain.WrapError(domain.ErrNetwork, "network_error", "Bangumi 条目查询失败：网络请求失败或超时，请检查网络/代理后重试", "", out.Err)
			}
			if out.Status == domain.NetStatusNoMatch {
				lookupErrMsg = "未找到对应的 Bangumi 条目"
			}
		} else {
			lookupErrMsg = "Bangumi 评分来源已关闭，无法自动匹配条目"
		}
	}
	matched := game.BgmID != nil && *game.BgmID > 0
	url := "https://bgm.tv"
	if matched {
		url = fmt.Sprintf("https://bgm.tv/subject/%d", *game.BgmID)
	}
	if wCtx := s.c.wailsContext(); wCtx != nil {
		wailsruntime.BrowserOpenURL(wCtx, url)
	}
	return OpenBangumiResult{Game: game, URL: url, Matched: matched, Error: lookupErrMsg}, nil
}

// RescanLocalMetadata refreshes local folder/executable metadata using PatchModeMetadataRebind.
func (s *MetadataService) RescanLocalMetadata(gameId string) (domain.Game, error) {
	repo, bErr := s.c.requireRepo()
	if bErr != nil {
		return domain.Game{}, bErr
	}
	ctx := s.c.Context()
	game, err := repo.GetGame(ctx, gameId)
	if err != nil {
		return domain.Game{}, err
	}
	baseTitle := strings.TrimSuffix(filepath.Base(game.ExecutablePath), filepath.Ext(game.ExecutablePath))
	if baseTitle == "" && game.InstallPath != "" {
		baseTitle = filepath.Base(game.InstallPath)
	}
	patch := domain.GamePatch{Mode: domain.PatchModeMetadataRebind}
	if baseTitle != "" && game.Title == "" {
		patch.Title = &baseTitle
	}
	if game.ExecutablePath != "" {
		meta := (&ImportService{c: s.c}).buildPickedLaunchFile(game.ExecutablePath)
		if meta.LaunchIconDataUrl != "" {
			patch.LaunchIconDataUrl = &meta.LaunchIconDataUrl
		}
	}
	return repo.PatchGame(ctx, gameId, patch)
}
