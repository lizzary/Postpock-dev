package connect

import (
	"context"
	"sync"
	"time"

	"postpock/internal/browser"
)

const idleTimeout = 3 * time.Minute

// A platform has one browser. Readers in the same mode use separate pages
// concurrently. Wait for the last reader before changing mode or profile.
type sessionPool struct {
	mu      sync.Mutex
	current *shared
	closing chan struct{}
}

type shared struct {
	session  browser.Session
	revision int64 // zero for an exclusive, temporary login profile
	headed   bool
	users    int
	discard  bool
	idle     *time.Timer
	free     chan struct{}
	export   sync.Mutex
}

func (p *sessionPool) take(ctx context.Context, revision int64, headed bool, open func() (browser.Session, error)) (*shared, error) {
	for {
		p.mu.Lock()
		if err := context.Cause(ctx); err != nil {
			p.mu.Unlock()
			return nil, err
		}
		item := p.current
		if item == nil && p.closing == nil {
			item = &shared{revision: revision, headed: headed, users: 1, free: make(chan struct{})}
			p.current = item
			p.mu.Unlock()
			session, err := open()
			p.mu.Lock()
			item.session = session
			// Wake waiters that can now share the opened browser.
			close(item.free)
			if err != nil {
				p.current = nil
			} else {
				item.free = make(chan struct{})
			}
			p.mu.Unlock()
			if err != nil {
				return nil, err
			}
			return item, nil
		}
		wait := p.closing
		if item != nil {
			if revision != 0 && item.session != nil && !item.discard && revision == item.revision && item.headed == headed {
				if item.users == 0 {
					item.idle.Stop()
					item.idle = nil
					item.free = make(chan struct{})
				}
				item.users++
				p.mu.Unlock()
				return item, nil
			}
			if item.users == 0 {
				p.closeLocked()
				continue
			}
			if item.revision != revision || item.headed != headed {
				item.discard = true
			}
			wait = item.free
		}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-wait:
		}
	}
}

func (p *sessionPool) put(item *shared, discard bool) {
	p.mu.Lock()
	item.discard = item.discard || discard || item.revision == 0
	item.users--
	if item.users != 0 {
		p.mu.Unlock()
		return
	}
	close(item.free)
	if item.discard {
		p.closeLocked()
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(idleTimeout, func() {
		p.mu.Lock()
		if item == p.current && item.idle == timer {
			p.closeLocked()
		} else {
			p.mu.Unlock()
		}
	})
	item.idle = timer
	p.mu.Unlock()
}

// Closing can involve a browser process and its driver. Never hold the pool
// lock or allow a replacement to launch until both have finished exiting.
func (p *sessionPool) closeLocked() {
	item := p.current
	if item.idle != nil {
		item.idle.Stop()
	}
	p.current = nil
	p.closing = make(chan struct{})
	p.mu.Unlock()
	item.session.Close()
	p.mu.Lock()
	close(p.closing)
	p.closing = nil
	p.mu.Unlock()
}

func (p *sessionPool) retire() {
	p.mu.Lock()
	if item := p.current; item != nil {
		item.discard = true
		if item.users == 0 {
			p.closeLocked()
			return
		}
	}
	p.mu.Unlock()
}

func (p *sessionPool) close() {
	for {
		p.retire()
		p.mu.Lock()
		wait := p.closing
		if p.current != nil {
			wait = p.current.free
		}
		p.mu.Unlock()
		if wait == nil {
			return
		}
		<-wait
	}
}
