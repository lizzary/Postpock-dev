package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	pw "github.com/mxschmitt/playwright-go"
	"postpock/internal/browser"
	"postpock/internal/connector"
	"postpock/internal/events"
	"postpock/internal/workspace"
)

type testWindow struct {
	done    chan struct{}
	blocked bool
	once    sync.Once
}

func (w *testWindow) Done() <-chan struct{} { return w.done }
func (w *testWindow) Close() {
	if !w.blocked {
		w.exit()
	}
}
func (w *testWindow) exit() { w.once.Do(func() { close(w.done) }) }

type testPage struct {
	pw.Page
	headed bool
	closed chan struct{}
}

func (p *testPage) Close(...pw.PageCloseOptions) error { close(p.closed); return nil }

type fakeSession struct {
	headed bool
	closed chan struct{}
}

func (s *fakeSession) Close() { close(s.closed) }
func (s *fakeSession) NewPage() (pw.Page, error) {
	return &testPage{headed: s.headed, closed: make(chan struct{})}, nil
}
func (s *fakeSession) State() ([]byte, error) {
	return []byte(`{"cookies":[{"domain":".x.com","name":"id","value":"secret-x"},{"domain":".fanbox.cc","name":"id","value":"secret-fanbox"}]}`), nil
}

type launch struct {
	profile string
	state   string
	*fakeSession
}
type testDriver struct {
	mu              sync.Mutex
	windows         []*testWindow
	launches        []launch
	missing, failed bool
}

