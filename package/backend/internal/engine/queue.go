package engine

import (
	"container/list"
	"context"
	"sync"
)

// CPU is shared by the two model kinds. Each call borrows it for at most
// one inference. A waiting search always runs before the next index item,
// including when the search and index use different kinds.
type priorityQueue struct {
	mu            sync.Mutex
	busy          bool
	search, index list.List
}

func (q *priorityQueue) enter(ctx context.Context, search bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	q.mu.Lock()
	if !q.busy {
		q.busy = true
		q.mu.Unlock()
		return nil
	}
	waiters := &q.index
	if search {
		waiters = &q.search
	}
	ready := make(chan struct{})
	item := waiters.PushBack(ready)
	q.mu.Unlock()

	select {
	case <-ready:
		return nil
	case <-ctx.Done():
		q.mu.Lock()
		// If release already picked this request, pass its turn on.
		select {
		case <-ready:
			q.next()
		default:
			waiters.Remove(item)
		}
		q.mu.Unlock()
		return ctx.Err()
	}
}

func (q *priorityQueue) release() {
	q.mu.Lock()
	q.next()
	q.mu.Unlock()
}

func (q *priorityQueue) next() {
	for _, waiters := range []*list.List{&q.search, &q.index} {
		if first := waiters.Front(); first != nil {
			close(waiters.Remove(first).(chan struct{}))
			return
		}
	}
	q.busy = false
}
