package metadata

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
)

// QueueProcessor processes a single game and returns a BulkMetadataEnrichmentResult.
type QueueProcessor func(ctx context.Context, game domain.Game) (domain.BulkMetadataEnrichmentResult, error)

// QueueProgress reports queue summary counts alongside the updated task (if any).
type QueueProgress struct {
	Summary domain.MetadataQueueSummary `json:"summary"`
	Task    *domain.MetadataQueueTask   `json:"task,omitempty"`
}

// QueueRunResult summarizes a completed or cancelled queue execution pass.
type QueueRunResult struct {
	Summary   domain.MetadataQueueSummary `json:"summary"`
	Tasks     []domain.MetadataQueueTask  `json:"tasks"`
	Cancelled bool                        `json:"cancelled"`
}

// QueueOptions configures queue concurrency and clock injection.
type QueueOptions struct {
	Concurrency int
	Now         func() time.Time
}

// Queue is a resumable, persistent background metadata enrichment engine.
type Queue struct {
	store       QueueStore
	processor   QueueProcessor
	concurrency int
	now         func() time.Time

	mu        sync.Mutex
	tasks     []domain.MetadataQueueTask
	cancelled bool
	running   bool
	runDone   chan struct{}
	lastRun   QueueRunResult
	lastErr   error
}

// NewQueue loads persisted tasks from store, recovers any interrupted
// "processing" tasks back to "pending", and returns a ready Queue.
func NewQueue(ctx context.Context, store QueueStore, processor QueueProcessor, opts QueueOptions) (*Queue, error) {
	if store == nil {
		return nil, domain.NewError(domain.ErrValidation, "QueueStore is required")
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = 2
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	loaded, cancelled, err := store.LoadQueue(ctx)
	if err != nil {
		return nil, err
	}

	q := &Queue{
		store:       store,
		processor:   processor,
		concurrency: concurrency,
		now:         nowFn,
		cancelled:   cancelled,
	}

	seen := make(map[string]struct{}, len(loaded))
	for _, t := range loaded {
		if t.ID == "" {
			t.ID = t.GameID
		}
		if t.ID == "" {
			continue
		}
		if _, dup := seen[t.ID]; dup {
			continue
		}
		seen[t.ID] = struct{}{}
		if t.Status == domain.QueueStatusProcessing {
			t.Status = domain.QueueStatusPending
			t.RecoveredAt = q.now().UTC().Format(time.RFC3339Nano)
			t.UpdatedAt = t.RecoveredAt
			if err := store.SaveTask(ctx, t); err != nil {
				return nil, err
			}
		}
		q.tasks = append(q.tasks, t)
	}
	return q, nil
}

// Run processes all pending tasks concurrently up to configured concurrency.
func (q *Queue) Run(ctx context.Context, onProgress func(QueueProgress)) (QueueRunResult, error) {
	if q.processor == nil {
		return QueueRunResult{}, domain.NewError(domain.ErrValidation, "metadata queue processor is required")
	}

	var runErr error
	var errMu sync.Mutex
	recordRunErr := func(err error) {
		if err == nil {
			return
		}
		errMu.Lock()
		if runErr == nil {
			runErr = err
		}
		errMu.Unlock()
	}

	q.mu.Lock()
	for q.running {
		done := q.runDone
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return QueueRunResult{}, ctx.Err()
		case <-done:
		}
		q.mu.Lock()
		// Workers can exhaust their snapshot before a concurrent enqueue releases
		// this waiter. A pending, non-cancelled task needs a new draining pass.
		if !q.running && (q.cancelled || domain.SummarizeMetadataTasks(q.tasks).Pending == 0) {
			res, err := q.lastRun, q.lastErr
			q.mu.Unlock()
			return res, err
		}
	}
	if err := q.store.SetQueueCancelled(ctx, false); err != nil {
		q.mu.Unlock()
		return QueueRunResult{}, err
	}
	q.running = true
	q.runDone = make(chan struct{})
	q.cancelled = false
	q.mu.Unlock()

	defer func() {
		q.mu.Lock()
		q.running = false
		close(q.runDone)
		q.mu.Unlock()
	}()

	emit := func(task *domain.MetadataQueueTask) {
		if onProgress == nil {
			return
		}
		q.mu.Lock()
		summary := domain.SummarizeMetadataTasks(q.tasks)
		summary.Cancelled = q.cancelled
		var cp *domain.MetadataQueueTask
		if task != nil {
			t := *task
			cp = &t
		}
		q.mu.Unlock()
		onProgress(QueueProgress{Summary: summary, Task: cp})
	}

	var wg sync.WaitGroup
	for w := 0; w < q.concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				task, ok, err := q.claimNext(ctx)
				if err != nil {
					recordRunErr(err)
					return
				}
				if !ok {
					return
				}
				emit(&task)
				updated, err := q.processOne(ctx, task)
				if err != nil {
					recordRunErr(err)
				}
				emit(&updated)
			}
		}()
	}
	wg.Wait()

	q.mu.Lock()
	res := QueueRunResult{
		Summary:   domain.SummarizeMetadataTasks(q.tasks),
		Tasks:     append([]domain.MetadataQueueTask(nil), q.tasks...),
		Cancelled: q.cancelled,
	}
	res.Summary.Cancelled = q.cancelled
	q.lastRun = res
	q.lastErr = runErr
	q.mu.Unlock()
	return res, runErr
}

