package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"postpock/internal/access"
	"postpock/internal/config"
	"postpock/internal/events"
	"postpock/internal/ingest"
	"postpock/internal/library"
	"postpock/internal/settings"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

// Access and recovery must remain available when the configured directory
// could not be opened. The full library routes run against SQLite in app.
type unavailable struct{}

func (unavailable) Status() (string, uint64, error) { return "", 0, workspace.ErrUnavailable }
func (unavailable) Acquire(context.Context) (*library.Service, *settings.Service, *ingest.Service, func(), error) {
	return nil, nil, nil, nil, workspace.ErrUnavailable
}
func (unavailable) Switch(context.Context, string) error { return workspace.ErrUnavailable }

func accessAPI(t *testing.T, dir string) *API {
	t.Helper()
	store, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var bus events.Bus
	s, err := access.New(store, func() { bus.Publish(events.Change{Topic: events.Access}) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	logger := slog.New(slog.DiscardHandler)
	return New(Options{Port: 6180, ProgramDir: dir, Access: s, Events: &bus, Databases: unavailable{}, Logger: logger, Tasks: tasks.New(2, &bus, logger)})
}

type accessClient struct {
	api    *API
	addr   string
	cookie *http.Cookie
}

func (c *accessClient) call(t *testing.T, route, body string, want int) accessStatus {
	t.Helper()
	const origin = "http://127.0.0.1:6180"
	method, path, _ := strings.Cut(route, " ")
	r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
	r.RemoteAddr = c.addr
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/json")
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	w := httptest.NewRecorder()
	c.api.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s: got %d, want %d: %s", route, w.Code, want, w.Body)
	}
	if want != 200 {
		var p struct {
			Code, Message string
			Fields        []string
			Data          struct{ RetryAfter int }
		}
		codes := map[int]string{400: "invalid", 401: "unauthorized", 409: "conflict", 429: "rateLimited"}
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.Code != codes[want] || p.Message == "" {
			t.Fatalf("%s: invalid error response: %s", route, w.Body)
		}
		if want == 400 && len(p.Fields) == 0 {
			t.Fatalf("%s: missing invalid field", route)
		}
		if n := p.Data.RetryAfter; want == 429 && (n < 1 || n > 30 || w.Header().Get("Retry-After") != strconv.Itoa(n)) {
			t.Fatalf("%s: missing retry delay: %s", route, w.Body)
		}
		return accessStatus{}
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name != cookieName || cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
			t.Fatalf("%s: unexpected session cookie attributes", route)
		}
		if cookie.MaxAge < 0 {
			c.cookie = nil
		} else {
			c.cookie = cookie
			if cookie.Value == "" || strings.Contains(w.Body.String(), cookie.Value) {
				t.Fatalf("%s: session cookie is empty or leaked in JSON", route)
			}
		}
	}
	var status accessStatus
	if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil || status.Addresses == nil {
		t.Fatalf("%s: malformed access status: %s", route, w.Body)
	}
	return status
}

func TestAccessHTTPSetupAndRestart(t *testing.T) {
	dir := t.TempDir()
	local := accessClient{api: accessAPI(t, dir), addr: "127.0.0.1:5000"}
	if got := local.call(t, "GET /api/access", "", 200); !got.Local || !got.FirstRun || got.PasswordEnabled {
		t.Fatalf("first run: %+v", got)
	}
	got := local.call(t, "POST /api/setup", `{"password":"test secret","serverEnabled":true,"mcpEnabled":true}`, 200)
	if got.FirstRun || got.LoginRequired || !got.PasswordEnabled || got.PasswordChangedAt == nil ||
		!got.ServerEnabled || got.ServerActive || !got.MCPEnabled || local.cookie == nil {
		t.Fatalf("setup: %+v", got)
	}
	local.call(t, "POST /api/setup", "{}", 409)
	remote := accessClient{api: local.api, addr: "192.0.2.1:1111", cookie: &http.Cookie{Name: cookieName, Value: "forged"}}
	if got := remote.call(t, "GET /api/access", "", 200); got.Local || !got.LoginRequired || (remote.cookie != nil && remote.cookie.Value != "forged") {
		t.Fatalf("anonymous access status: %+v", got)
	}
	for _, route := range []string{
		"PUT /api/access/password", "PUT /api/access/server", "PUT /api/access/mcp", "DELETE /api/session", "POST /api/setup",
	} {
		remote.call(t, route, "{}", 401)
	}
	local.api.Access.Close()
	local.api = accessAPI(t, dir)
	if got := local.call(t, "GET /api/access", "", 200); !got.LoginRequired || !got.ServerActive || !got.MCPEnabled || got.FirstRun {
		t.Fatalf("restart: %+v", got)
	}
	local.call(t, "PUT /api/access/server", `{"enabled":false}`, 401)
	local.call(t, "POST /api/session", `{"password":"test secret"}`, 200)
	if got := local.call(t, "PUT /api/access/server", `{"enabled":false}`, 200); got.ServerEnabled || !got.ServerActive {
		t.Fatalf("saved vs active server setting: %+v", got)
	}
	if got := local.call(t, "PUT /api/access/mcp", `{"enabled":false}`, 200); got.MCPEnabled {
		t.Fatal("MCP setting not saved")
	}
}

