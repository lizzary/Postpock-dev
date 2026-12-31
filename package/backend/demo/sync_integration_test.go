//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector"
	"postpock/internal/syncing"
)

// The browser is routed locally. The file channel must never reach the network either.
type fixtureImage struct {
	data  []byte
	count atomic.Int32
}

func (img *fixtureImage) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() != "pbs.twimg.com" || r.URL.Path != "/media/demo" || r.URL.Query().Get("name") != "orig" {
		return nil, errors.New("unexpected file request")
	}
	img.count.Add(1)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/png"}},
		Body: io.NopCloser(bytes.NewReader(img.data)), ContentLength: int64(len(img.data))}, nil
}

func xArticleFixture(route pw.Route, broken bool) {
	u, _ := url.Parse(route.Request().URL())
	switch u.Path {
	case "/artist":
		// No profile request and no display name. Only the author ID on the
		// first timeline page can confirm the selected roster entry.
		first, _ := json.Marshal(`{"data":{"user_result_by_screen_name":{"result":{
			"rest_id":"1",
			"profile_user_originals_timeline":{"timeline":{"instructions":[{"entries":[
				{"content":{"itemContent":{"tweet_results":{"result":{"rest_id":"102","legacy":{
					"user_id_str":"1","created_at":"Wed Nov 12 15:43:21 +0000 2025","full_text":"leave this one alone"
				}}}}}},
				{"content":{"cursor_type":"Bottom","value":"next"}}
			]}]}}
		}}}}`)
		page := `<script>const initial={value:` + string(first) + `}</script>
			<main style="height:90vh;overflow:auto"><div style="height:8000px"></div></main>
			<script>
				document.querySelector('main').addEventListener("scroll", () => fetch(
					"/i/api/graphql/demo/UserTweets?variables=" + encodeURIComponent(JSON.stringify({userId:"1",cursor:"next"}))
				), {once:true})
			</script>`
		_ = route.Fulfill(pw.RouteFulfillOptions{ContentType: pw.String("text/html"), Body: page})
	case "/i/api/graphql/demo/UserTweets":
		owner := "1"
		if broken {
			owner = "2"
		}
		next := fmt.Sprintf(`{"data":{"user":{"result":{"rest_id":"%s","timeline_v2":{"timeline":{"instructions":[{"entries":[
			{"content":{"itemContent":{"tweet_results":{"result":{"rest_id":"101","legacy":{
				"user_id_str":"1","created_at":"Tue Nov 11 15:43:21 +0000 2025","full_text":"saved title\nsaved body",
				"extended_entities":{"media":[{"type":"photo","id_str":"7","media_url_https":"https://pbs.twimg.com/media/demo.png"}]}
			}}}}}},
			{"content":{"cursorType":"Bottom","value":"0|end"}}
		]}]}}}}}}`, owner)
		_ = route.Fulfill(pw.RouteFulfillOptions{ContentType: pw.String("application/json"), Body: next})
	default:
		fixture(route, 0, false)
	}
}

func TestBrowserXSync(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	b, err := findBrowser(firstNonempty(os.Getenv("POSTPOCK_TEST_BROWSER"), "auto"), "http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	b.headed = os.Getenv("POSTPOCK_TEST_HEADED") == "1"
	driver, err := pw.Run(driverOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Stop()
	s := testStore(t)
	var broken atomic.Bool
	open := func(previous *connection) (pw.BrowserContext, func()) {
		profile := ""
		if previous == nil {
			profile = t.TempDir()
		}
		bc, closeBrowser, err := b.open(driver, profile, previous)
		if err != nil {
			t.Fatal(err)
		}
		if err = bc.Route("**/*", func(r pw.Route) { xArticleFixture(r, broken.Load()) }); err != nil {
			closeBrowser()
			t.Fatal(err)
		}
		return bc, closeBrowser
	}
	func() {
		bc, closeBrowser := open(nil)
		defer closeBrowser()
		if err := bc.AddCookies([]pw.OptionalCookie{{Name: "demo", Value: "fixture", Domain: pw.String(".x.com"), Path: pw.String("/"), Secure: pw.Bool(true)}}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.collect(ctx, bc, platforms[1], b.name, nil, t.Logf); err != nil {
			t.Fatal(err)
		}
	}()
	row, err := s.load("x")
	if err != nil || row == nil || len(row.Authors) != 2 {
		t.Fatalf("login: %v", err)
	}
	bc, closeBrowser := open(row)
	defer closeBrowser()
	var pic bytes.Buffer
	if err = png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	img := &fixtureImage{data: pic.Bytes()}
	old := http.DefaultTransport
	http.DefaultTransport = img
	defer func() { http.DefaultTransport = old }()
	x, _ := connector.Lookup("x")
	session := &articleSession{Platform: x, store: s, previous: row, target: row.Authors[0], bc: bc}
	dir := t.TempDir()
	err = withArticleLibrary(ctx, articleDir(dir, row.Account.ID), session, func(l *articleLibrary) error {
		id, err := l.authorID(ctx, session.target, true)
		if err != nil {
			return err
		}
		check := func() error {
			job, err := l.syncer.Checks(ctx, syncing.Scope{AuthorIDs: []string{id}})
			return l.wait(ctx, job, err)
		}
		items := func(status string) []syncing.Item {
			t.Helper()
			got, err := l.checklist(ctx, id)
			if err != nil || len(got) != 2 || got[0].RemoteID != "102" || got[0].Status != "unsynced" ||
				got[1].RemoteID != "101" || got[1].Status != status {
				t.Fatalf("expected unsynced, %s: %+v (%v)", status, got, err)
			}
			return got
		}
		if err := check(); err != nil {
			return err
		}
		list := items("unsynced")
		if img.count.Load() != 0 || list[1].PostID != nil {
			t.Fatal("checking the timeline downloaded article content")
		}
		c := console{lines: readInput(strings.NewReader("2\n"))}
		if err = c.browsePosts(ctx, l, id, list, true); err != nil {
			return err
		}
		if err = check(); err != nil {
			return err
		}
		saved := items("synced")[1]
		if saved.PostID == nil || img.count.Load() != 1 {
			t.Fatal("selected article or image missing")
		}
		post, err := l.lib.Post(ctx, *saved.PostID)
		if err != nil || post.Body.Text() != "saved title\nsaved body" || len(post.Files) != 1 {
			t.Fatalf("saved article: %+v (%v)", post, err)
		}
		file, _, err := l.lib.OpenFile(ctx, post.Files[0].ID)
		if err != nil {
			return err
		}
		defer file.Close()
		if data, err := io.ReadAll(file); err != nil || !bytes.Equal(data, img.data) {
			t.Fatalf("saved image does not match: %v", err)
		}

		// A mismatched second-page owner cannot truncate the last good checklist.
		broken.Store(true)
		if err = check(); err == nil || !strings.Contains(err.Error(), "incomplete") {
			t.Fatalf("bad pagination: %v", err)
		}
		items("synced")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = (console{dir: dir, store: s}).articles(ctx, "posts", []string{"@artist", "101"}); err != nil {
		t.Fatalf("reopening saved post: %v", err)
	}
}
