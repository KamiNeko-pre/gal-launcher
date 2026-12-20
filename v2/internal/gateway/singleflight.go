package gateway

import "sync"

type sfCall[T any] struct {
	wg  sync.WaitGroup
	val T
	err error
}

// singleflightGroup deduplicates concurrent in-flight operations sharing the same key
// so N simultaneous requests for the same game trigger only 1 upstream API fan-out.
type singleflightGroup[T any] struct {
	mu    sync.Mutex
	calls map[string]*sfCall[T]
}

func (g *singleflightGroup[T]) Do(key string, fn func() (T, error)) (T, error, bool) {
	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[string]*sfCall[T])
	}
	if c, ok := g.calls[key]; ok {
		g.mu.Unlock()
		c.wg.Wait()
		return c.val, c.err, true
	}
	c := &sfCall[T]{}
	c.wg.Add(1)
	g.calls[key] = c
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.calls, key)
		g.mu.Unlock()
		c.wg.Done()
	}()

	c.val, c.err = fn()
	return c.val, c.err, false
}
