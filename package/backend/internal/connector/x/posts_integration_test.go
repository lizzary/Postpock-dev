//go:build integration

package x

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

// UserOriginalsTimeline 在请求中给出作者 ID，响应的 user 只有类型和时间线。
func originalsFixture(entries, next string) string {
	return `{"data":{"user":{"result":{"__typename":"User","timeline":{"timeline":{"instructions":[
		{"type":"TimelineClearCache"},{"type":"TimelineAddEntries","entries":[` + entries +
		`{"content":{"cursorType":"Bottom","value":"` + next + `"}}]}]}}}}}}`
}

// 拦截所有请求，代理指向不可用端口。只让页面脚本发起模拟数据请求。
func TestBrowserTimelineAndFallback(t *testing.T) {
	driver, err := pw.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Stop()
	browser, err := driver.Chromium.Launch(pw.BrowserTypeLaunchOptions{
		Channel:  pw.String(cmp.Or(os.Getenv("POSTPOCK_TEST_BROWSER"), "chrome")),
		Headless: pw.Bool(os.Getenv("POSTPOCK_TEST_HEADED") != "1"), ChromiumSandbox: pw.Bool(true), Proxy: &pw.Proxy{Server: "http://127.0.0.1:1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	var navigations, nextPages, details, retries atomic.Int32
	page, err := browser.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()
	if err := page.Route("**/*", func(route pw.Route) {
		u, _ := url.Parse(route.Request().URL())
		opts := pw.RouteFulfillOptions{ContentType: pw.String("application/json")}
		switch u.Path {
		case "/artist":
			n := navigations.Add(1)
			opts.ContentType = pw.String("text/html")
			// 检查时只有侧栏旁的时间线可滚动；批次读取时整页滚动。
			layout := `<body style="height:6500px"><script>const scroller = window`
			if n <= 2 {
				layout = `<nav style="position:fixed;inset:0 80% 0 0"></nav>
    <main style="position:fixed;inset:0 20%;overflow:auto"><div style="height:6500px"></div></main>
    <script>const scroller = document.querySelector("main")`
			}
			opts.Body = layout + `
    const load = cursor => fetch("/i/api/graphql/example/UserOriginalsTimeline?variables="+encodeURIComponent(JSON.stringify({userId:"42",cursor})))
    load(null)
    scroller.addEventListener("scroll",()=>load("next"),{once:true})
   </script></body>`
		case "/i/api/graphql/example/UserOriginalsTimeline":
			if navigations.Load() == 1 {
				opts.Status = pw.Int(429)
				opts.Headers = map[string]string{"retry-after": "1"}
				opts.Body = "{}"
			} else if strings.Contains(u.Query().Get("variables"), "next") {
				nextPages.Add(1)
				bad := rawTweet("104", "broken", `,"extended_entities":{"media":[{"type":"video","id_str":"5"}]}`)
				opts.Body = originalsFixture(postEntry(rawTweet("101", "first", ""))+","+postEntry(rawTweet("102", "second", ""))+","+postEntry(bad)+",", "0|done")
			} else {
				opts.Body = originalsFixture(postEntry(rawTweet("101", "first", ""))+",", "next")
			}
		case "/artist/status/103", "/artist/status/104":
			if u.Path == "/artist/status/104" {
				retries.Add(1)
			} else {
				details.Add(1)
			}
			opts.ContentType = pw.String("text/html")
			opts.Body = `<script>fetch("/i/api/graphql/example/TweetDetail?variables="+encodeURIComponent(JSON.stringify({focalTweetId:location.pathname.split("/").pop()})))</script>`
		case "/i/api/graphql/example/TweetDetail":
			if strings.Contains(u.Query().Get("variables"), "104") {
				opts.Body = detailFixture("104")
			} else {
				opts.Body = detailFixture("103")
			}
		default:
			_ = route.Abort()
			return
		}
		_ = route.Fulfill(opts)
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var counts []int
	var waits []time.Time
	ctx = site.WithWaitReporter(ctx, func(at time.Time) { waits = append(waits, at) })
	limit := &site.Limiter{}
	list, err := (Platform{}).Posts(ctx, page, poster, site.PostRange{}, limit, func(n int) { counts = append(counts, n) })
	if err != nil || len(list) != 3 || list[0].Title != "first" || list[1].Title != "second" || !slices.Equal(counts, []int{1, 3}) {
		t.Fatalf("list=%+v progress=%v err=%v", list, counts, err)
	}
	batch := (Platform{}).OpenBatch(poster, []string{"101", "102", "103", "104"}, site.PostRange{})
	for _, id := range []string{"102", "101", "103", "104", "101"} {
		if id == "104" {
			if _, err := batch.Read(ctx, page, id, limit); !errors.Is(err, site.ErrIncomplete) {
				t.Fatalf("malformed media: %v", err)
			}
		}
		d, err := batch.Read(ctx, page, id, limit)
		if err != nil || d.ID != id || len(d.Body) != 1 {
			t.Fatalf("tweet %s draft %+v err %v", id, d, err)
		}
	}
	if len(waits) != 2 || waits[0].IsZero() || !waits[1].IsZero() || time.Now().Before(waits[0]) {
		t.Fatalf("rate limit progress %v", waits)
	}
	if navigations.Load() != 3 || details.Load() != 1 || retries.Load() != 1 || page.ListenerCount("response") != 0 {
		t.Fatalf("timeline %d detail %d retries %d listeners %d", navigations.Load(), details.Load(), retries.Load(), page.ListenerCount("response"))
	}
	// The first page is older than the hint. Keep 101 and go straight to
	// the individual page for missing 103 without requesting another cursor.
	before := nextPages.Load()
	batch = (Platform{}).OpenBatch(poster, []string{"101", "103"}, site.PostRange{From: list[0].PublishedAt.Add(time.Second)})
	for _, id := range []string{"103", "101"} {
		if d, err := batch.Read(ctx, page, id, limit); err != nil || d.ID != id {
			t.Fatalf("bounded batch %s: %+v, %v", id, d, err)
		}
	}
	if nextPages.Load() != before || details.Load() != 2 {
		t.Fatalf("next page requests %d, detail reads %d", nextPages.Load()-before, details.Load())
	}
}
