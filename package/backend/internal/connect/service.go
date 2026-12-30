// Package connect manages interactive login and the saved platform sessions of one library.
package connect

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"postpock/internal/browser"
	"postpock/internal/connector"
	"postpock/internal/events"
	"postpock/internal/store"
	"postpock/internal/workspace"
)

var (
	ErrPlatform       = errors.New("unknown connection platform")
	ErrNotConnected   = errors.New("platform not connected")
	ErrExpired        = errors.New("platform session expired")
	ErrConflict       = errors.New("connection changed or operation unavailable")
	errAccountChanged = errors.New("account changed")
	errBrowserMissing = errors.New("browser missing")
	errDriver         = errors.New("failed to prepare browser driver")
	errWindow         = errors.New("failed to open login window")
)

const (
	Disconnected = "disconnected"
	Connected    = "connected"
	Expired      = "expired"
)

type Status struct {
	PlatformID  string             `json:"platformId"`
	State       string             `json:"state"`
	Account     *connector.Account `json:"account"`
	AuthorCount int                `json:"authorCount"`
	Progress    *Progress          `json:"progress"`
	Error       string             `json:"error,omitempty"`
	DatabaseID  string             `json:"databaseId,omitempty"`
}

type Progress struct {
	Kind         string     `json:"kind"`
	Stage        string     `json:"stage"`
	Downloaded   int64      `json:"downloaded"`
	TotalBytes   int64      `json:"totalBytes"`
	Authors      int        `json:"authors"`
	Headed       bool       `json:"headed"`
	WindowClosed bool       `json:"windowClosed"`
	ExpiresAt    *time.Time `json:"expiresAt"`
}

type Accepted struct {
	PlatformID     string `json:"platformId"`
	WindowOnServer bool   `json:"windowOnServer"`
}

type driver interface {
	Choose(preferred string) (string, error)
	Prepare(context.Context, func(int64, int64)) error
	Open(choice, profile, loginURL string) (browser.Window, error)
	Launch(ctx context.Context, choice, profile string, state []byte, headed bool) (browser.Session, error)
}

type Service struct {
	ctx     context.Context
	stop    context.CancelFunc
	workers sync.WaitGroup
	root    *os.Root
	gate    *workspace.Gate
	db      *storage
	bus     *events.Bus
	log     *slog.Logger
	driver  driver
	sites   map[string]*site
	order   []string
}

type site struct {
	*Service
	platform connector.Platform
	info     connector.Info
	pool     sessionPool

	mu       sync.Mutex
	op       *attempt
	tail     <-chan struct{}
	status   Status
	revision int64
	choice   string
	// All readers of a given login stop together on disconnect or expiry.
	life   context.Context
	revoke context.CancelCauseFunc
}

func New(ctx context.Context, db *store.DB, root *os.Root, gate *workspace.Gate, bus *events.Bus, driver driver, log *slog.Logger) (*Service, error) {
	lifetime, stop := context.WithCancel(context.Background())
	s := &Service{ctx: lifetime, stop: stop, db: newStorage(db, bus), root: root, gate: gate, bus: bus, driver: driver, log: log, sites: make(map[string]*site)}
	for _, platform := range connector.All() {
		info := platform.Info()
		p := &site{Service: s, platform: platform, info: info}
		r, err := s.db.load(ctx, info.ID)
		if err != nil && !errors.Is(err, ErrNotConnected) {
			stop()
			return nil, err
		}
		p.setRecord(r)
		s.sites[info.ID] = p
		s.order = append(s.order, info.ID)
	}
	return s, nil
}

// The workspace stops admitting requests and drains tasks before closing the service.
func (s *Service) Close() {
	s.stop()
	s.workers.Wait()
	for _, p := range s.sites {
		p.pool.close()
	}
}

