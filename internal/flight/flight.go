// Package flight runs one call at a time per key and shares its answer with every caller.
package flight

import (
	"context"
	"sync"
)

type call[V any] struct {
	done    chan struct{}
	value   V
	waiters int
}

// Group holds the runs in flight.
type Group[K comparable, V any] struct {
	mu    sync.Mutex
	calls map[K]*call[V]
}

// Do runs work for key, or joins the run already in flight for it, and returns its answer.
func (g *Group[K, V]) Do(ctx context.Context, key K, work func(ctx context.Context) V) (V, bool) {
	g.mu.Lock()

	if g.calls == nil {
		g.calls = map[K]*call[V]{}
	}

	running, found := g.calls[key]
	if !found {
		running = &call[V]{done: make(chan struct{})}
		g.calls[key] = running

		go g.run(context.WithoutCancel(ctx), key, running, work)
	}

	running.waiters++

	g.mu.Unlock()

	defer g.leave(running)

	select {
	case <-running.done:
		return running.value, true
	case <-ctx.Done():
		var zero V

		return zero, false
	}
}

// Waiting is how many callers wait for the run in flight for key; 0 when none is.
func (g *Group[K, V]) Waiting(key K) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	running, found := g.calls[key]
	if !found {
		return 0
	}

	return running.waiters
}

func (g *Group[K, V]) leave(running *call[V]) {
	g.mu.Lock()
	defer g.mu.Unlock()

	running.waiters--
}

func (g *Group[K, V]) run(
	ctx context.Context, key K, running *call[V], work func(ctx context.Context) V,
) {
	running.value = work(ctx)

	g.mu.Lock()
	delete(g.calls, key)
	g.mu.Unlock()

	close(running.done)
}
