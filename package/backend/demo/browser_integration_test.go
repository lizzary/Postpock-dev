//go:build integration

package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"
)

// Every URL is fulfilled or aborted locally. An unreachable proxy also blocks external traffic.
func TestBrowserLoginFlow(t *testing.T) {
	b, err := findBrowser(firstNonempty(os.Getenv("POSTPOCK_TEST_BROWSER"), "auto"), "http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Browser: %s", b.name)
	driver, err := pw.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Stop()
	s := testStore(t)

	for _, site := range platforms {
		t.Run(site.id, func(t *testing.T) {
			var failure atomic.Int32
			open := func(previous *connection) (pw.BrowserContext, func()) {
				profile := ""
				if previous == nil {
					profile = t.TempDir()
				}
				bc, closeBrowser, err := b.open(driver, profile, previous)
				if err != nil {
					t.Fatal(err)
				}
				if err := bc.Route("**/*", func(route pw.Route) { fixture(route, int(failure.Load())) }); err != nil {
					closeBrowser()
					t.Fatal(err)
				}
				return bc, closeBrowser
			}
			collect := func(bc pw.BrowserContext, previous *connection) (snapshot, error) {
				ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
				defer cancel()
				return s.collect(ctx, bc, site, b.name, previous, t.Logf)
			}
			load := func() *connection {
				row, err := s.load(site.id)
				if err != nil || row == nil {
					t.Fatalf("missing connection: %v", err)
				}
				return row
			}

			// Simulate the result of a human sign-in inside a new temporary profile.
			func() {
				bc, closeBrowser := open(nil)
				defer closeBrowser()
				if err := bc.AddCookies([]pw.OptionalCookie{{Name: "demo", Value: "fixture", Domain: pw.String("." + site.domain),
					Path: pw.String("/"), HttpOnly: pw.Bool(true), Secure: pw.Bool(true)}}); err != nil {
					t.Fatal(err)
				}
				next, err := collect(bc, nil)
				if err != nil || next.Account.ID != "42" || len(next.Authors) != 2 {
					t.Fatalf("first login: %v, %d authors", err, len(next.Authors))
				}
			}()

			// A completely separate browser instance must now work with just the encrypted record.
			prev := load()
			bc, closeBrowser := open(prev)
			defer closeBrowser()
			if next, err := collect(bc, prev); err != nil || len(next.Authors) != 2 {
				t.Fatalf("reuse: %v, %d authors", err, len(next.Authors))
			}
			prev = load()
			failure.Store(429)
			if _, err := collect(bc, prev); !errors.Is(err, errRateLimit) {
				t.Fatalf("late rate limit: %v", err)
			}
			if got := load(); got.version != prev.version || got.expired || len(got.Authors) != 2 {
				t.Fatal("rate limit replaced snapshot")
			}
			failure.Store(401)
			if _, err := collect(bc, nil); !errors.Is(err, errSignedOut) {
				t.Fatalf("new login failure: %v", err)
			}
			if got := load(); got.version != prev.version || got.expired {
				t.Fatal("failed new login altered old account")
			}
			if _, err := collect(bc, prev); !errors.Is(err, errSignedOut) {
				t.Fatalf("expired: %v", err)
			}
			if got := load(); !got.expired || len(got.Authors) != 2 {
				t.Fatal("expected expired with intact author list")
			}
		})
	}
}

func fixture(route pw.Route, failure int) {
	req := route.Request()
	u, _ := url.Parse(req.URL())
	headers, _ := req.AllHeaders()
	if !strings.Contains(headers["cookie"], "demo=fixture") || failure == 401 {
		_ = route.Fulfill(pw.RouteFulfillOptions{Status: pw.Int(401), Body: "no fixture session"})
		return
	}
	opts := pw.RouteFulfillOptions{ContentType: pw.String("application/json")}
	switch u.Hostname() {
	case "www.fanbox.cc":
		opts.ContentType = pw.String("text/html")
		opts.Body = `<meta name="metadata" content='{"context":{"user":{"userId":"42","name":"demo"}},"urlContext":{"user":{"isLoggedIn":true}}}'>`
	case "api.fanbox.cc":
		opts.Headers = map[string]string{"access-control-allow-origin": "https://www.fanbox.cc", "access-control-allow-credentials": "true"}
		switch u.Path {
		case "/creator.listFollowing":
			opts.Body = `{"body":[{"creatorId":"abc","user":{"name":"A"}}]}`
		case "/plan.listSupporting":
			opts.Body = `{"body":{"plans":[{"creatorId":"abc"},{"creatorId":"def"}]}}`
			if failure == 429 {
				opts.Status = pw.Int(429)
			}
		default:
			_ = route.Abort()
			return
		}
	case "x.com":
		switch u.Path {
		case "/home":
			opts.ContentType = pw.String("text/html")
			opts.Body = `<a data-testid="AppTabBar_Profile_Link" href="/tester">Profile</a>
				<button data-testid="SideNav_AccountSwitcher_Button">Account</button>
				<script>fetch('/i/api/graphql/fixture/HomeTimeline')</script>`
		case "/i/api/graphql/fixture/HomeTimeline":
			opts.Body = `{"data":{"home":{"timeline":{}}}}`
		case "/tester/following":
			opts.ContentType = pw.String("text/html")
			opts.Body = `<body style="height:7000px"><script>
				const endpoint = '/i/api/graphql/fixture/Following'
				fetch(endpoint+'?variables='+encodeURIComponent(JSON.stringify({userId:"42"})))
				addEventListener('scroll',()=>fetch(endpoint, {method:'POST',headers:{'Content-Type':'application/json'},
					body:JSON.stringify({variables:{userId:"42",cursor:"next"}})}),{once:true})
			</script>`
		case "/i/api/graphql/fixture/Following":
			entries := `{"entryId":"user-1","content":{"itemContent":{"user_results":{"result":{"rest_id":"1","core":{"screen_name":"artist"}}}}}}`
			cursor := "next"
			if req.Method() == "POST" {
				cursor = "0|end"
				entries += `,{"entryId":"user-2","content":{"itemContent":{"user_results":{"result":{"rest_id":"2","core":{"screen_name":"artist_two"}}}}}}`
				if failure == 429 {
					opts.Status = pw.Int(429)
				}
			}
			opts.Body = fmt.Sprintf(`{"data":{"user":{"result":{"rest_id":"42","timeline":{"timeline":{"instructions":[{"type":"TimelineAddEntries","entries":[%s,{"content":{"cursorType":"Bottom","value":"%s"}}]}]}}}}}}`, entries, cursor)
		default:
			_ = route.Abort()
			return
		}
	default:
		_ = route.Abort()
		return
	}
	_ = route.Fulfill(opts)
}