func (p *site) setRecord(r record) {
	if p.revoke != nil && (p.revision != r.revision || r.invalid) {
		cause := ErrConflict
		if r.invalid {
			cause = ErrExpired
		} else if r.revision == 0 {
			cause = ErrNotConnected
		}
		p.revoke(cause)
		p.revoke = nil
	}
	p.revision = r.revision
	p.choice = r.browser
	p.status.PlatformID = p.info.ID
	p.status.AuthorCount = r.count
	p.status.Account = nil
	p.status.State = Disconnected
	if r.revision != 0 {
		account := r.account
		p.status.Account = &account
		p.status.State = Connected
		if r.invalid {
			p.status.State = Expired
		} else if p.revoke == nil {
			p.life, p.revoke = context.WithCancelCause(p.ctx)
		}
	}
}

func (s *Service) List() []Status {
	list := make([]Status, 0, len(s.order))
	for _, id := range s.order {
		p := s.sites[id]
		p.mu.Lock()
		v := p.status
		if v.Account != nil {
			v.Account = new(*v.Account)
		}
		if v.Progress != nil {
			v.Progress = new(*v.Progress)
			if v.Progress.ExpiresAt != nil {
				v.Progress.ExpiresAt = new(*v.Progress.ExpiresAt)
			}
		}
		p.mu.Unlock()
		list = append(list, v)
	}
	return list
}

func (s *Service) changed(progress bool) {
	s.bus.Publish(events.Change{Topic: events.Connections, Progress: progress})
}

func (s *Service) Authors(ctx context.Context, id string) ([]ListedAuthor, error) {
	if s.sites[id] == nil {
		return nil, ErrPlatform
	}
	return s.db.authors(ctx, id)
}

func (s *Service) Add(ctx context.Context, id string, ids []string) ([]string, error) {
	if s.sites[id] == nil {
		return nil, ErrPlatform
	}
	return s.db.add(ctx, id, ids)
}

func (s *Service) Disconnect(ctx context.Context, id string) error {
	if s.sites[id] == nil {
		return ErrPlatform
	}
	return s.Reset(id, func() error { return s.db.disconnect(ctx, id) })
}

// Reset serializes both forms of disconnect with the final sign-in commit.
// Deleting a built-in platform removes its connection in that same transaction.
func (s *Service) Reset(id string, remove func() error) error {
	p := s.sites[id]
	if p == nil {
		return remove()
	}
	p.mu.Lock()
	err := remove()
	if err == nil {
		if p.op != nil {
			p.op.cancel()
			p.op = nil
		}
		p.status = Status{}
		p.setRecord(record{})
	}
	p.mu.Unlock()
	if err == nil {
		p.pool.retire()
		s.changed(false)
	}
	return err
}

func (p *site) check() error {
	switch p.status.State {
	case Expired:
		return ErrExpired
	case Connected:
		return nil
	default:
		return ErrNotConnected
	}
}

// Only fixed codes cross the process boundary. Playwright errors may contain
// navigation URLs, request bodies or snippets of authenticated pages.
func ErrorCode(err error) string {
	switch {
	case err == nil || errors.Is(err, context.Canceled):
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errBrowserMissing):
		return "browserMissing"
	case errors.Is(err, errDriver):
		return "driverDownload"
	case errors.Is(err, errWindow):
		return "browserWindow"
	case errors.Is(err, errAccountChanged):
		return "accountChanged"
	case errors.Is(err, connector.ErrSignedOut):
		return "signedOut"
	case errors.Is(err, connector.ErrChallenge):
		return "challenge"
	case errors.Is(err, connector.ErrRateLimited):
		return "rateLimited"
	case errors.Is(err, connector.ErrIncomplete):
		return "incomplete"
	case errors.Is(err, connector.ErrNetwork):
		return "network"
	case errors.Is(err, ErrExpired):
		return "connectionExpired"
	case errors.Is(err, ErrNotConnected):
		return "notConnected"
	case errors.Is(err, ErrConflict):
		return "conflict"
	default:
		return "internal"
	}
}
