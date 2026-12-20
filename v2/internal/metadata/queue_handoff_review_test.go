package metadata

import (
	"context"
	"gal-launcher-v2/internal/domain"
	"testing"
	"testing/synctest"
)

func TestReviewQueueLateEnqueueHandoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		q, err := NewQueue(ctx, NewMemoryQueueStore(domain.Game{ID: "late", Title: "Late"}), func(context.Context, domain.Game) (domain.BulkMetadataEnrichmentResult, error) {
			return domain.BulkMetadataEnrichmentResult{Kind: "unmatched"}, nil
		}, QueueOptions{Concurrency: 1})
		if err != nil {
			t.Fatal(err)
		}
		// Previous runner has already exhausted its workers but not yet released its slot.
		q.running = true
		q.runDone = make(chan struct{})
		if _, err = q.Enqueue(ctx, []string{"late"}); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, e := q.Run(ctx, nil); done <- e }()
		synctest.Wait()
		q.mu.Lock()
		q.running = false
		close(q.runDone)
		q.mu.Unlock()
		if e := <-done; e != nil {
			t.Fatal(e)
		}
		task, _ := q.Get("late")
		if task.Status != domain.QueueStatusUnmatched {
			t.Fatalf("late enqueue not drained: %s", task.Status)
		}
	})
}