func (d *testDriver) Choose(preferred string) (string, error) {
	if d.missing {
		return "", errors.New("missing")
	}
	return "chrome", nil
}
func (d *testDriver) Prepare(ctx context.Context, progress func(int64, int64)) error {
	progress(80, 100)
	if d.failed {
		return errors.New("download")
	}
	return ctx.Err()
}
func (d *testDriver) Open(_, profile, target string) (browser.Window, error) {
	if _, err := os.Stat(profile); err != nil || !strings.HasPrefix(target, "https://") {
		return nil, errors.New("invalid window")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	w := &testWindow{done: make(chan struct{})}
	d.windows = append(d.windows, w)
	return w, nil
}
func (d *testDriver) Launch(_ context.Context, _, profile string, state []byte, headed bool) (browser.Session, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := &fakeSession{headed: headed, closed: make(chan struct{})}
	d.launches = append(d.launches, launch{profile, string(state), s})
	return s, nil
}

type testPlatform struct {
	connector.Platform
	accountID string
	failed    error
	onAuthors func(context.Context, bool) error
}

func (p *testPlatform) Account(ctx context.Context, page pw.Page) (connector.Account, error) {
	return connector.Account{ID: p.accountID, Name: "Tester"}, p.failed
}
func (p *testPlatform) Authors(ctx context.Context, page pw.Page, me *connector.Account, report func(int)) ([]connector.Author, error) {
	report(1)
	if p.onAuthors != nil {
		if err := p.onAuthors(ctx, page.(*testPage).headed); err != nil {
			return nil, err
		}
	}
	if me.ID == "" {
		me.ID = "42"
	}
	return []connector.Author{{ID: "1", Name: "Alice", Handle: "alice", Following: true}}, nil
}

func serviceForTest(t *testing.T) (*Service, *testDriver, *bytes.Buffer) {
	t.Helper()
	data := testStorage(t)
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	if err := root.MkdirAll("temp/sign-in", 0700); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	d := &testDriver{}
	s, err := New(t.Context(), data.db, root, workspace.NewGate(), data.bus, d, slog.New(slog.NewTextHandler(&log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	for _, p := range s.sites {
		p.platform = &testPlatform{Platform: p.platform}
	}
	return s, d, &log
}

func waitProgress(t *testing.T, s *Service, id, stage string) Status {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		for _, v := range s.List() {
			if v.PlatformID == id {
				if v.Progress != nil && v.Progress.Stage == stage {
					return v
				}
				if v.Progress == nil {
					t.Fatalf("expected %s, already finished: %+v", stage, v)
				}
			}
		}
		select {
		case <-timeout:
			t.Fatalf("no progress: %+v", s.List())
		case <-time.After(time.Millisecond):
		}
	}
}

func finishOperation(t *testing.T, s *Service, id string) Status {
	t.Helper()
	p := s.sites[id]
	p.mu.Lock()
	done := p.tail
	p.mu.Unlock()
	select {
	case <-done:
	case <-time.After(45 * time.Second):
		t.Fatal("operation stuck")
	}
	for _, v := range s.List() {
		if v.PlatformID == id && v.Progress == nil {
			return v
		}
	}
	t.Fatal("operation still active")
	return Status{}
}

func signIn(t *testing.T, s *Service, id string) Status {
	t.Helper()
	if _, err := s.SignIn(id); err != nil {
		t.Fatal(err)
	}
	waitProgress(t, s, id, "waiting")
	if _, err := s.Continue(id); err != nil {
		t.Fatal(err)
	}
	return finishOperation(t, s, id)
}

func TestConcurrentLoginAndXFallback(t *testing.T) {
	s, d, log := serviceForTest(t)
	x := s.sites["x"].platform.(*testPlatform)
	x.onAuthors = func(_ context.Context, headed bool) error {
		if !headed {
			return fmt.Errorf("secret-x: %w", connector.ErrChallenge)
		}
		return nil
	}
	for _, id := range s.order {
		if _, err := s.SignIn(id); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range s.order {
		v := waitProgress(t, s, id, "waiting")
		if v.State != Disconnected || v.Progress.ExpiresAt == nil || v.Progress.Downloaded != 80 {
			t.Fatal(v)
		}
	}
	for _, id := range s.order {
		if _, err := s.Continue(id); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range s.order {
		v := finishOperation(t, s, id)
		if v.State != Connected || v.Account.ID != "42" || v.AuthorCount != 1 || v.Error != "" {
			t.Fatal(v)
		}
	}
	// Cross-platform order is unspecified. Only X retries with a window.
	if len(d.launches) != 3 || d.launches[0].headed || d.launches[1].headed == d.launches[2].headed {
		t.Fatal("wrong headed attempts")
	}
	profiles := map[string]int{}
	for _, l := range d.launches {
		profiles[l.profile]++
		if l.headed && profiles[l.profile] != 2 {
			t.Fatal("X did not reuse the login profile")
		}
		if l.state != "" || filepath.Dir(l.profile) != filepath.Join(s.root.Name(), "temp", "sign-in") {
			t.Fatal(l.profile)
		}
		if _, err := os.Stat(l.profile); !os.IsNotExist(err) {
			t.Fatal("profile left behind")
		}
		select {
		case <-l.closed:
		default:
			t.Fatal("login session not closed")
		}
	}
	if len(profiles) != 2 {
		t.Fatal(profiles)
	}

	if _, err := s.Refresh("x"); err != nil {
		t.Fatal(err)
	}
	if v := finishOperation(t, s, "x"); v.State != Connected || v.Error != "" {
		t.Fatal(v)
	}
	if len(d.launches) != 5 || d.launches[3].headed || !d.launches[4].headed {
		t.Fatal("refresh fallback")
	}
	for _, l := range d.launches[3:] {
		if l.profile != "" || !strings.Contains(l.state, "secret-x") || strings.Contains(l.state, "fanbox") {
			t.Fatal("wrong restored state")
		}
	}
	x.onAuthors = func(context.Context, bool) error { return fmt.Errorf("secret-x: %w", connector.ErrChallenge) }
	if _, err := s.Refresh("x"); err != nil {
		t.Fatal(err)
	}
	v := finishOperation(t, s, "x")
	if v.State != Connected || v.Error != "challenge" || v.AuthorCount != 1 {
		t.Fatal(v)
	}
	body, _ := json.Marshal(s.List())
	if bytes.Contains(body, []byte("secret-")) || strings.Contains(log.String(), "secret-") {
		t.Fatal("leaked browser data")
	}
}

func TestKeepPreviousConnection(t *testing.T) {
	s, d, _ := serviceForTest(t)
	if v := signIn(t, s, "fanbox"); v.State != Connected {
		t.Fatal(v)
	}
	p := s.sites["fanbox"].platform.(*testPlatform)
	p.failed = connector.ErrSignedOut
	if v := signIn(t, s, "fanbox"); v.State != Connected || v.Error != "signedOut" {
		t.Fatal(v)
	}
	p.failed = connector.ErrChallenge
	if v := signIn(t, s, "fanbox"); v.State != Connected || v.Error != "challenge" || len(d.launches) != 3 {
		t.Fatal(v)
	}
	p.failed = nil
	p.accountID = "changed"
	if _, err := s.Refresh("fanbox"); err != nil {
		t.Fatal(err)
	}
	if v := finishOperation(t, s, "fanbox"); v.Error != "accountChanged" || v.Account.ID != "42" {
		t.Fatal(v)
	}
	p.failed = connector.ErrSignedOut
	if _, err := s.Refresh("fanbox"); err != nil {
		t.Fatal(err)
	}
	if v := finishOperation(t, s, "fanbox"); v.State != Expired || v.Error != "signedOut" || v.AuthorCount != 1 {
		t.Fatal(v)
	}
	if _, err := s.Refresh("fanbox"); err != ErrExpired {
		t.Fatal(err)
	}
	if list, err := s.Authors(t.Context(), "fanbox"); err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if err := s.Disconnect(t.Context(), "fanbox"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authors(t.Context(), "fanbox"); !errors.Is(err, ErrNotConnected) {
		t.Fatal(err)
	}
}

func TestReopenAndCancelDuringCollection(t *testing.T) {
	s, d, _ := serviceForTest(t)
	d.missing = true
	if _, err := s.SignIn("x"); err != nil {
		t.Fatal(err)
	}
	if v := finishOperation(t, s, "x"); v.Error != "browserMissing" {
		t.Fatal(v)
	}
	d.missing, d.failed = false, true
	if _, err := s.SignIn("x"); err != nil {
		t.Fatal(err)
	}
	if v := finishOperation(t, s, "x"); v.Error != "driverDownload" {
		t.Fatal(v)
	}
	d.failed = false
	if v := signIn(t, s, "x"); v.State != Connected {
		t.Fatal(v)
	}
	p := s.sites["x"].platform.(*testPlatform)
	p.onAuthors = func(ctx context.Context, _ bool) error { <-ctx.Done(); return connector.ErrNetwork }
	for range 2 {
		if _, err := s.SignIn("x"); err != nil {
			t.Fatal(err)
		}
		waitProgress(t, s, "x", "waiting")
	}
	if len(d.windows) != 3 {
		t.Fatal("expected fresh window")
	}
	select {
	case <-d.windows[1].Done():
	default:
		t.Fatal("old window still open")
	}
	d.windows[2].exit()
	if _, err := s.Continue("x"); err != nil {
		t.Fatal(err)
	}
	v := waitProgress(t, s, "x", "authors")
	if v.State != Connected || v.Progress.Kind != "signIn" {
		t.Fatal(v)
	}
	if _, err := s.SignIn("x"); err != ErrConflict {
		t.Fatal(err)
	}
	if err := s.Cancel("x"); err != nil {
		t.Fatal(err)
	}
	v = finishOperation(t, s, "x")
	if v.State != Connected || v.Error != "" || len(d.launches) != 2 {
		t.Fatal(v)
	}
	if entries, err := os.ReadDir(filepath.Join(s.root.Name(), "temp", "sign-in")); err != nil || len(entries) > 0 {
		t.Fatal(entries, err)
	}
}

func TestHandoffDeadlines(t *testing.T) {
	for _, scenario := range []string{"waiting", "blocked", "early", "auto"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := &site{Service: &Service{bus: &events.Bus{}}, status: Status{Progress: &Progress{}}}
				a := &attempt{site: p, ctx: t.Context(), confirm: make(chan struct{}, 1)}
				p.op = a
				progress := func() Progress {
					p.mu.Lock()
					defer p.mu.Unlock()
					return *p.status.Progress
				}
				w := &testWindow{done: make(chan struct{}), blocked: scenario != "waiting"}
				result := make(chan error, 1)
				go func() { result <- a.handoff(w) }()
				synctest.Wait()
				if progress().Stage != "waiting" {
					t.Fatal(progress())
				}
				if scenario == "waiting" {
					time.Sleep(waitLimit)
					if err := <-result; err != context.DeadlineExceeded {
						t.Fatal(err)
					}
					return
				}
				if scenario == "early" {
					w.exit()
					synctest.Wait()
					if !progress().WindowClosed {
						t.Fatal("no manual close hint")
					}
					a.confirm <- struct{}{}
					if err := <-result; err != nil {
						t.Fatal(err)
					}
					return
				}
				a.confirm <- struct{}{}
				synctest.Wait()
				if progress().Stage != "closing" {
					t.Fatal(progress())
				}
				time.Sleep(closeGrace)
				synctest.Wait()
				if progress().Stage != "blocked" {
					t.Fatal(progress())
				}
				before := *progress().ExpiresAt
				time.Sleep(time.Minute)
				a.confirm <- struct{}{}
				synctest.Wait()
				if *progress().ExpiresAt != before {
					t.Fatal("blocked extended")
				}
				if scenario == "auto" {
					w.exit()
					if err := <-result; err != nil {
						t.Fatal(err)
					}
				} else {
					time.Sleep(9*time.Minute + closeGrace)
					if err := <-result; err != context.DeadlineExceeded {
						t.Fatal(err)
					}
				}
			})
		})
	}
}

func TestBatchFallbackIsLocalAndResetsOnSuccess(t *testing.T) {
	t.Parallel()
	s, _, _ := serviceForTest(t)
	if v := signIn(t, s, "x"); v.State != Connected {
		t.Fatal(v)
	}
	b, err := s.Batch(t.Context(), "x")
	if err != nil {
		t.Fatal(err)
	}
	var modes []bool
	run := func(fail int) {
		t.Helper()
		err := b.Read(t.Context(), func(_ context.Context, page pw.Page) error {
			modes = append(modes, page.(*testPage).headed)
			if fail > 0 {
				fail--
				return connector.ErrChallenge
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	run(1)
	run(4)
	run(0)
	b, err = s.Batch(t.Context(), "x")
	if err != nil {
		t.Fatal(err)
	}
	run(0)
	if !slices.Equal(modes, []bool{false, false, false, false, false, false, true, true, false}) {
		t.Fatal(modes)
	}
}
