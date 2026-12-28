package connect

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	pw "github.com/mxschmitt/playwright-go"
	"github.com/oklog/ulid/v2"

	"postpock/internal/browser"
	"postpock/internal/connector"
)

const (
	waitLimit  = 10 * time.Minute
	closeGrace = 3 * time.Second
)

type attempt struct {
	*site
	ctx       context.Context
	cancel    context.CancelFunc
	confirm   chan struct{}
	done      chan struct{}
	expected  int64
	accountID string
	choice    string
}

func (s *Service) SignIn(id string) (Accepted, error)  { return s.start(id, false) }
func (s *Service) Refresh(id string) (Accepted, error) { return s.start(id, true) }

func (s *Service) start(id string, refresh bool) (Accepted, error) {
	p := s.sites[id]
	if p == nil {
		return Accepted{}, ErrPlatform
	}
	p.mu.Lock()
	if p.op != nil {
		if refresh || p.status.Progress.Stage != "waiting" {
			p.mu.Unlock()
			return Accepted{}, ErrConflict
		}
		p.op.cancel()
	}
	a := &attempt{site: p, confirm: make(chan struct{}, 1), done: make(chan struct{})}
	kind := "signIn"
	if refresh {
		if err := p.check(); err != nil {
			p.mu.Unlock()
			return Accepted{}, err
		}
		kind = "refresh"
		a.expected = p.revision
		a.accountID = p.status.Account.ID
		a.choice = p.choice
	}
	a.ctx, a.cancel = context.WithCancel(s.ctx)
	previous := p.tail
	p.tail = a.done
	p.op = a
	p.status.Progress = &Progress{Kind: kind, Stage: "preparing"}
	p.status.Error = ""
	p.mu.Unlock()
	s.changed(false)
	s.workers.Go(func() {
		defer close(a.done)
		defer a.cancel()
		// Even a replaced login must finish closing its own window first.
		if previous != nil {
			<-previous
		}
		if a.ctx.Err() != nil {
			return
		}
		defer func() {
			if recover() != nil {
				a.finish(errors.New("connection worker failed"))
			}
		}()
		a.finish(a.run())
	})
	return Accepted{PlatformID: id, WindowOnServer: true}, nil
}

