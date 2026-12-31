//go:build integration

package syncing

import (
	"cmp"
	"context"
	"database/sql"
	"net/url"
	"os"
	"sync/atomic"
	"testing"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/browser"
	"postpock/internal/config"
	"postpock/internal/connect"
	"postpock/internal/host"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

// Use the production connection manager and sync scheduler with an isolated
// fixture account. Only the responses to the browser's requests are simulated.
type xCheckDriver struct {
	*browser.Manager
	blocked     atomic.Int32
	headedReads atomic.Int32
}

func (d *xCheckDriver) Launch(ctx context.Context, choice, profile string, state []byte, headed bool) (browser.Session, error) {
	session, err := d.Manager.Launch(ctx, choice, profile, state, headed)
	if err != nil {
		return nil, err
	}
	return &xCheckBrowser{session, d, headed}, nil
}

type xCheckBrowser struct {
	browser.Session
	driver *xCheckDriver
	headed bool
}

func (s *xCheckBrowser) NewPage() (pw.Page, error) {
	page, err := s.Session.NewPage()
	if err != nil {
		return nil, err
	}
	if err = page.Route("**/*", s.serve); err != nil {
		_ = page.Close()
		return nil, err
	}
	return page, nil
}

func (s *xCheckBrowser) serve(route pw.Route) {
	u, err := url.Parse(route.Request().URL())
	if err != nil || u.Hostname() != "x.com" {
		_ = route.Abort()
		return
	}
	opts := pw.RouteFulfillOptions{ContentType: pw.String("text/html")}
	switch u.Path {
	case "/home":
		opts.Body = `<a data-testid="AppTabBar_Profile_Link" href="/tester">Me</a>
        <button data-testid="SideNav_AccountSwitcher_Button">Account</button>
        <script>fetch("/i/api/graphql/fixture/HomeTimeline")</script>`
	case "/i/api/graphql/fixture/HomeTimeline":
		opts.ContentType, opts.Body = pw.String("application/json"), `{"data":{"home":{}}}`
	case "/artist":
		// The first four headless reads fail, then the headed layout
		// provides only a numeric timeline owner, no profile request.
		if !s.headed && s.driver.blocked.Load() < 4 {
			s.driver.blocked.Add(1)
			opts.Status, opts.Body = pw.Int(403), ""
			break
		}
		if s.headed {
			s.driver.headedReads.Add(1)
		}
		opts.Body = `<script type="application/json">{"data":{"user_result_by_screen_name":{"result":{
           "rest_id":"5","posts_timeline":{"instructions":[{"entries":[
           {"content":{"itemContent":{"tweet_results":{"result":{"rest_id":"101","legacy":{
           "user_id_str":"5","created_at":"Wed Nov 12 15:43:21 +0000 2025","full_text":"Fixture post"
           }}}}}},{"content":{"cursorType":"Bottom","value":"0|end"}}]}]}
        }}}}</script>`
	default:
		_ = route.Abort()
		return
	}
	_ = route.Fulfill(opts)
}

func TestXProductionCheckAndSync(t *testing.T) {
	dir := os.Getenv("POSTPOCK_TEST_PROGRAM_DIR")
	if dir == "" {
		t.Skip("set POSTPOCK_TEST_PROGRAM_DIR to a prepared program directory")
	}
	if !browser.DriverInstalled(dir) {
		t.Fatal("missing browser driver")
	}
	ctx := t.Context()
	f := &fixture{dir: t.TempDir(), id: "author_01ARZ3NDEKTSV4RRFFQ69G5FAV"}
	f.open(t)
	t.Cleanup(f.close)
	_, err := f.lib.SaveAuthor(ctx, f.id, true, library.AuthorInput{Handle: new("artist"), PlatformID: new("x"), Name: new("Local name")}, nil)
	must(t, err)
	state, err := host.Protect([]byte(`{"cookies":[{"domain":".x.com","name":"fixture","value":"mock","path":"/","secure":true,"expires":-1,"sameSite":"Lax"}]}`))
	must(t, err)
	must(t, f.db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO connections(platform_id,account,session)
           SELECT pk,'{"id":"42","handle":"tester"}',? FROM platforms WHERE id='x'`, state); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO account_authors(platform_id,remote_id,handle,name,profile)
           SELECT pk,'5','ARTIST','Artist','{}' FROM platforms WHERE id='x'`)
		return err
	}))
	var cfg config.Config
	cfg.Browser.Choice = cmp.Or(os.Getenv("POSTPOCK_TEST_BROWSER"), "chrome")
	driver := &xCheckDriver{Manager: browser.New(dir, cfg)}
	conns, err := connect.New(ctx, f.db, f.root, f.gate, f.bus, driver, f.log)
	must(t, err)
	t.Cleanup(conns.Close)
	f.Platforms = NewPlatforms(f.prefs, conns)
	expect(t, f.check(t), tasks.Done, "unsynced", 1)
	if driver.blocked.Load() != 4 || driver.headedReads.Load() != 2 {
		t.Fatalf("expected four failed headless reads and headed profile + list, got %d and %d", driver.blocked.Load(), driver.headedReads.Load())
	}
	var remoteID, name string
	must(t, f.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT remote_id,name FROM authors WHERE id=?", f.id).Scan(&remoteID, &name)
	}))
	if remoteID != "5" || name != "Local name" {
		t.Fatalf("unexpected identity or name %q, %q", remoteID, name)
	}
	v, err := f.Submit(ctx, []Selection{{AuthorID: f.id, RemoteID: "101"}}, false)
	must(t, err)
	expect(t, f.await(t, v.TaskIDs[0]), tasks.Done, "saved", 1)
	expect(t, f.check(t), tasks.Done, "synced", 1)
	if post := f.post(t); post.Body.Text() != "Fixture post" || post.AuthorID != f.id {
		t.Fatal("saved the wrong article")
	}
}
