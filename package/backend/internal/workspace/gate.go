// Package workspace protects the active library and owns its directory lock.
package workspace

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"
)

var (
	ErrBusy        = errors.New("library is busy")
	ErrSwitching   = errors.New("switching database directories")
	ErrUnavailable = errors.New("database is unavailable")
	ErrOffline     = errors.New("the selected library is not open")
)

const permits = 1 << 30

type Gate struct {
	// For a member gate, a successful snapshot restore also invalidates
	// in-flight requests that started before they acquired the topology.
	parent     *Gate
	available  func() bool
	sem        *semaphore.Weighted
	switching  atomic.Bool
	generation atomic.Uint64
	closed     bool // protected by sem
}

func NewGate() *Gate { return &Gate{sem: semaphore.NewWeighted(permits)} }

// Member gives one library an independent maintenance lock. Background jobs
// enter only this lock. Requests also lease the current membership through g.
func (g *Gate) Member(available func() bool) *Gate {
	child := NewGate()
	child.parent, child.available = g, available
	return child
}

func (g *Gate) Generation() uint64 { return g.generation.Load() }

// Enter guards a single unit of work. A queued edit must not land in a
// different library, even if the whole switch finished while it waited.
func (g *Gate) Enter(ctx context.Context) (func(), error) {
	return g.enter(ctx, false)
}

// EnterTask lets an already accepted unit wait for the outcome of a
// switch. A rejected target leaves it runnable. An actual switch cancels
// the task context before disconnecting the old library.
func (g *Gate) EnterTask(ctx context.Context) (func(), error) {
	return g.enter(ctx, true)
}

func (g *Gate) enter(ctx context.Context, task bool) (func(), error) {
	version := g.Generation()
	if !task && g.switching.Load() {
		return nil, ErrSwitching
	}
	if !task {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	if err := g.sem.Acquire(ctx, 1); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, ErrBusy
		}
		return nil, err
	}
	if !task && g.switching.Load() || version != g.Generation() {
		g.sem.Release(1)
		return nil, ErrSwitching
	}
	if g.closed || g.available != nil && !g.available() {
		g.sem.Release(1)
		return nil, ErrUnavailable
	}
	return func() { g.sem.Release(1) }, nil
}

func (g *Gate) Switch(ctx context.Context, fn func() error) error {
	if !g.switching.CompareAndSwap(false, true) {
		return ErrSwitching
	}
	defer g.switching.Store(false)
	if err := g.sem.Acquire(ctx, permits); err != nil {
		return err
	}
	defer g.sem.Release(permits)
	if g.closed || g.available != nil && !g.available() {
		return ErrUnavailable
	}
	if err := fn(); err != nil {
		return err
	}
	g.generation.Add(1)
	if g.parent != nil {
		g.parent.generation.Add(1)
	}
	return nil
}

// Publish serializes the final snapshot commit with edits without invalidating
// work for the current generation. A pending switch may cancel the task.
func (g *Gate) Publish(ctx context.Context, fn func() error) error {
	if err := g.sem.Acquire(ctx, permits); err != nil {
		return err
	}
	defer g.sem.Release(permits)
	if g.closed || g.available != nil && !g.available() {
		return ErrUnavailable
	}
	return fn()
}

func (g *Gate) Close(fn func() error) error {
	// Shutdown also waits for an in-flight switch, including its rollback.
	if err := g.sem.Acquire(context.Background(), permits); err != nil {
		return err
	}
	defer g.sem.Release(permits)
	g.closed = true
	return fn()
}
