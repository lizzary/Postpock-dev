//go:build integration

package browser

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"postpock/internal/config"
)

// Opt in with POSTPOCK_TEST_INSTALL=1 for a clean install, or point
// POSTPOCK_TEST_PROGRAM_DIR at a directory containing a prepared driver.
func TestBrowserHandoff(t *testing.T) {
	var cfg config.Config
	cfg.Browser.Choice = os.Getenv("POSTPOCK_TEST_BROWSER")
	if cfg.Browser.Choice == "" {
		cfg.Browser.Choice = "auto"
	}
	dir := os.Getenv("POSTPOCK_TEST_PROGRAM_DIR")
	fresh := os.Getenv("POSTPOCK_TEST_INSTALL") == "1"
	if fresh {
		dir = t.TempDir()
		cfg.Sources.NPM = "https://registry.npmjs.org"
		cfg.Sources.Node = "https://nodejs.org/dist"
	} else if dir == "" {
		t.Skip("set POSTPOCK_TEST_PROGRAM_DIR or POSTPOCK_TEST_INSTALL")
	}
	m := New(dir, cfg)
	if !fresh && !installed(m.dir) {
		t.Fatal("driver missing from POSTPOCK_TEST_PROGRAM_DIR")
	}
	choice, err := m.Choose("")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("browser %s", choice)
	var bytes, size int64
	if err := m.Prepare(t.Context(), func(now, total int64) {
		if now < bytes || total != 0 && now > total {
			t.Errorf("invalid download progress: %d/%d", now, total)
		}
		bytes, size = now, total
	}); err != nil {
		t.Fatal(err)
	}
	if fresh && (bytes == 0 || bytes != size) {
		t.Fatalf("incomplete download: %d/%d", bytes, size)
	}
	if err := m.Prepare(t.Context(), func(int64, int64) { t.Error("unexpected second download") }); err != nil {
		t.Fatal(err)
	}

	ready := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/login":
			http.SetCookie(w, &http.Cookie{Name: "handoff", Value: "ok", MaxAge: 300, Path: "/", HttpOnly: true})
			fmt.Fprint(w, `<script>localStorage.setItem("marker","saved");fetch('/ready')</script>PostPock test`)
		case "/ready":
			select {
			case ready <- struct{}{}:
			default:
			}
		case "/check":
			if cookie, err := r.Cookie("handoff"); err == nil && cookie.Value == "ok" {
				fmt.Fprint(w, `<script>document.title=localStorage.getItem("marker")</script>`)
			}
		}
	}))
	defer server.Close()
	profile := filepath.Join(t.TempDir(), "专用登录目录")
	if err := os.Mkdir(profile, 0700); err != nil {
		t.Fatal(err)
	}
	w, err := m.Open(choice, profile, server.URL+"/login")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	select {
	case <-ready:
	case <-w.Done():
		t.Fatal("window closed before login")
	case <-time.After(20 * time.Second):
		t.Fatal("login timed out")
	}
	w.Close()
	select {
	case <-w.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("dedicated browser process did not exit")
	}

	check := func(profile string, state []byte, headed bool) []byte {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		writer := log.Writer()
		s, err := m.Launch(ctx, choice, profile, state, headed)
		cancel()
		if err != nil {
			t.Fatalf("headed=%v: %v", headed, err)
		}
		defer s.Close()
		if log.Writer() != writer {
			t.Fatal("launch redirected standard logging")
		}
		p, err := s.NewPage()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Goto(server.URL + "/check"); err != nil {
			t.Fatal(err)
		}
		if title, err := p.Title(); err != nil || title != "saved" {
			t.Fatalf("failed to transfer cookie/local storage (headed=%v): %v", headed, err)
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
		state, err = s.State()
		if err != nil || len(state) == 0 {
			t.Fatalf("read state: %v", err)
		}
		return state
	}
	// X can need a second, headed handoff with the original profile. Subsequent
	// refreshes must work in either mode without retaining that directory.
	check(profile, nil, false)
	state := check(profile, nil, true)
	if err := os.RemoveAll(profile); err != nil {
		t.Fatalf("profile still in use: %v", err)
	}
	check("", state, false)
	check("", state, true)

	// A canceled sign-in can race the first appearance of a native window.
	early, err := m.Open(choice, t.TempDir(), server.URL+"/login")
	if err != nil {
		t.Fatal(err)
	}
	early.Close()
	select {
	case <-early.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("canceled window did not exit")
	}
}