func (s *Service) Continue(id string) (Accepted, error) {
	p := s.sites[id]
	if p == nil {
		return Accepted{}, ErrPlatform
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.op == nil || (p.status.Progress.Stage != "waiting" && p.status.Progress.Stage != "blocked") {
		return Accepted{}, ErrConflict
	}
	select {
	case p.op.confirm <- struct{}{}:
		return Accepted{PlatformID: id, WindowOnServer: true}, nil
	default:
		return Accepted{}, ErrConflict
	}
}

func (s *Service) Cancel(id string) error {
	p := s.sites[id]
	if p == nil {
		return ErrPlatform
	}
	p.mu.Lock()
	if p.op == nil {
		p.mu.Unlock()
		return ErrConflict
	}
	p.op.cancel()
	p.op = nil
	p.status.Progress = nil
	p.mu.Unlock()
	s.changed(false)
	return nil
}

func (a *attempt) update(stage string, change func(*Progress)) {
	a.mu.Lock()
	if a.op != a {
		a.mu.Unlock()
		return
	}
	v := a.status.Progress
	count := v.Stage == stage && (stage == "preparing" || stage == "authors")
	v.Stage = stage
	v.ExpiresAt = nil
	if change != nil {
		change(v)
	}
	a.mu.Unlock()
	a.changed(count)
}

func (a *attempt) finish(err error) {
	a.mu.Lock()
	if a.op != a {
		a.mu.Unlock()
		return
	}
	code := ErrorCode(err)
	a.status.Progress = nil
	a.status.Error = code
	a.op = nil
	a.mu.Unlock()
	if code != "" {
		a.log.Warn("Platform connection failed", "platform", a.info.ID, "code", code)
	}
	a.changed(false)
}

func (a *attempt) run() error {
	choice, err := a.driver.Choose(a.choice)
	if err != nil {
		return errBrowserMissing
	}
	a.choice = choice
	if err := a.driver.Prepare(a.ctx, func(done, total int64) {
		a.update("preparing", func(v *Progress) { v.Downloaded = done; v.TotalBytes = total })
	}); err != nil {
		return errDriver
	}
	if a.expected != 0 {
		return a.verify("")
	}

	dir := filepath.Join("temp", "sign-in", ulid.Make().String())
	if err := a.root.Mkdir(dir, 0700); err != nil {
		return err
	}
	var window browser.Window
	defer func() {
		// An unresponsive ordinary window still owns this directory.
		// A subsequent workspace startup cleans any residue.
		if window != nil {
			select {
			case <-window.Done():
			default:
				return
			}
		}
		_ = a.root.RemoveAll(dir)
	}()
	if err := a.ctx.Err(); err != nil {
		return err
	}
	profile := filepath.Join(a.root.Name(), dir)
	window, err = a.driver.Open(choice, profile, a.info.LoginURL)
	if err != nil {
		return errWindow
	}
	if err := a.handoff(window); err != nil {
		return err
	}
	return a.verify(profile)
}

func (a *attempt) verify(profile string) error {
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Minute)
	defer cancel()
	err := a.readList(ctx, profile, false)
	if ctx.Err() == nil && a.info.HeadedFallback && retryable(err) {
		err = a.readList(ctx, profile, true)
	}
	if err == nil {
		a.changed(false)
	} else if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (a *attempt) readList(ctx context.Context, profile string, headed bool) error {
	a.update("account", func(v *Progress) { v.Headed = headed; v.Authors = 0; v.WindowClosed = false })
	var me connector.Account
	var authors []connector.Author
	collect := func(ctx context.Context, page pw.Page) error {
		var err error
		me, err = a.platform.Account(ctx, page)
		if err != nil {
			return err
		}
		if a.expected != 0 && me.ID != "" && me.ID != a.accountID {
			return errAccountChanged
		}
		a.update("authors", nil)
		authors, err = a.platform.Authors(ctx, page, &me, func(n int) {
			a.update("authors", func(v *Progress) { v.Authors = n })
		})
		if err != nil {
			return err
		}
		// Some pages reveal the stable account ID only with the first list response.
		if me.ID == "" {
			return connector.ErrIncomplete
		}
		if a.expected != 0 && me.ID != a.accountID {
			return errAccountChanged
		}
		return nil
	}
	save := func(ctx context.Context, state []byte) error {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.op != a {
			return context.Canceled
		}
		r, err := a.db.save(ctx, a.info, a.expected, a.choice, me, authors, state)
		if err != nil {
			return err
		}
		a.setRecord(r)
		a.op = nil
		a.status.Progress = nil
		return nil
	}
	return a.use(ctx, a.expected, a.choice, profile, headed, collect, save)
}

func (a *attempt) handoff(w browser.Window) (err error) {
	// On cancellation, give Chrome time to flush its files without ever
	// terminating the process or closing another user's browser window.
	defer func() {
		if err != nil {
			select {
			case <-w.Done():
				return
			default:
			}
			w.Close()
			select {
			case <-w.Done():
			case <-time.After(closeGrace):
			}
		}
	}()
	deadline := time.Now().Add(waitLimit)
	a.update("waiting", func(v *Progress) { v.ExpiresAt = &deadline })
	wait := time.NewTimer(waitLimit)
	defer wait.Stop()
	done := w.Done()
	for {
		select {
		case <-a.ctx.Done():
			return a.ctx.Err()
		case <-wait.C:
			return context.DeadlineExceeded
		case <-done:
			// A user can manually close the window before confirming login.
			done = nil
			a.update("waiting", func(v *Progress) { v.WindowClosed = true; v.ExpiresAt = &deadline })
		case <-a.confirm:
			a.update("closing", nil)
			if done == nil {
				return nil
			}
			w.Close()
			select {
			case <-done:
				return nil
			case <-a.ctx.Done():
				return a.ctx.Err()
			case <-time.After(closeGrace):
			}
			blocked := time.Now().Add(waitLimit)
			wait.Reset(waitLimit)
			for {
				a.update("blocked", func(v *Progress) { v.ExpiresAt = &blocked })
				select {
				case <-done:
					return nil
				case <-a.ctx.Done():
					return a.ctx.Err()
				case <-wait.C:
					return context.DeadlineExceeded
				case <-a.confirm: // Recheck, without extending the deadline.
				}
			}
		}
	}
}
