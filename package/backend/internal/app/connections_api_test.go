package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"postpock/internal/browser"
	"postpock/internal/connect"
	"postpock/internal/host"
)

// Stop at the boundary to the real browser. HTTP, events, login handoff,
// encryption and the database are exercised together without a live account.
type connectionDriver struct {
	windows  chan *connectionWindow
	restored chan bool
}

type connectionWindow struct {
	done chan struct{}
	once sync.Once
}

func (w *connectionWindow) Done() <-chan struct{} { return w.done }
func (w *connectionWindow) Close()                { w.once.Do(func() { close(w.done) }) }

func (d *connectionDriver) Choose(string) (string, error) { return "chrome", nil }
func (d *connectionDriver) Prepare(ctx context.Context, progress func(int64, int64)) error {
	progress(10, 10)
	return ctx.Err()
}
func (d *connectionDriver) Open(string, string, string) (browser.Window, error) {
	w := &connectionWindow{done: make(chan struct{})}
	d.windows <- w
	return w, nil
}
func (d *connectionDriver) Launch(_ context.Context, _ string, profile string, state []byte, _ bool) (browser.Session, error) {
	d.restored <- profile == "" && bytes.Contains(state, []byte("private-login-token"))
	return nil, errors.New("browser error containing private-login-token")
}