func (q *Queue) claimNext(ctx context.Context) (domain.MetadataQueueTask, bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.cancelled || ctx.Err() != nil {
		return domain.MetadataQueueTask{}, false, nil
	}
	for i := range q.tasks {
		if q.tasks[i].Status == domain.QueueStatusPending {
			prev := q.tasks[i]
			q.tasks[i].Status = domain.QueueStatusProcessing
			q.tasks[i].Error = nil
			q.tasks[i].UpdatedAt = q.now().UTC().Format(time.RFC3339Nano)
			if err := q.store.SaveTask(ctx, q.tasks[i]); err != nil {
				q.tasks[i] = prev
				return domain.MetadataQueueTask{}, false, err
			}
			return q.tasks[i], true, nil
		}
	}
	return domain.MetadataQueueTask{}, false, nil
}

func (q *Queue) processOne(ctx context.Context, task domain.MetadataQueueTask) (domain.MetadataQueueTask, error) {
	game, err := q.store.GetGame(ctx, task.GameID)
	if err != nil {
		return q.markFailure(ctx, task.ID, err)
	}

	res, err := q.processor(ctx, game)
	if err != nil {
		return q.markFailure(ctx, task.ID, err)
	}

	var nextStatus domain.MetadataQueueStatus
	switch res.Kind {
	case "apply":
		if res.Metadata != nil {
			patch := *res.Metadata
			if patch.Mode == "" {
				patch.Mode = domain.PatchModeMetadataRebind
			}
			if _, err := q.store.PatchGame(ctx, game.ID, patch); err != nil {
				return q.markFailure(ctx, task.ID, err)
			}
		}
		nextStatus = domain.QueueStatusAutoCompleted
	case "review":
		queuedAt := q.now().UTC().Format(time.RFC3339Nano)
		cands := append([]domain.MetadataCandidate(nil), res.Candidates...)
		if _, err := q.store.PatchGame(ctx, game.ID, domain.GamePatch{
			Mode:                     domain.PatchModeSystem,
			MetadataReviewCandidates: &cands,
			MetadataReviewQueuedAt:   &queuedAt,
		}); err != nil {
			return q.markFailure(ctx, task.ID, err)
		}
		nextStatus = domain.QueueStatusReview
	case "unmatched":
		if len(game.MetadataReviewCandidates) > 0 || game.MetadataReviewQueuedAt != "" {
			emptyReview := []domain.MetadataCandidate{}
			emptyQueued := ""
			if _, err := q.store.PatchGame(ctx, game.ID, domain.GamePatch{
				Mode:                     domain.PatchModeSystem,
				MetadataReviewCandidates: &emptyReview,
				MetadataReviewQueuedAt:   &emptyQueued,
			}); err != nil {
				return q.markFailure(ctx, task.ID, err)
			}
		}
		nextStatus = domain.QueueStatusUnmatched
	default:
		return q.markFailure(ctx, task.ID, fmt.Errorf("invalid result: unsupported metadata result kind %q", res.Kind))
	}

	return q.markResult(ctx, task.ID, nextStatus, res)
}

