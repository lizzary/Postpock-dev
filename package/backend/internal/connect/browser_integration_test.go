//go:build integration

package connect

import (
	"cmp"
	"context"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/browser"
	"postpock/internal/config"
	"postpock/internal/connector"
)

type xBrowserDriver struct {
	*browser.Manager
	modes   []bool
	blocked atomic.Bool
}

// Simulate only the user's sign-in. Verification and refresh use real browsers.
func (*xBrowserDriver) Open(_, _, _ string) (browser.Window, error) {
	return &testWindow{done: make(chan struct{})}, nil
}

func (d *xBrowserDriver) Launch(ctx context.Context, choice, profile string, state []byte, headed bool) (browser.Session, error) {
	s, err := d.Manager.Launch(ctx, choice, profile, state, headed)
	if err != nil {
		return nil, err
	}
	d.modes = append(d.modes, headed)
	return &routedSession{Session: s, first: len(d.modes) == 1, blocked: &d.blocked}, nil
}

type routedSession struct {
	browser.Session
	first   bool
	blocked *atomic.Bool
}

func (s *routedSession) NewPage() (pw.Page, error) {
	page, err := s.Session.NewPage()
	if err != nil {
		return nil, err
	}
	if err = page.Route("**/*", s.respond); err != nil {
		return nil, err
	}
	if s.first {
		err = page.Context().AddCookies([]pw.OptionalCookie{{
			Name: "fixture", Value: "saved", Domain: pw.String(".x.com"), Path: pw.String("/"),
			Secure: pw.Bool(true), HttpOnly: pw.Bool(true), Expires: pw.Float(float64(time.Now().Add(time.Hour).Unix())),
		}})
	}
	return page, err
}

func (s *routedSession) respond(route pw.Route) {
	req := route.Request()
	u, _ := url.Parse(req.URL())
	if u.Hostname() != "x.com" {
		_ = route.Abort()
		return
	}
	opts := pw.RouteFulfillOptions{ContentType: pw.String("text/html")}
	switch u.Path {
	case "/home":
		headers, err := req.AllHeaders()
		switch {
		case err != nil || !strings.Contains(headers["cookie"], "fixture=saved"):
			opts.Status, opts.Body = pw.Int(401), "missing test cookie"
		case s.first:
			s.blocked.Store(true)
			opts.Status, opts.Body = pw.Int(403), ""
		default:
			opts.Body = `<a data-testid="AppTabBar_Profile_Link" href="/tester">Me</a>
				<button data-testid="SideNav_AccountSwitcher_Button">Account</button>
				<script>fetch("/i/api/graphql/mock/HomeTimeline")</script>`
		}
	case "/i/api/graphql/mock/HomeTimeline":
		opts.ContentType, opts.Body = pw.String("application/json"), `{"data":{"home":{}}}`
	case "/tester/following":
		opts.Body = `<script>fetch("/i/api/graphql/mock/Following?variables="+encodeURIComponent(JSON.stringify({userId:"42"})))</script>`
	case "/i/api/graphql/mock/Following":
		opts.ContentType = pw.String("application/json")
		opts.Body = `{"data":{"user":{"result":{"rest_id":"42","timeline":{"instructions":[
			{"entries":[{"content":{"itemContent":{"user_results":{"result":{"rest_id":"5","core":{"screen_name":"artist"}}}}}}]},
			{"type":"TimelineTerminateTimeline","direction":"Bottom"}]}}}}}`
	default:
		_ = route.Abort()
		return
	}
	_ = route.Fulfill(opts)
}

func TestXBrowserFallback(t *testing.T) {
	dir := os.Getenv("POSTPOCK_TEST_PROGRAM_DIR")
	if dir == "" {
		t.Skip("set POSTPOCK_TEST_PROGRAM_DIR to use an installed driver")
	}
	if !browser.DriverInstalled(dir) {
		t.Fatal("missing test driver")
	}
	var cfg config.Config
	cfg.Browser.Choice = cmp.Or(os.Getenv("POSTPOCK_TEST_BROWSER"), "chrome")
	d := &xBrowserDriver{Manager: browser.New(dir, cfg)}
	s, _, _ := serviceForTest(t)
	s.driver = d
	s.sites["x"].platform, _ = connector.Lookup("x")
	check := func(v Status) {
		t.Helper()
		if v.State != Connected || v.Error != "" || v.Account == nil || v.Account.ID != "42" || v.AuthorCount != 1 {
			t.Fatalf("connection=%+v, headed=%v", v, d.modes)
		}
	}
	check(signIn(t, s, "x"))
	if !d.blocked.Load() || !slices.Equal(d.modes, []bool{false, true}) {
		t.Fatalf("expected headless 403 then headed retry, got %v", d.modes)
	}
	if _, err := s.Refresh("x"); err != nil {
		t.Fatal(err)
	}
	check(finishOperation(t, s, "x"))
	if !slices.Equal(d.modes, []bool{false, true, false}) {
		t.Fatalf("refresh did not restore the saved cookie headlessly: %v", d.modes)
	}
}