func (d *connectionDriver) checkLaunch(t *testing.T, wantRestored bool) {
	t.Helper()
	select {
	case restored := <-d.restored:
		if restored != wantRestored {
			t.Fatalf("restored previous session = %v, want %v", restored, wantRestored)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("verification browser not launched")
	}
}

func connectionClient(t *testing.T) (*libraryClient, *connectionDriver) {
	t.Helper()
	c := client(t)
	m := c.dbs
	db := m.active

	sealed, err := host.Protect([]byte(`{"cookies":[{"domain":".x.com","name":"sid","value":"private-login-token"}],"origins":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	err = db.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO connections(platform_id,account,browser,session,invalid) VALUES
            (1,'{"id":"50","name":"Expired"}','msedge',NULL,1),
            (2,'{"id":"75","name":"Reader"}','chrome',?,0);
            INSERT INTO account_authors(platform_id,remote_id,handle,name,profile)
            VALUES(2,'101','artist','Creator','{"following":true}');`, sealed)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	d := &connectionDriver{windows: make(chan *connectionWindow, 4), restored: make(chan bool, 4)}
	service, err := connect.New(t.Context(), db.db, db.dir.Root, db.gate, db.bus, d, m.log)
	if err != nil {
		t.Fatal(err)
	}
	m.bindConnections(db, service)
	db.bindSync(m.platforms)
	return c, d
}

func connectionStream(t *testing.T, c *libraryClient) func(string, string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	req := httptest.NewRequestWithContext(ctx, "GET", testOrigin+"/api/events", nil)
	w := &streamRecorder{httptest.NewRecorder(), make(chan string, 64)}
	done := make(chan struct{})
	go func() { defer close(done); c.ServeHTTP(w, req) }()
	t.Cleanup(func() { cancel(); <-done })
	return func(topic, fragment string) {
		t.Helper()
		timeout := time.After(5 * time.Second)
		for {
			select {
			case frame := <-w.frames:
				if strings.Contains(frame, "private-login-token") {
					t.Fatal("browser data in event stream")
				}
				if strings.HasPrefix(frame, "event: "+topic+"\ndata: ") && strings.Contains(frame, fragment) {
					return
				}
			case <-timeout:
				t.Fatalf("missing event %s containing %s", topic, fragment)
			}
		}
	}
}

func (d *connectionDriver) checkClosed(t *testing.T) {
	t.Helper()
	select {
	case w := <-d.windows:
		select {
		case <-w.done:
		case <-time.After(5 * time.Second):
			t.Fatal("login window did not close")
		}
	default:
		t.Fatal("login window never opened")
	}
}

func TestConnectionsAPI(t *testing.T) {
	c, d := connectionClient(t)
	event := connectionStream(t, c)
	event("connections", `"name":"Reader"`)
	data := c.call(t, "GET connections", "", 200, `"state":"expired"`, `"state":"connected"`, `"authorCount":1`)
	var status []connect.Status
	if err := json.Unmarshal([]byte(data), &status); err != nil || len(status) != 2 || strings.Contains(data, "private-login-token") {
		t.Fatalf("unexpected initial connection status: %v", err)
	}
	c.call(t, "POST connections/fanbox/authors/refresh", "", 409, `"code":"connectionExpired"`)
	c.call(t, "GET connections/x/authors", "", 200, `"id":"101"`, `"following":true`, `"inLibrary":false`)
	c.call(t, "POST connections/x/authors/add", `{"ids":["unknown"]}`, 400, `"fields":["ids"]`)
	added := c.call(t, "POST connections/x/authors/add", `{"ids":["101"]}`, 200)
	var ids []string
	if err := json.Unmarshal([]byte(added), &ids); err != nil || len(ids) != 1 || !strings.HasPrefix(ids[0], "author_") {
		t.Fatalf("expected local author ID: %s", added)
	}
	event("library", ids[0])
	c.call(t, "GET authors/"+ids[0], "", 200, `"handle":"artist"`, `"name":"Creator"`)
	c.call(t, "GET connections/x/authors", "", 200, `"inLibrary":true`, ids[0])

	c.call(t, "POST connections/x/sign-in/continue", "", 409, `"code":"conflict"`)
	c.call(t, "POST connections/x/sign-in", "", 202, `"windowOnServer":true`)
	event("connections", `"stage":"waiting"`)
	c.call(t, "POST connections/x/authors/refresh", "", 409)
	c.call(t, "DELETE connections/x/sign-in", "", 200)
	event("connections", `"authorCount":1,"progress":null`)
	d.checkClosed(t)
	c.call(t, "DELETE connections/x/sign-in", "", 409)
	c.call(t, "POST connections/x/sign-in", "", 202)
	event("connections", `"stage":"waiting"`)
	c.call(t, "POST connections/x/sign-in/continue", "", 202)
	event("connections", `"error":"browserWindow"`)
	d.checkClosed(t)
	d.checkLaunch(t, false)
	c.call(t, "POST connections/x/authors/refresh", "", 202)
	d.checkLaunch(t, true)
	event("connections", `"error":"browserWindow"`)
	data = c.call(t, "GET connections", "", 200, `"state":"connected"`, `"authorCount":1`)
	if strings.Contains(data, "private-login-token") {
		t.Fatal("browser error or cookie leaked")
	}
	c.call(t, "DELETE connections/x", "", 200)
	event("connections", `"state":"disconnected"`)
	c.call(t, "GET connections/x/authors", "", 409, `"code":"notConnected"`)
	c.call(t, "POST connections/x/authors/refresh", "", 409, `"code":"notConnected"`)
	c.call(t, "GET authors/"+ids[0], "", 200, `"name":"Creator"`)
}

func TestConnectionsAPIDeletePlatformAndSwitch(t *testing.T) {
	c, d := connectionClient(t)
	event := connectionStream(t, c)
	event("connections", `"name":"Reader"`)
	c.call(t, "POST connections/x/sign-in", "", 202)
	event("connections", `"stage":"waiting"`)
	c.call(t, "DELETE platforms/x", "", 200)
	event("connections", `"state":"disconnected"`)
	d.checkClosed(t)
	c.call(t, "GET connections/x/authors", "", 409)
	c.call(t, "POST connections/fanbox/sign-in", "", 202)
	event("connections", `"stage":"waiting"`)
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "other")), 200)
	event("reset", "{}")
	event("connections", `"state":"disconnected"`)
	d.checkClosed(t)
	data := c.call(t, "GET connections", "", 200)
	if strings.Count(data, `"state":"disconnected"`) != 2 || strings.Count(data, `"progress":null`) != 2 {
		t.Fatalf("previous library leaked into new one: %s", data)
	}
}

func TestConnectionsAPIValidationAndAccess(t *testing.T) {
	c, _ := connectionClient(t)
	routes := []string{
		"GET connections", "POST connections/x/sign-in", "POST connections/x/sign-in/continue",
		"DELETE connections/x/sign-in", "DELETE connections/x", "GET connections/x/authors",
		"POST connections/x/authors/refresh", "POST connections/x/authors/add",
	}
	for _, route := range routes {
		c.call(t, route, `{"unknown":true}`, 400, `"code":"invalid"`)
		if route != "GET connections" {
			body := ""
			if strings.HasSuffix(route, "/add") {
				body = `{"ids":["1"]}`
			}
			c.call(t, strings.Replace(route, "/x", "/fantia", 1), body, 404, `"code":"notFound"`)
		}
	}
	r := httptest.NewRequest("POST", testOrigin+"/api/connections/x/sign-in", nil)
	r.Header.Set("Origin", "https://other.example")
	w := httptest.NewRecorder()
	c.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("cross-origin sign-in returned %d", w.Code)
	}
	if _, err := c.Access.Setup("", "protection", false, false); err != nil {
		t.Fatal(err)
	}
	for _, route := range routes {
		c.call(t, route, "", 401, `"code":"unauthorized"`)
	}
}
