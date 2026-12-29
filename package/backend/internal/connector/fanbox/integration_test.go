//go:build integration

package fanbox

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

func openBrowser(t *testing.T, offline bool) pw.BrowserContext {
	t.Helper()
	driver, err := pw.Run()
	if err != nil {
		t.Fatal("Playwright driver failed to start")
	}
	t.Cleanup(func() { _ = driver.Stop() })
	options := pw.BrowserTypeLaunchOptions{
		Channel:  pw.String(cmp.Or(os.Getenv("POSTPOCK_TEST_BROWSER"), "chrome")),
		Headless: pw.Bool(true), ChromiumSandbox: pw.Bool(true),
	}
	if offline {
		options.Proxy = &pw.Proxy{Server: "http://127.0.0.1:1"}
	}
	browser, err := driver.Chromium.Launch(options)
	if err != nil {
		t.Fatal("headless browser failed to start")
	}
	t.Cleanup(func() { _ = browser.Close() })
	session, err := browser.NewContext(pw.BrowserNewContextOptions{ServiceWorkers: pw.ServiceWorkerPolicyBlock})
	if err != nil {
		t.Fatal("new browser context failed")
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func newPage(t *testing.T, ctx context.Context, session pw.BrowserContext) pw.Page {
	t.Helper()
	page, err := session.NewPage()
	if err != nil {
		t.Fatal("new page failed")
	}
	closePage := sync.OnceFunc(func() { _ = page.Close() })
	stop := context.AfterFunc(ctx, closePage)
	t.Cleanup(func() { stop(); closePage() })
	return page
}

// All pages and API calls are served from memory. The proxy rejects any
// unexpected outbound traffic even if a request escapes the route handler.
func TestBrowserPosts(t *testing.T) {
	session := openBrowser(t, true)
	var reads atomic.Int32
	if err := session.Route("**/*", func(route pw.Route) {
		opts := pw.RouteFulfillOptions{ContentType: pw.String("application/json"),
			Headers: map[string]string{"access-control-allow-origin": "https://www.fanbox.cc", "access-control-allow-credentials": "true"}}
		switch route.Request().URL() {
		case home:
			opts.ContentType, opts.Body = pw.String("text/html"), "<html>Fanbox</html>"
		case api + "/creator.get?creatorId=artist":
			opts.Body = `{"body":{"creator":{"creatorId":"artist","user":{"userId":"18","name":"Author","iconUrl":"https://pixiv.pximg.net/a.png?sensitive=omitted"},"description":"bio","coverImageUrl":"https://pixiv.pximg.net/b.jpeg#omitted"}}}`
		case api + "/post.paginateCreator?creatorId=private":
			opts.Body = `{"body":{"pageUrls":["https://api.fanbox.cc/post.listCreator?creatorId=private&token=must-not-appear"]}}`
		case api + "/post.listCreator?creatorId=private&token=must-not-appear":
			_ = route.Abort("failed")
			return
		case paginate:
			opts.Body = fmt.Sprintf(`{"body":{"pageUrls":[%q]}}`, pageOne)
		case pageOne:
			opts.Body = `{"body":{"posts":[{` + metadata + `},` + hidden + `]}}`
		case api + "/post.info?postId=42":
			if reads.Add(1) == 1 {
				opts.Status, opts.Headers["retry-after"] = pw.Int(429), "1"
				opts.Body = ""
			} else {
				opts.Body = `{"body":{"post":` + recordJSON("text", `{"text":"from the browser"}`) + `}}`
			}
		case api + "/post.info?postId=1":
			opts.Body = `{"body":` + hidden + `}`
		case api + "/post.info?postId=2":
			opts.Status, opts.Body = pw.Int(404), ""
		case api + "/post.info?postId=3":
			opts.Status, opts.Body = pw.Int(403), ""
		case api + "/post.info?postId=4":
			opts.Status, opts.Body = pw.Int(401), ""
		case api + "/post.info?postId=5":
			opts.Status, opts.Body = pw.Int(503), ""
		case api + "/post.info?postId=6":
			opts.ContentType, opts.Body = pw.String("text/html"), "<html>Verification</html>"
		case api + "/post.info?postId=7":
			opts.Status, opts.Body = pw.Int(429), ""
			opts.Headers["retry-after"] = "1000"
		default:
			_ = route.Abort()
			return
		}
		_ = route.Fulfill(opts)
	}); err != nil {
		t.Fatal("browser route registration failed")
	}
	var limit site.Limiter
	p := Platform{}
	profile, err := p.Profile(t.Context(), newPage(t, t.Context(), session), "artist")
	if err != nil || profile.ID != "18" || profile.AvatarURL != "https://pixiv.pximg.net/a.png" || profile.HeaderURL != "https://pixiv.pximg.net/b.jpeg" {
		t.Fatalf("profile mismatch, error=%v", err)
	}
	list, err := p.Posts(t.Context(), newPage(t, t.Context(), session), profile.Author, site.PostRange{}, &limit, nil)
	if err != nil || len(list) != 2 || list[0].ID != "42" || list[1].Reason != "noAccess" || reads.Load() != 0 {
		t.Fatalf("list count=%d error=%v", len(list), err)
	}
	_, err = p.Posts(t.Context(), newPage(t, t.Context(), session), site.Author{Handle: "private"}, site.PostRange{}, &limit, nil)
	if !errors.Is(err, site.ErrNetwork) || strings.Contains(err.Error(), "must-not-appear") {
		t.Fatal("transport error was not sanitized")
	}
	batch := p.OpenBatch(profile.Author, []string{"42", "1", "2", "3", "4", "5", "6", "7"}, site.PostRange{})
	var waits []time.Time
	ctx := site.WithWaitReporter(t.Context(), func(until time.Time) { waits = append(waits, until) })
	page := newPage(t, ctx, session)
	post, err := batch.Read(ctx, page, "42", &limit)
	if err != nil || reads.Load() != 2 || len(waits) != 2 || waits[0].IsZero() || !waits[1].IsZero() || post.Body.Text() != "from the browser" {
		t.Fatalf("post mismatch, waits=%d error=%v", len(waits), err)
	}
	for i, want := range []error{site.ErrNoAccess, site.ErrGone, site.ErrChallenge, site.ErrSignedOut, site.ErrNetwork, site.ErrChallenge, site.ErrRateLimited} {
		id := fmt.Sprint(i + 1)
		if _, err := batch.Read(t.Context(), page, id, &limit); !errors.Is(err, want) {
			t.Fatalf("post %s, err=%v, want %v", id, err, want)
		}
	}
	if n := page.ListenerCount("response"); n != 0 {
		t.Fatalf("%d listeners still active", n)
	}
}

// Explicit opt-in only. This uses a fresh anonymous browser and reads one
// public announcement from Fanbox's official account, without fetching files.
func TestFanboxPublic(t *testing.T) {
	if os.Getenv("POSTPOCK_TEST_FANBOX_PUBLIC") != "1" {
		t.Skip("set POSTPOCK_TEST_FANBOX_PUBLIC=1 to check the public Fanbox account")
	}
	session := openBrowser(t, false)
	info := Platform{}.Info()
	if err := session.Route("**/*", func(route pw.Route) {
		r := route.Request()
		if !site.Official(r.URL(), info.Domains...) || r.Method() != "GET" || r.ResourceType() == "image" || r.ResourceType() == "media" {
			_ = route.Abort()
			return
		}
		_ = route.Continue()
	}); err != nil {
		t.Fatal("browser route registration failed")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	p := Platform{}
	profile, err := p.Profile(ctx, newPage(t, ctx, session), "official")
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if profile.StableID() == "" || strings.ContainsAny(profile.HeaderURL+profile.AvatarURL, "?#") {
		t.Fatal("invalid profile")
	}
	t.Log("public profile verified")
	var limit site.Limiter
	list, err := p.Posts(ctx, newPage(t, ctx, session), profile.Author, site.PostRange{}, &limit, func(int) {
		limit.Until(time.Now().Add(500 * time.Millisecond))
	})
	if err != nil {
		t.Fatalf("post list: %v", err)
	}
	t.Logf("public account post count=%d", len(list))
	for _, item := range list {
		if item.Reason != "" || item.Plan != "0" {
			continue
		}
		batch := p.OpenBatch(profile.Author, []string{item.ID}, site.PostRange{})
		d, err := batch.Read(ctx, newPage(t, ctx, session), item.ID, &limit)
		if err != nil {
			t.Fatalf("post read: %v", err)
		}
		files := map[string]bool{}
		for _, f := range d.Files {
			if !site.Official(f.URL, info.FileDomains...) || f.SourceID == "" || files[f.SourceID] || strings.Contains(f.SourceID, "?") {
				t.Fatal("invalid file metadata")
			}
			files[f.SourceID] = true
		}
		if _, err := d.Body.Encode(files); err != nil || d.ID != item.ID || len(d.Body) == 0 || d.Title != item.Title {
			t.Fatal("invalid public post")
		}
		t.Logf("public post verified, blocks=%d files=%d", len(d.Body), len(d.Files))
		return
	}
	t.Fatal("no public announcement found")
}