func (q *Queue) markResult(ctx context.Context, taskID string, status domain.MetadataQueueStatus, res domain.BulkMetadataEnrichmentResult) (domain.MetadataQueueTask, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i := range q.tasks {
		if q.tasks[i].ID == taskID {
			q.tasks[i].Status = status
			cp := res
			q.tasks[i].Result = &cp
			q.tasks[i].Error = nil
			q.tasks[i].UpdatedAt = q.now().UTC().Format(time.RFC3339Nano)
			err := q.store.SaveTask(ctx, q.tasks[i])
			return q.tasks[i], err
		}
	}
	return domain.MetadataQueueTask{}, nil
}

func (q *Queue) markFailure(ctx context.Context, taskID string, err error) (domain.MetadataQueueTask, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	code, msg := humanizeQueueError(err)
	for i := range q.tasks {
		if q.tasks[i].ID == taskID {
			q.tasks[i].Status = domain.QueueStatusFailed
			q.tasks[i].Result = nil
			q.tasks[i].Error = &domain.MetadataQueueError{
				Message: msg,
				Code:    code,
			}
			q.tasks[i].UpdatedAt = q.now().UTC().Format(time.RFC3339Nano)
			saveErr := q.store.SaveTask(ctx, q.tasks[i])
			return q.tasks[i], saveErr
		}
	}
	return domain.MetadataQueueTask{}, nil
}

