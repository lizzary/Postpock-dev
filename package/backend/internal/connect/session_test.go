package connect

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/browser"
	"postpock/internal/connector"
)

func TestIdleBrowserTimerAndModeChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var pool sessionPool
		defer pool.close()
		create := func() (browser.Session, error) { return &fakeSession{closed: make(chan struct{})}, nil }
		take := func(headed bool) *shared {
			item, err := pool.take(t.Context(), 1, headed, create)
			if err != nil {
				t.Fatal(err)
			}
			return item
		}
		first := take(false)
		second := take(false)
		if first != second {
			t.Fatal("active session not shared")
		}
		pool.put(second, false)
		time.Sleep(4 * time.Minute)
		pool.put(first, false)
		time.Sleep(2 * time.Minute)
		again := take(false)
		if first != again {
			t.Fatal("browser closed before deadline")
		}
		pool.put(again, false)
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if take(false) != first {
			t.Fatal("stale idle timer")
		}
		blocked, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() { _, err := pool.take(blocked, 1, true, create); result <- err }()
		synctest.Wait()
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("concurrent mode change: %v", err)
		}
		pool.put(first, false)
		next := take(true)
		select {
		case <-first.session.(*fakeSession).closed:
		default:
			t.Fatal("overlapping browsers")
		}
		pool.put(next, false)
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		select {
		case <-next.session.(*fakeSession).closed:
		default:
			t.Fatal("browser not recycled")
		}
	})
}

func TestDisconnectInterruptsEveryLease(t *testing.T) {
	s, d, _ := serviceForTest(t)
	if v := signIn(t, s, "x"); v.State != Connected {
		t.Fatal(v)
	}
	a, err := s.Batch(t.Context(), "x")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Batch(t.Context(), "x")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan *testPage, 2)
	results := make(chan error, 2)
	for _, batch := range []*Batch{a, b} {
		go func() {
			results <- batch.Read(t.Context(), func(ctx context.Context, page pw.Page) error {
				started <- page.(*testPage)
				<-ctx.Done()
				return connector.ErrChallenge
			})
		}()
	}
	var pages []*testPage
	for range 2 {
		select {
		case p := <-started:
			pages = append(pages, p)
		case <-time.After(3 * time.Second):
			t.Fatal("no concurrent page")
		}
	}
	if pages[0] == pages[1] || len(d.launches) != 2 {
		t.Fatal("expected two pages in one restored browser")
	}
	if err := s.Disconnect(t.Context(), "x"); err != nil {
		t.Fatal(err)
	}
	for range pages {
		select {
		case err := <-results:
			if !errors.Is(err, ErrNotConnected) {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("page still leased after disconnect")
		}
	}
	for _, page := range pages {
		select {
		case <-page.closed:
		default:
			t.Fatal("page not closed")
		}
	}
	if v := signIn(t, s, "x"); v.State != Connected {
		t.Fatal(v)
	}
	if err := a.Read(t.Context(), func(context.Context, pw.Page) error { t.Fatal("old batch crossed account boundary"); return nil }); err != ErrNotConnected {
		t.Fatal(err)
	}
}

func TestBatchFailureClassification(t *testing.T) {
	s, d, _ := serviceForTest(t)
	for _, id := range s.order {
		if v := signIn(t, s, id); v.State != Connected {
			t.Fatal(v)
		}
		b, err := s.Batch(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		read := func(cause error) error {
			return b.Read(t.Context(), func(context.Context, pw.Page) error { calls++; return cause })
		}
		if id == "fanbox" && read(connector.ErrChallenge) != connector.ErrChallenge {
			t.Fatal("lost challenge")
		}
		calls = 0
		if read(connector.ErrRateLimited) != connector.ErrRateLimited || calls != 1 {
			t.Fatal("retried rate limit")
		}
		if _, err := s.Batch(t.Context(), id); err != nil {
			t.Fatal("false expiry", err)
		}
		if err := read(connector.ErrSignedOut); !errors.Is(err, ErrExpired) {
			t.Fatal(err)
		}
		if _, err := s.Batch(t.Context(), id); err != ErrExpired {
			t.Fatal(err)
		}
	}
	for _, l := range d.launches {
		if l.headed {
			t.Fatal("unexpected headed session")
		}
	}
}

func TestBatchVerifiesSavedAccount(t *testing.T) {
	s, _, _ := serviceForTest(t)
	p := s.sites["fanbox"].platform.(*testPlatform)
	p.accountID = "42"
	if v := signIn(t, s, "fanbox"); v.State != Connected {
		t.Fatal(v)
	}
	b, err := s.Batch(t.Context(), "fanbox")
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Verify(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.accountID = "77"
	if err = b.Verify(t.Context()); !errors.Is(err, errAccountChanged) {
		t.Fatalf("unnoticed account change: %v", err)
	}
	for _, v := range s.List() {
		if v.PlatformID == "fanbox" && (v.State != Connected || v.Account == nil || v.Account.ID != "42") {
			t.Fatal("original account lost")
		}
	}
	ctx, stop := b.Context(t.Context())
	defer stop()
	p.failed = connector.ErrSignedOut
	if err = b.Verify(t.Context()); !errors.Is(err, ErrExpired) {
		t.Fatalf("expiry: %v", err)
	}
	select {
	case <-ctx.Done():
		if !errors.Is(context.Cause(ctx), ErrExpired) {
			t.Fatalf("wrong cancellation: %v", context.Cause(ctx))
		}
	case <-time.After(time.Second):
		t.Fatal("non-browser work was not stopped")
	}
}
