//go:build integration

package x

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

func TestBrowserProfileWithoutProfileQuery(t *testing.T) {
	driver, err := pw.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Stop()
	b, err := driver.Chromium.Launch(pw.BrowserTypeLaunchOptions{
		Channel:  pw.String(cmp.Or(os.Getenv("POSTPOCK_TEST_BROWSER"), "chrome")),
		Headless: pw.Bool(os.Getenv("POSTPOCK_TEST_HEADED") != "1"), ChromiumSandbox: pw.Bool(true),
		Proxy: &pw.Proxy{Server: "http://127.0.0.1:1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, mode := range []string{"only-node", "timeline", "tabs", "challenge", "login", "wrong-owner"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 14*time.Second)
			defer cancel()
			page, err := b.NewPage()
			if err != nil {
				t.Fatal(err)
			}
			defer page.Close()
			var requests atomic.Int32
			if err = page.Route("**/*", func(route pw.Route) {
				u, _ := url.Parse(route.Request().URL())
				opts := pw.RouteFulfillOptions{ContentType: pw.String("text/html")}
				entry := postEntry(rawTweet("101", "test", "")) + ","
				switch u.Path {
				case "/artist":
					const load = `fetch('/i/api/graphql/fixture/UserOriginalsTimeline?variables='+encodeURIComponent(JSON.stringify({userId:"42"})))`
					switch mode {
					case "only-node":
						opts.Body = documentResult(originalsByName(entry, "0|end"))
					case "timeline", "wrong-owner":
						opts.Body = `<script>` + load + `</script>`
					case "tabs":
						opts.Body = `<main><nav role="tablist">
                        <a href="/artist">Posts</a><a href="/artist/media">Media</a></nav>
                        <article>Server-rendered page</article></main>
                        <script>
                        document.querySelector("nav").onclick = e => {
                            e.preventDefault()
                            const from = location.pathname
                            history.pushState(null,"",e.target.href)
                            if (from==="/artist/media" && location.pathname==="/artist") ` + load + `
                        }</script>`
					case "challenge":
						opts.Body = `<script>history.replaceState(null,"","/account/access")</script>`
					case "login":
						opts.Body = `<input autocomplete="username">`
					}
				case "/i/api/graphql/fixture/UserOriginalsTimeline":
					requests.Add(1)
					opts.ContentType = pw.String("application/json")
					opts.Body = originalsFixture(entry, "0|end")
				default:
					_ = route.Abort()
					return
				}
				_ = route.Fulfill(opts)
			}); err != nil {
				t.Fatal(err)
			}
			target := poster
			if mode == "wrong-owner" {
				target.ID = "7"
			}
			profile, err := (Platform{}).ProfileFor(ctx, page, target)
			want := map[string]error{"challenge": site.ErrChallenge, "login": site.ErrSignedOut, "wrong-owner": site.ErrIncomplete}[mode]
			if !errors.Is(err, want) {
				t.Fatalf("profile error %v, want %v", err, want)
			}
			if want != nil {
				return
			}
			if profile.ID != target.ID || profile.Handle != target.Handle {
				t.Fatalf("bad profile %+v", profile)
			}
			list, err := (Platform{}).Posts(ctx, page, target, site.PostRange{}, new(site.Limiter), nil)
			if err != nil || len(list) != 1 || list[0].ID != "101" {
				t.Fatalf("posts %+v, %v", list, err)
			}
			if mode == "tabs" && requests.Load() != 2 {
				t.Fatalf("wanted exactly one re-entry per navigation, got %d", requests.Load())
			}
			if page.ListenerCount("response") != 0 {
				t.Fatal("leaked response listener")
			}
		})
	}
}