// DismissTask dismisses unmatched/failed terminal tasks (when taskOrGameID is empty)
// or a single matching task by task.ID or task.GameID (returning ErrNotFound when absent).
// Dismissed tasks are persisted as auto-completed with result.kind="dismiss".
func (q *Queue) DismissTask(ctx context.Context, taskOrGameID string) (domain.MetadataQueueSummary, error) {
	target := strings.TrimSpace(taskOrGameID)
	ts := q.now().UTC().Format(time.RFC3339Nano)

	q.mu.Lock()
	var reviewGames []string
	if target == "" {
		for i := range q.tasks {
			t := &q.tasks[i]
			if t.Status != domain.QueueStatusUnmatched && t.Status != domain.QueueStatusFailed {
				continue
			}
			prev := *t
			t.Status = domain.QueueStatusAutoCompleted
			t.Result = &domain.BulkMetadataEnrichmentResult{Kind: "dismiss"}
			t.Error = nil
			t.UpdatedAt = ts
			if err := q.store.SaveTask(ctx, *t); err != nil {
				*t = prev
				sum := domain.SummarizeMetadataTasks(q.tasks)
				sum.Cancelled = q.cancelled
				q.mu.Unlock()
				return sum, err
			}
		}
		sum := domain.SummarizeMetadataTasks(q.tasks)
		sum.Cancelled = q.cancelled
		q.mu.Unlock()
		return sum, nil
	}

	var matchedIdxs []int
	for i := range q.tasks {
		if q.tasks[i].ID == target || q.tasks[i].GameID == target {
			matchedIdxs = append(matchedIdxs, i)
			if q.tasks[i].Status == domain.QueueStatusReview && q.tasks[i].GameID != "" {
				reviewGames = append(reviewGames, q.tasks[i].GameID)
			}
		}
	}
	if len(matchedIdxs) == 0 {
		sum := domain.SummarizeMetadataTasks(q.tasks)
		sum.Cancelled = q.cancelled
		q.mu.Unlock()
		return sum, domain.NewError(domain.ErrNotFound, "metadata queue task not found: "+target)
	}
	for _, idx := range matchedIdxs {
		st := q.tasks[idx].Status
		if st == domain.QueueStatusPending || st == domain.QueueStatusProcessing {
			sum := domain.SummarizeMetadataTasks(q.tasks)
			sum.Cancelled = q.cancelled
			q.mu.Unlock()
			return sum, domain.NewError(domain.ErrValidation, "cannot dismiss active pending or processing metadata task")
		}
	}
	q.mu.Unlock()

	for _, gid := range reviewGames {
		emptyReview := []domain.MetadataCandidate{}
		emptyQueued := ""
		if _, err := q.store.PatchGame(ctx, gid, domain.GamePatch{
			Mode:                     domain.PatchModeSystem,
			MetadataReviewCandidates: &emptyReview,
			MetadataReviewQueuedAt:   &emptyQueued,
		}); err != nil {
			return q.Summary(), err
		}
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	for _, idx := range matchedIdxs {
		t := &q.tasks[idx]
		if t.Status != domain.QueueStatusUnmatched && t.Status != domain.QueueStatusFailed && t.Status != domain.QueueStatusReview {
			continue
		}
		prev := *t
		t.Status = domain.QueueStatusAutoCompleted
		t.Result = &domain.BulkMetadataEnrichmentResult{Kind: "dismiss"}
		t.Error = nil
		t.UpdatedAt = ts
		if err := q.store.SaveTask(ctx, *t); err != nil {
			*t = prev
			sum := domain.SummarizeMetadataTasks(q.tasks)
			sum.Cancelled = q.cancelled
			return sum, err
		}
	}
	sum := domain.SummarizeMetadataTasks(q.tasks)
	sum.Cancelled = q.cancelled
	return sum, nil
}

// MarkCompletedForGame marks any residual unmatched/failed/review tasks for gameID
// as auto-completed after a manual metadata binding succeeds.
func (q *Queue) MarkCompletedForGame(ctx context.Context, gameID string) (int, domain.MetadataQueueSummary, error) {
	gid := strings.TrimSpace(gameID)
	if gid == "" {
		return 0, q.Summary(), nil
	}
	ts := q.now().UTC().Format(time.RFC3339Nano)
	q.mu.Lock()
	defer q.mu.Unlock()
	changed := 0
	for i := range q.tasks {
		t := &q.tasks[i]
		if t.GameID != gid {
			continue
		}
		if t.Status != domain.QueueStatusUnmatched && t.Status != domain.QueueStatusFailed && t.Status != domain.QueueStatusReview {
			continue
		}
		prev := *t
		t.Status = domain.QueueStatusAutoCompleted
		t.Result = &domain.BulkMetadataEnrichmentResult{Kind: "apply"}
		t.Error = nil
		t.UpdatedAt = ts
		if err := q.store.SaveTask(ctx, *t); err != nil {
			*t = prev
			sum := domain.SummarizeMetadataTasks(q.tasks)
			sum.Cancelled = q.cancelled
			return changed, sum, err
		}
		changed++
	}
	sum := domain.SummarizeMetadataTasks(q.tasks)
	sum.Cancelled = q.cancelled
	return changed, sum, nil
}

func humanizeQueueError(err error) (code, msg string) {
	if err == nil {
		return "", "资料刮削失败，请稍后重试"
	}
	var de *domain.DomainError
	if errors.As(err, &de) && de != nil {
		code = string(de.Code)
		if strings.TrimSpace(de.Message) != "" {
			return code, strings.TrimSpace(de.Message)
		}
		return code, de.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return string(domain.ErrNetwork), "请求超时，请检查网络或代理后重试"
	}
	if errors.Is(err, context.Canceled) {
		return string(domain.ErrCancelled), "已取消"
	}
	raw := strings.TrimSpace(err.Error())
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
		return string(domain.ErrNetwork), "网络请求超时，请检查网络或代理后重试"
	case strings.Contains(lower, "429") || strings.Contains(lower, "rate limit"):
		return string(domain.ErrRateLimited), "资料源请求过于频繁（限流），请稍后重试"
	case strings.Contains(lower, "dial tcp") || strings.Contains(lower, "connection refused") || strings.Contains(lower, "no such host") || strings.Contains(lower, "tls"):
		return string(domain.ErrNetwork), "网络连接失败或代理不可达，请检查网络设置后重试"
	default:
		return "", raw
	}
}
