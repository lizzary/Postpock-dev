// Package events delivers each committed change to domain listeners and
// coalesces notifications separately for each browser connection.
package events

import (
	"slices"
	"sync"
	"time"
)

const (
	Access      = "access"
	Library     = "library"
	Settings    = "settings"
	Connections = "connections"
	Checklists  = "checklists"
	Tasks       = "tasks"
	Models      = "models"
	GPU         = "gpu"
	MCPKeys     = "mcpKeys"
	Favorites   = "favorites"
	Index       = "index"
	Snapshots   = "snapshots"
	Stats       = "stats"
	Reset       = "reset"
)

// Change is immutable once published. Empty ID lists together mean that
// everything in the topic changed. Value topics are read afresh on delivery.
type Change struct {
	Topic     string
	AuthorIDs []string
	PostIDs   []string
	Progress  bool // byte and item counts can wait, a stage change cannot
	Deleted   bool // only synchronous domain listeners need this flag
}

// The zero value is ready to use.
type Bus struct {
	mu        sync.Mutex
	listeners []func(Change)
	streams   map[*Subscription]struct{}
	revision  uint64
}

// Revision tracks inputs to snapshot publication, including page settings.
func (b *Bus) Revision() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.revision
}

// OnChange registers a synchronous domain listener for the life of the app.
// Like the publishers, listeners may run concurrently.
func (b *Bus) OnChange(fn func(Change)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.listeners = append(b.listeners, fn)
}

func (b *Bus) Publish(c Change) {
	b.mu.Lock()
	if c.Topic == Library || c.Topic == Snapshots || c.Topic == Favorites {
		b.revision++
	}
	listeners := b.listeners
	b.mu.Unlock()
	// Let domain listeners invalidate caches before asking browsers to
	// re-read. Never hold the bus lock across a call into another module.
	for _, fn := range listeners {
		fn(c)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for sub := range b.streams {
		sub.enqueue(c)
	}
}

type Subscription struct {
	bus     *Bus
	ready   chan struct{}
	pending []*batch
	last    map[string]time.Time
}

func (b *Bus) Subscribe() *Subscription {
	s := &Subscription{bus: b, ready: make(chan struct{}, 1), last: make(map[string]time.Time)}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.streams == nil {
		b.streams = make(map[*Subscription]struct{})
	}
	b.streams[s] = struct{}{}
	return s
}

func (s *Subscription) Close() {
	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	delete(s.bus.streams, s)
	for _, p := range s.pending {
		p.cancelDelay()
	}
	s.pending = nil
}

// Ready indicates that Drain should be called. Notifications never block
// publishers, even if the browser stops reading.
func (s *Subscription) Ready() <-chan struct{} { return s.ready }

func (s *Subscription) signal() {
	select {
	case s.ready <- struct{}{}:
	default:
	}
}

func (s *Subscription) enqueue(c Change) {
	if c.Topic == Reset {
		// IDs from the old library must never be delivered after the reset.
		s.pending = slices.DeleteFunc(s.pending, func(p *batch) bool {
			switch p.Topic {
			case Library, Favorites, MCPKeys, GPU, Checklists, Settings, Tasks, Connections, Index, Snapshots, Stats:
				p.cancelDelay()
				return true
			}
			return false
		})
		delete(s.last, Library)
		delete(s.last, Favorites)
		delete(s.last, GPU)
		delete(s.last, Checklists)
		delete(s.last, Tasks)
		delete(s.last, Connections)
		delete(s.last, Index)
		delete(s.last, Stats)
		delete(s.last, Snapshots)
	}
	for _, p := range s.pending {
		if p.Topic == c.Topic {
			p.merge(c)
			if p.Progress && !c.Progress {
				p.Progress = false
				p.cancelDelay()
				s.signal()
			}
			return
		}
	}
	p := &batch{Change: Change{Topic: c.Topic, Progress: c.Progress}}
	p.merge(c)
	s.pending = append(s.pending, p)
	p.due = s.last[c.Topic].Add(c.interval())
	if delay := time.Until(p.due); delay > 0 {
		p.timer = time.AfterFunc(delay, s.signal)
	} else {
		s.signal()
	}
}

// Drain returns all changes due now. Rate limits apply to deliveries,
// not to publications.
func (s *Subscription) Drain() []Change {
	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	now := time.Now()
	var out []Change
	keep := s.pending[:0]
	for _, p := range s.pending {
		if now.Before(p.due) {
			keep = append(keep, p)
			continue
		}
		s.last[p.Topic] = now
		out = append(out, p.Change)
	}
	clear(s.pending[len(keep):])
	s.pending = keep
	return out
}

func (c Change) interval() time.Duration {
	switch c.Topic {
	case Library, Favorites, Checklists, Index:
		return 300 * time.Millisecond
	case Stats:
		return 5 * time.Second
	case Tasks, Connections, Models, GPU:
		if c.Progress {
			return 500 * time.Millisecond
		}
	}
	return 0
}

type batch struct {
	Change
	due     time.Time
	timer   *time.Timer
	all     bool
	authors idSet
	posts   idSet
}

func (p *batch) cancelDelay() {
	if p.timer != nil {
		p.timer.Stop()
		p.due = time.Time{}
	}
}

func (p *batch) merge(c Change) {
	if p.all {
		return
	}
	if len(c.AuthorIDs)+len(c.PostIDs) == 0 {
		p.all = true
		p.AuthorIDs, p.PostIDs = nil, nil
		return
	}
	p.AuthorIDs = p.authors.merge(p.AuthorIDs, c.AuthorIDs)
	p.PostIDs = p.posts.merge(p.PostIDs, c.PostIDs)
}

type idSet map[string]bool

func (ids *idSet) merge(dst, src []string) []string {
	if len(src) > 0 && *ids == nil {
		*ids = make(idSet, len(src))
	}
	for _, id := range src {
		if !(*ids)[id] {
			(*ids)[id] = true
			dst = append(dst, id)
		}
	}
	return dst
}