func TestAccessHTTPPasswordAndLock(t *testing.T) {
	a := accessClient{api: accessAPI(t, t.TempDir()), addr: "127.0.0.1:5000"}
	b := accessClient{api: a.api, addr: "192.0.2.1:1111"}
	if got := a.call(t, "POST /api/setup", "{}", 200); got.FirstRun || got.PasswordEnabled || got.ServerEnabled || got.MCPEnabled {
		t.Fatalf("setup without options: %+v", got)
	}
	a.call(t, "POST /api/session", `{"password":"pass"}`, 409)
	a.call(t, "PUT /api/access/password", `{"password":"pass"}`, 200)
	b.call(t, "POST /api/session", `{"password":"pass"}`, 200)
	if a.cookie == nil || b.cookie == nil || b.cookie.Value == a.cookie.Value {
		t.Fatal("devices did not get separate sessions")
	}
	a.call(t, "PUT /api/access/password", `{"password":"","currentPassword":"bad"}`, 401)
	a.call(t, "PUT /api/access/password", `{"password":"next","currentPassword":"pass"}`, 200)
	b.call(t, "PUT /api/access/mcp", `{"enabled":true}`, 401)
	stale := a
	if got := a.call(t, "DELETE /api/session", "", 200); !got.LoginRequired || a.cookie != nil {
		t.Fatalf("lock did not clear the cookie: %+v", got)
	}
	stale.call(t, "PUT /api/access/mcp", `{"enabled":true}`, 401)
	b.call(t, "POST /api/session", `{"password":"next"}`, 200)
	if got := b.call(t, "PUT /api/access/password", `{"password":"","currentPassword":"next"}`, 200); got.PasswordEnabled || b.cookie != nil {
		t.Fatalf("password not disabled: %+v", got)
	}
	a.call(t, "PUT /api/access/mcp", `{"enabled":true}`, 200)
}

func TestAccessHTTPValidation(t *testing.T) {
	c := accessClient{api: accessAPI(t, t.TempDir()), addr: "127.0.0.1:5000"}
	for _, tc := range []struct{ route, body string }{
		{"GET /api/access", "{}"},
		{"POST /api/session", "{}"},
		{"POST /api/session", `{"password":null}`},
		{"DELETE /api/session", `{"token":"unknown"}`},
		{"PUT /api/access/password", "{}"},
		{"PUT /api/access/password", `{"password":"abc"}`},
		{"PUT /api/access/password", `{"password":"valid","password":""}`},
		{"PUT /api/access/server", `{"enabled":"true"}`},
		{"PUT /api/access/server", `{"Enabled":true}`},
		{"PUT /api/access/mcp", "{}"},
		{"PUT /api/access/mcp", `{"enabled":true} {}`},
		{"POST /api/setup", `{"password":"abc"}`},
		{"POST /api/setup", `{"password":null}`},
		{"POST /api/setup", `{"serverEnabled":false,"unexpected":true}`},
	} {
		c.call(t, tc.route, tc.body, 400)
	}
	if got := c.call(t, "GET /api/access", "", 200); got.State != (access.State{FirstRun: true}) {
		t.Fatalf("invalid request changed state: %+v", got)
	}
}

func TestAccessHTTPRateLimit(t *testing.T) {
	c := accessClient{api: accessAPI(t, t.TempDir()), addr: "127.0.0.1:5000"}
	c.call(t, "POST /api/setup", `{"password":"pass"}`, 200)
	c.cookie = nil
	for range 4 {
		c.call(t, "POST /api/session", `{"password":"wrong"}`, 401)
	}
	c.addr = "127.0.0.1:5001"
	c.call(t, "POST /api/session", `{"password":"wrong"}`, 429)
	c.call(t, "POST /api/session", `{"password":"pass"}`, 429)
	c.addr = "192.0.2.1:1111"
	c.call(t, "POST /api/session", `{"password":"pass"}`, 200)
	if err := c.api.Access.ResetPassword(); err != nil {
		t.Fatal(err)
	}
	c.addr, c.cookie = "127.0.0.1:5000", nil
	c.call(t, "PUT /api/access/server", `{"enabled":true}`, 200)
}
