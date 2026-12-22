package metadata

import (
	"context"
	"time"

	"gal-launcher-v2/internal/domain"
)

// Enqueue adds new game IDs to the queue and resets previously finished/terminal tasks
// (unmatched, failed, auto-completed, review) back to pending, skipping only active
// pending or processing tasks.
func (q *Queue) Enqueue(ctx context.Context, gameIDs []string) ([]domain.MetadataQueueTask, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	idxByID := make(map[string]int, len(q.tasks))
	for i, t := range q.tasks {
		idxByID[t.ID] = i
	}

	var added []domain.MetadataQueueTask
	ts := q.now().UTC().Format(time.RFC3339Nano)
	for _, gid := range gameIDs {
		if gid == "" {
			continue
		}
		if idx, exists := idxByID[gid]; exists {
			t := &q.tasks[idx]
			if t.Status == domain.QueueStatusPending || t.Status == domain.QueueStatusProcessing {
				continue
			}
			prev := *t
			t.Status = domain.QueueStatusPending
			t.Result = nil
			t.Error = nil
			t.RecoveredAt = ""
			t.UpdatedAt = ts
			if err := q.store.SaveTask(ctx, *t); err != nil {
				*t = prev
				return nil, err
			}
			added = append(added, *t)
			continue
		}
		task := domain.MetadataQueueTask{
			ID:        gid,
			GameID:    gid,
			Status:    domain.QueueStatusPending,
			CreatedAt: ts,
			UpdatedAt: ts,
		}
		if err := q.store.SaveTask(ctx, task); err != nil {
			return nil, err
		}
		q.tasks = append(q.tasks, task)
		idxByID[gid] = len(q.tasks) - 1
		added = append(added, task)
	}
	return added, nil
}

// Summary returns disjoint aggregate counts across all queue tasks.
func (q *Queue) Summary() domain.MetadataQueueSummary {
	q.mu.Lock()
	defer q.mu.Unlock()
	s := domain.SummarizeMetadataTasks(q.tasks)
	s.Cancelled = q.cancelled
	return s
}

// Tasks returns a snapshot copy of all tasks in the queue.
func (q *Queue) Tasks() []domain.MetadataQueueTask {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]domain.MetadataQueueTask, len(q.tasks))
	copy(out, q.tasks)
	return out
}

// Get returns a single task by ID if present.
func (q *Queue) Get(taskID string) (domain.MetadataQueueTask, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, t := range q.tasks {
		if t.ID == taskID {
			return t, true
		}
	}
	return domain.MetadataQueueTask{}, false
}

// Cancel marks the queue cancelled so no new pending tasks are claimed while
// retaining remaining pending items for future runs.
func (q *Queue) Cancel(ctx context.Context) (domain.MetadataQueueSummary, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.cancelled {
		if err := q.store.SetQueueCancelled(ctx, true); err != nil {
			return domain.MetadataQueueSummary{}, err
		}
		q.cancelled = true
	}
	s := domain.SummarizeMetadataTasks(q.tasks)
	s.Cancelled = true
	return s, nil
}

// Resume clears the cancelled flag so pending tasks can run again.
func (q *Queue) Resume(ctx context.Context) (domain.MetadataQueueSummary, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.cancelled {
		if err := q.store.SetQueueCancelled(ctx, false); err != nil {
			return domain.MetadataQueueSummary{}, err
		}
		q.cancelled = false
	}
	s := domain.SummarizeMetadataTasks(q.tasks)
	s.Cancelled = false
	return s, nil
}

// RetryFailed resets failed tasks (or only specified taskIDs) back to pending.
func (q *Queue) RetryFailed(ctx context.Context, taskIDs []string) ([]string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	var allowed map[string]struct{}
	if len(taskIDs) > 0 {
		allowed = make(map[string]struct{}, len(taskIDs))
		for _, id := range taskIDs {
			allowed[id] = struct{}{}
		}
	}

	var retried []string
	ts := q.now().UTC().Format(time.RFC3339Nano)
	for i := range q.tasks {
		t := &q.tasks[i]
		if t.Status != domain.QueueStatusFailed {
			continue
		}
		if allowed != nil {
			if _, ok := allowed[t.ID]; !ok {
				continue
			}
		}
		t.Status = domain.QueueStatusPending
		t.Error = nil
		t.Result = nil
		t.UpdatedAt = ts
		if err := q.store.SaveTask(ctx, *t); err != nil {
			return retried, err
		}
		retried = append(retried, t.ID)
	}
	return retried, nil
}

// ResolveReview resolves a task in "review" status as "apply", "unmatched", or "dismiss".
func (q *Queue) ResolveReview(
	ctx context.Context,
	taskID string,
	result domain.BulkMetadataEnrichmentResult,
) (domain.MetadataQueueTask, error) {
	if result.Kind != "apply" && result.Kind != "unmatched" && result.Kind != "dismiss" {
		return domain.MetadataQueueTask{}, domain.NewError(domain.ErrValidation, "review must be resolved as apply, unmatched, or dismiss")
	}

	q.mu.Lock()
	idx := -1
	for i := range q.tasks {
		if q.tasks[i].ID == taskID {
			idx = i
			break
		}
	}
	if idx < 0 {
		q.mu.Unlock()
		return domain.MetadataQueueTask{}, domain.NewError(domain.ErrValidation, "metadata queue item is not in review")
	}
	if q.tasks[idx].Status != domain.QueueStatusReview {
		if result.Kind == "dismiss" && q.tasks[idx].Status == domain.QueueStatusAutoCompleted {
			taskCopy := q.tasks[idx]
			q.mu.Unlock()
			return taskCopy, nil
		}
		q.mu.Unlock()
		return domain.MetadataQueueTask{}, domain.NewError(domain.ErrValidation, "metadata queue item is not in review")
	}
	gameID := q.tasks[idx].GameID
	q.mu.Unlock()

	if result.Kind == "apply" && result.Metadata != nil {
		patch := *result.Metadata
		if patch.Mode == "" {
			patch.Mode = domain.PatchModeMetadataRebind
		}
		if _, err := q.store.PatchGame(ctx, gameID, patch); err != nil {
			return domain.MetadataQueueTask{}, err
		}
	} else if result.Kind == "unmatched" || result.Kind == "dismiss" {
		emptyReview := []domain.MetadataCandidate{}
		emptyQueued := ""
		_, err := q.store.PatchGame(ctx, gameID, domain.GamePatch{
			Mode:                     domain.PatchModeSystem,
			MetadataReviewCandidates: &emptyReview,
			MetadataReviewQueuedAt:   &emptyQueued,
		})
		if err != nil {
			return domain.MetadataQueueTask{}, err
		}
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	t := &q.tasks[idx]
	if result.Kind == "apply" || result.Kind == "dismiss" {
		t.Status = domain.QueueStatusAutoCompleted
	} else {
		t.Status = domain.QueueStatusUnmatched
	}
	cp := result
	t.Result = &cp
	t.Error = nil
	t.UpdatedAt = q.now().UTC().Format(time.RFC3339Nano)
	if err := q.store.SaveTask(ctx, *t); err != nil {
		return domain.MetadataQueueTask{}, err
	}
	return *t, nil
}
