package iso

import (
	"errors"
	"strings"
	"sync"
	"time"

	"gal-launcher-v2/internal/domain"
)

// DefaultRetryDelay matches legacy iso-release-retry.cjs (15s).
const DefaultRetryDelay = 15 * time.Second

// ReleaseFunc attempts to release an ISO lease, returning (released, error).
type ReleaseFunc func(leaseID string) (bool, error)

// TimerHandle represents a scheduled retry callback that can be cancelled.
type TimerHandle interface {
	Stop() bool
}

// AfterFunc abstracts timer scheduling for deterministic retry tests.
type AfterFunc func(d time.Duration, fn func()) TimerHandle

type realTimerHandle struct{ t *time.Timer }

func (h realTimerHandle) Stop() bool { return h.t.Stop() }

func defaultAfterFunc(d time.Duration, fn func()) TimerHandle {
	return realTimerHandle{t: time.AfterFunc(d, fn)}
}

type retryEntry struct {
	timer        TimerHandle
	timerPending bool
	inFlight     bool
	lastError    string
}

// ReleaseRetryManager serializes dismount attempts per lease and schedules a single
// bounded retry timer whenever Windows reports a busy volume.
type ReleaseRetryManager struct {
	releaseFn  ReleaseFunc
	afterFn    AfterFunc
	retryDelay time.Duration

	mu       sync.Mutex
	pending  map[string]*retryEntry
	disposed bool
	onNotify func(leaseID string, res domain.ISOReleaseResult)
}

// NewReleaseRetryManager constructs a retry scheduler around releaseFn.
func NewReleaseRetryManager(releaseFn ReleaseFunc, retryDelay time.Duration, afterFn AfterFunc, onNotify func(string, domain.ISOReleaseResult)) *ReleaseRetryManager {
	if retryDelay <= 0 {
		retryDelay = DefaultRetryDelay
	}
	if afterFn == nil {
		afterFn = defaultAfterFunc
	}
	return &ReleaseRetryManager{
		releaseFn:  releaseFn,
		afterFn:    afterFn,
		retryDelay: retryDelay,
		pending:    make(map[string]*retryEntry),
		onNotify:   onNotify,
	}
}

// Release attempts to release leaseID immediately, or returns the active retry state if
// a retry timer is already queued.
func (r *ReleaseRetryManager) Release(leaseID string) domain.ISOReleaseResult {
	id := strings.TrimSpace(leaseID)
	if id == "" {
		return domain.ISOReleaseResult{Released: false}
	}

	r.mu.Lock()
	if r.disposed {
		r.mu.Unlock()
		return domain.ISOReleaseResult{Released: false}
	}
	entry, exists := r.pending[id]
	if exists && (entry.timerPending || entry.inFlight) {
		res := domain.ISOReleaseResult{
			Released:       false,
			RetryScheduled: entry.timerPending,
			Error:          entry.lastError,
		}
		r.mu.Unlock()
		return res
	}
	if !exists {
		entry = &retryEntry{}
		r.pending[id] = entry
	}
	entry.inFlight = true
	r.mu.Unlock()

	return r.attempt(id, entry)
}

func (r *ReleaseRetryManager) attempt(id string, entry *retryEntry) domain.ISOReleaseResult {
	released, err := r.callRelease(id)

	r.mu.Lock()
	defer r.mu.Unlock()
	entry.inFlight = false
	if r.disposed || r.pending[id] != entry {
		return domain.ISOReleaseResult{Released: false}
	}
	if err == nil {
		if entry.timer != nil {
			entry.timer.Stop()
		}
		entry.timer = nil
		entry.timerPending = false
		delete(r.pending, id)
		return domain.ISOReleaseResult{Released: released}
	}

	entry.lastError = err.Error()
	if !entry.timerPending {
		entry.timerPending = true
		entry.timer = r.afterFn(r.retryDelay, func() {
			r.onTimerFired(id, entry)
		})
	}
	return domain.ISOReleaseResult{
		Released:       false,
		RetryScheduled: entry.timerPending,
		Error:          entry.lastError,
	}
}

func (r *ReleaseRetryManager) onTimerFired(id string, entry *retryEntry) {
	r.mu.Lock()
	if r.disposed || r.pending[id] != entry {
		r.mu.Unlock()
		return
	}
	entry.timerPending = false
	entry.timer = nil
	if entry.inFlight {
		r.mu.Unlock()
		return
	}
	entry.inFlight = true
	r.mu.Unlock()

	res := r.attempt(id, entry)
	if r.onNotify != nil && (res.Released || res.Error != "") {
		r.onNotify(id, res)
	}
}

func (r *ReleaseRetryManager) callRelease(id string) (bool, error) {
	if r.releaseFn == nil {
		return false, errors.New("release implementation is nil")
	}
	return r.releaseFn(id)
}

// PendingLeaseIDs returns lease IDs currently awaiting retry.
func (r *ReleaseRetryManager) PendingLeaseIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.pending))
	for id := range r.pending {
		out = append(out, id)
	}
	return out
}

// Dispose stops all pending retry timers and prevents further attempts.
func (r *ReleaseRetryManager) Dispose() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.disposed {
		return
	}
	r.disposed = true
	for _, entry := range r.pending {
		if entry.timer != nil {
			entry.timer.Stop()
		}
		entry.timer = nil
		entry.timerPending = false
	}
	clear(r.pending)
}
