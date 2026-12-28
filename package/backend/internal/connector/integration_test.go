//go:build integration

package connector

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"
)

// 浏览器只接收本地测试页面。拦截所有请求，同时将代理指向不可用端口。
func TestPlatformPages(t *testing.T) {
	driver, err := pw.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Stop()
	b, err := driver.Chromium.Launch(pw.BrowserTypeLaunchOptions{
		Channel:  pw.String(cmp.Or(os.Getenv("POSTPOCK_TEST_BROWSER"), "chrome")),
		Headless: pw.Bool(true), ChromiumSandbox: pw.Bool(true), Proxy: &pw.Proxy{Server: "http://127.0.0.1:1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, tc := range []struct {
		platform  string
		alternate bool
		status    int
		want      error
	}{
		{"fanbox", false, 200, nil}, {"x", false, 200, nil}, {"x", true, 200, nil},
		{"x", false, 403, ErrChallenge}, {"x", true, 429, ErrRateLimited}, {"fanbox", false, 401, ErrSignedOut},
		{"fanbox", false, 408, ErrNetwork},
	} {
		t.Run(fmt.Sprintf("%s/alternate=%t/%d", tc.platform, tc.alternate, tc.status), func(t *testing.T) {
			platform, _ := Lookup(tc.platform)
			page, err := b.NewPage()
			if err != nil {
				t.Fatal(err)
			}
			defer page.Close()
			if err := page.Route("**/*", func(route pw.Route) { serveFixture(route, tc.alternate, tc.status) }); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			me, err := platform.Account(ctx, page)
			var list []Author
			var counts []int
			if err == nil {
				list, err = platform.Authors(ctx, page, &me, func(n int) { counts = append(counts, n) })
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if tc.want != nil {
				if list != nil {
					t.Fatal("partial list returned")
				}
				return
			}
			if me.ID != "42" || len(list) != 2 || !slices.Equal(counts, []int{1, 2}) || list[0].ID != "1" || list[1].ID != "2" {
				t.Fatalf("account=%+v authors=%+v progress=%v", me, list, counts)
			}
			if tc.platform == "fanbox" && (!list[0].Supporting || !list[0].Following) {
				t.Fatal("did not merge Fanbox relations")
			}
			profile, err := platform.Profile(ctx, page, "alice")
			if err != nil || profile.ID != "1" || profile.Name != "Alice" || profile.Bio != "bio" || profile.AvatarURL == "" || profile.HeaderURL == "" {
				t.Fatalf("profile=%+v err=%v", profile, err)
			}
			if n := page.ListenerCount("response"); n != 0 {
				t.Fatalf("%d stale response listeners", n)
			}
		})
	}
}

func serveFixture(route pw.Route, alternate bool, status int) {
	r := route.Request()
	u, _ := url.Parse(r.URL())
	if r.IsNavigationRequest() {
		switch status {
		case 403, 401:
			_ = route.Fulfill(pw.RouteFulfillOptions{Status: pw.Int(status), Body: ""})
			return
		case 408:
			_ = route.Abort("timedout")
			return
		}
	}
	opts := pw.RouteFulfillOptions{ContentType: pw.String("application/json")}
	html := func(source string) {
		opts.ContentType = pw.String("text/html")
		opts.Body = source
	}
	switch u.Hostname() {
	case "www.fanbox.cc":
		html(`<meta name="metadata" content='{"context":{"user":{"userId":"42","name":"tester"}},"urlContext":{"user":{"isLoggedIn":true}}}'>`)
	case "api.fanbox.cc":
		opts.Headers = map[string]string{"access-control-allow-origin": "https://www.fanbox.cc", "access-control-allow-credentials": "true"}
		switch u.Path {
		case "/creator.listFollowing":
			opts.Body = `{"body":[{"creatorId":"alice","user":{"userId":"1","name":"Alice"}}]}`
		case "/plan.listSupporting":
			opts.Body = `{"body":{"plans":[{"creatorId":"alice"},{"creatorId":"bob","user":{"userId":2}}]}}`
		case "/creator.get":
			opts.Body = `{"body":{"creator":{"creatorId":"alice","user":{"userId":"1","name":"Alice","iconUrl":"https://i.pximg.net/icon.jpg"},"description":"bio","coverImageUrl":"https://downloads.fanbox.cc/banner.jpeg"}}}`
		}
	case "x.com", "api.x.com":
		if u.Hostname() == "api.x.com" {
			opts.Headers = map[string]string{"access-control-allow-origin": "https://x.com", "access-control-allow-credentials": "true"}
		}
		switch u.Path {
		case "/home":
			if alternate {
				html(alternateHome)
			} else {
				html(`<a href="/tester" data-testid="AppTabBar_Profile_Link">Me</a><button data-testid="SideNav_AccountSwitcher_Button">switch</button>
				<script>fetch("/i/api/graphql/sample/HomeLatestTimeline")</script>`)
			}
		case "/i/api/graphql/sample/HomeLatestTimeline", "/graphql/sample/HomeTimeline":
			opts.Body = `{"data":{"home":{}}}`
		case "/tester/following":
			if !alternate {
				html(`<body style="height:6500px"><script>
				const endpoint = "/i/api/graphql/sample/Following"
				fetch(endpoint+"?variables="+encodeURIComponent(JSON.stringify({userId:"42"})))
				addEventListener("scroll",()=>fetch(endpoint,{method:"POST",headers:{"Content-Type":"application/json"},
					body:JSON.stringify({variables:{userId:"42",cursor:"more"}})}),{once:true})
				</script>`)
			}
		case "/graphql/sample/followingQuery", "/i/api/graphql/sample/Following":
			id, cursor := "1", "more"
			if r.Method() == "POST" || strings.Contains(u.Query().Get("variables"), "more") {
				id, cursor = "2", "0|end"
				if status == 429 {
					opts.Status = pw.Int(429)
				}
			}
			body := fmt.Sprintf(`{"timeline":{"instructions":[{"entries":[
				{"content":{"itemContent":{"user_results":{"result":{"rest_id":"%s","core":{"screen_name":"artist%s"}}}}}},
				{"content":{"cursor_type":"Bottom","value":"%s"}}]}]}}`, id, id, cursor)
			if alternate {
				opts.Body = `{"data":{"user_result_by_screen_name":{"result":{"id":"VXNlcjo0Mg==","following_timeline":` + body + `}}}}`
			} else {
				opts.Body = `{"data":{"user":{"result":{"rest_id":"42","timeline":` + body + `}}}}`
			}
		case "/alice":
			html(`<script>fetch("/i/api/graphql/sample/UserByScreenName")</script>`)
		case "/i/api/graphql/sample/UserByScreenName":
			opts.Body = `{"data":{"user":{"result":{"rest_id":"1","core":{"name":"Alice","screen_name":"alice"},"avatar":{"image_url":"https://pbs.twimg.com/icon.jpg"},"legacy":{"profile_banner_url":"https://pbs.twimg.com/banner","description":"bio"}}}}}`
		}
	}
	if opts.Body == nil {
		_ = route.Abort()
		return
	}
	_ = route.Fulfill(opts)
}

const alternateHome = `<meta charset="utf-8"><main><a href="/wrong" aria-label="个人资料">Wrong</a></main>
<nav><a href="/home">Home</a><a href="/tester" aria-label="个人资料">Me</a></nav>
<script>
const api = "https://api.x.com/graphql/sample/"
const main = document.querySelector("main")
fetch(api+"HomeTimeline",{method:"POST",credentials:"include"})
document.querySelector("nav a[href='/tester']").onclick = e => {
	e.preventDefault()
	history.pushState(null,"","/tester")
	main.innerHTML = '<a href="/tester/following">Following</a>'
	main.firstChild.onclick = e => {
		e.preventDefault()
		history.pushState(null,"","/tester/following")
		main.style.height = "6500px"
		const load = cursor => fetch(api+"followingQuery?variables="+encodeURIComponent(
			JSON.stringify({screenName:"tester",cursor})), {credentials:"include"})
		load(null)
		addEventListener("scroll",()=>load("more"),{once:true})
	}
}
</script>`
