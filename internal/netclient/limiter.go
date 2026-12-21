package netclient

import (
	"context"
	"net/url"
	"strings"
	"sync"
)

type hostQueue struct {
	running int
	pending []chan struct{}
}

// DomainLimiter bounds concurrent in-flight requests per origin (scheme + host).
type DomainLimiter struct {
	mu     sync.Mutex
	queues map[string]*hostQueue
}

// NewDomainLimiter creates an initialized per-host concurrency limiter.
func NewDomainLimiter() *DomainLimiter {
	return &DomainLimiter{
		queues: make(map[string]*hostQueue),
	}
}

func originKey(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), nil
}

// Acquire blocks until a concurrency slot for rawURL's origin is available or ctx
// is cancelled. The caller must invoke the returned release function exactly once.
func (l *DomainLimiter) Acquire(ctx context.Context, rawURL string, maxConcurrent int) (func(), error) {
	if l == nil {
		return func() {}, nil
	}
	if maxConcurrent <= 0 {
		maxConcurrent = 1
	}
	key, err := originKey(rawURL)
	if err != nil {
		return nil, err
	}

	l.mu.Lock()
	q, ok := l.queues[key]
	if !ok {
		q = &hostQueue{}
		l.queues[key] = q
	}
	if q.running < maxConcurrent {
		q.running++
		l.mu.Unlock()
		return func() { l.release(key) }, nil
	}

	ch := make(chan struct{})
	q.pending = append(q.pending, ch)
	l.mu.Unlock()

	select {
	case <-ch:
		return func() { l.release(key) }, nil
	case <-ctx.Done():
		l.mu.Lock()
		removed := false
		for i, waiter := range q.pending {
			if waiter == ch {
				q.pending = append(q.pending[:i], q.pending[i+1:]...)
				removed = true
				break
			}
		}
		l.mu.Unlock()
		if !removed {
			// Slot was already transferred to us concurrently before ctx.Done won select.
			select {
			case <-ch:
				l.release(key)
			default:
			}
		}
		return nil, ctx.Err()
	}
}

func (l *DomainLimiter) release(key string) {
	l.mu.Lock()
	q, ok := l.queues[key]
	if !ok {
		l.mu.Unlock()
		return
	}
	if len(q.pending) > 0 {
		next := q.pending[0]
		q.pending = q.pending[1:]
		//running stays unchanged because the slot transfers directly to next.
		l.mu.Unlock()
		close(next)
		return
	}
	if q.running > 0 {
		q.running--
	}
	if q.running == 0 {
		delete(l.queues, key)
	}
	l.mu.Unlock()
}

// Do runs fn while holding a per-origin concurrency slot.
func (l *DomainLimiter) Do(ctx context.Context, rawURL string, maxConcurrent int, fn func() error) error {
	release, err := l.Acquire(ctx, rawURL, maxConcurrent)
	if err != nil {
		return err
	}
	defer release()
	return fn()
}
