package connect

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/browser"
	"postpock/internal/connector"
)

// An expired session retains its account and authors. In particular, neither
// a navigation failure nor a challenge page constitutes evidence of logout.
func (p *site) expire(ctx context.Context, rev int64) error {
	release, err := p.gate.EnterTask(ctx)
	if err != nil {
		return err
	}
	defer release()
	p.mu.Lock()
	if p.revision != rev || p.status.State != Connected {
		p.mu.Unlock()
		return ErrConflict
	}
	err = p.db.expire(ctx, p.info.ID, rev)
	if err == nil {
		p.setRecord(record{revision: rev, invalid: true, account: *p.status.Account, count: p.status.AuthorCount, browser: p.choice})
	}
	p.mu.Unlock()
	if err == nil {
		p.pool.retire()
		p.changed(false)
	}
	return err
}

func (p *site) restore(ctx context.Context, rev int64) ([]byte, error) {
	release, err := p.gate.EnterTask(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	r, err := p.db.load(ctx, p.info.ID)
	if err != nil {
		return nil, err
	}
	if r.revision != rev {
		return nil, ErrConflict
	}
	if r.invalid {
		p.mu.Lock()
		if p.revision == rev {
			p.setRecord(r)
		}
		p.mu.Unlock()
		p.changed(false)
		return nil, ErrExpired
	}
	return r.state, nil
}

type pageRead func(context.Context, pw.Page) error

func readPage(ctx context.Context, session browser.Session, read pageRead) error {
	if err := context.Cause(ctx); err != nil {
		return err
	}
	page, err := session.NewPage()
	if err != nil {
		return connector.ErrNetwork
	}
	// Interrupt a blocking Playwright call without closing sibling pages.
	closePage := sync.OnceFunc(func() { _ = page.Close() })
	stop := context.AfterFunc(ctx, closePage)
	defer closePage()
	defer stop()
	return read(ctx, page)
}

// A successful read exports the current session under the same revision.
// A login or list refresh commits the account and authors in that transaction.
func (p *site) use(ctx context.Context, rev int64, choice, profile string, headed bool, read pageRead, save func(context.Context, []byte) error) error {
	item, err := p.pool.take(ctx, rev, headed, func() (browser.Session, error) {
		var state []byte
		if rev != 0 {
			var err error
			state, err = p.restore(ctx, rev)
			if err != nil {
				return nil, err
			}
		}
		session, err := p.driver.Launch(ctx, choice, profile, state, headed)
		if err != nil {
			return nil, errWindow
		}
		return session, nil
	})
	if err != nil {
		return err
	}
	keep := false
	defer func() { p.pool.put(item, !keep) }()
	err = readPage(ctx, item.session, read)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err != nil {
		if rev != 0 && errors.Is(err, connector.ErrSignedOut) {
			if failure := p.expire(ctx, rev); failure != nil {
				return failure
			}
		}
		return err
	}
	item.export.Lock()
	defer item.export.Unlock()
	state, err := item.session.State()
	if err != nil {
		return errWindow
	}
	release, err := p.gate.EnterTask(ctx)
	if err != nil {
		return err
	}
	defer release()
	err = save(ctx, state)
	keep = err == nil
	return err
}

func retryable(err error) bool {
	return errors.Is(err, connector.ErrNetwork) || errors.Is(err, connector.ErrChallenge) || errors.Is(err, connector.ErrIncomplete)
}

// Batch pins one account revision, never a browser window. Its readers can
// share the platform's browser and release their pages independently.
type Batch struct {
	site     *site
	life     context.Context
	revision int64
	choice   string
	mu       sync.Mutex
	headed   bool
	failures int
}

func (s *Service) Batch(ctx context.Context, id string) (*Batch, error) {
	p := s.sites[id]
	if p == nil {
		return nil, ErrPlatform
	}
	p.mu.Lock()
	if err := p.check(); err != nil {
		p.mu.Unlock()
		return nil, err
	}
	b := &Batch{site: p, life: p.life, revision: p.revision}
	choice := p.choice
	p.mu.Unlock()
	var err error
	b.choice, err = p.driver.Choose(choice)
	if err != nil {
		return nil, errBrowserMissing
	}
	ctx, done := b.Context(ctx)
	defer done()
	if err := p.driver.Prepare(ctx, func(int64, int64) {}); err != nil {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		return nil, errDriver
	}
	if err := context.Cause(b.life); err != nil {
		return nil, err
	}
	return b, nil
}

// Context also stops non-browser work such as hashing and retry delays on disconnect.
func (b *Batch) Context(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	stop := context.AfterFunc(b.life, func() { cancel(context.Cause(b.life)) })
	return ctx, func() { stop(); cancel(nil) }
}

// Verify checks the identity on the platform. X sometimes exposes only the handle
// until the following list is opened, so use it only if a stable ID is absent.
func (b *Batch) Verify(ctx context.Context) error {
	return b.Read(ctx, func(ctx context.Context, page pw.Page) error {
		me, err := b.site.platform.Account(ctx, page)
		if err != nil {
			return err
		}
		b.site.mu.Lock()
		defer b.site.mu.Unlock()
		want := b.site.status.Account
		if want == nil {
			return ErrNotConnected
		}
		if me.ID != "" && me.ID != want.ID || me.ID == "" && (me.Handle == "" || !strings.EqualFold(me.Handle, want.Handle)) {
			return errAccountChanged
		}
		return nil
	})
}

// Read retries only the failed page operation, so callers must perform any
// permanent work after it returns. A fourth consecutive headless read failure
// changes this batch's mode once. Other batches always start headless.
func (b *Batch) Read(ctx context.Context, read func(context.Context, pw.Page) error) error {
	p := b.site
	ctx, done := b.Context(ctx)
	defer done()
	for {
		if err := context.Cause(b.life); err != nil {
			return err
		}
		b.mu.Lock()
		headed := b.headed
		b.mu.Unlock()
		err := p.use(ctx, b.revision, b.choice, "", headed, read, func(ctx context.Context, state []byte) error {
			return p.db.writeState(ctx, p.info, b.revision, state)
		})
		if cause := context.Cause(b.life); cause != nil {
			return cause
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if !p.info.HeadedFallback || headed {
			return err
		}
		b.mu.Lock()
		if !retryable(err) {
			b.failures = 0
			b.mu.Unlock()
			return err
		}
		b.failures++
		n := b.failures
		if n >= 4 {
			b.headed = true
		}
		switched := b.headed
		b.mu.Unlock()
		if switched {
			continue
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(time.Second << (n - 1)):
		}
	}
}
