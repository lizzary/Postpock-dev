package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Copy each flushed frame before returning control to the handler. The
// ResponseRecorder itself belongs to the handler until the stream ends.
type eventRecorder struct {
	*httptest.ResponseRecorder
	frames chan string
}

func (w *eventRecorder) Flush() {
	w.ResponseRecorder.Flush()
	w.frames <- w.Body.String()
	w.Body.Reset()
}

func (w *eventRecorder) next(t *testing.T) string {
	t.Helper()
	select {
	case frame, ok := <-w.frames:
		if !ok {
			t.Fatal("stream ended before next frame")
		}
		return frame
	case <-time.After(26 * time.Second):
		t.Fatal("no event within heartbeat interval")
		return ""
	}
}

func TestEventLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := accessAPI(t, t.TempDir())
		defer a.Access.Close()
		client := accessClient{api: a, addr: "127.0.0.1:5132"}
		open := func() *eventRecorder {
			r := httptest.NewRequest("GET", origin+"/api/events", nil)
			if client.cookie != nil {
				r.AddCookie(client.cookie)
			}
			r.Header.Set("Accept-Encoding", "gzip")
			w := &eventRecorder{httptest.NewRecorder(), make(chan string, 4)}
			go func() { defer close(w.frames); a.ServeHTTP(w, r) }()
			return w
		}
		initial := func(w *eventRecorder, want string) {
			t.Helper()
			if frame := w.next(t); !strings.HasPrefix(frame, "event: access\ndata: ") || !strings.Contains(frame, want) {
				t.Fatalf("stale access status: %s", frame)
			}
			if frame := w.next(t); frame != "event: tasks\ndata: []\n\n" {
				t.Fatalf("missing task snapshot: %s", frame)
			}
		}
		expired := func(w *eventRecorder) {
			t.Helper()
			if frame := w.next(t); !strings.Contains(frame, `"loginRequired":true`) {
				t.Fatalf("missing lock notification: %s", frame)
			}
			synctest.Wait()
			select {
			case _, ok := <-w.frames:
				if ok {
					t.Fatal("duplicate event for locked session")
				}
			default:
				t.Fatal("revoked session still connected")
			}
			if w.Code != 200 || !w.Flushed || w.Header().Get("Content-Type") != "text/event-stream" || w.Header().Get("Content-Encoding") != "" {
				t.Fatalf("bad stream headers: %v", w.Header())
			}
		}
		request(t, a, httptest.NewRequest("GET", origin+"/api/events", strings.NewReader("{}")), 400)
		anonymous := open()
		initial(anonymous, `"loginRequired":false`)
		client.call(t, "POST /api/setup", `{"password":"event-test"}`, 200)
		expired(anonymous)
		w := open()
		initial(w, `"loginRequired":false`)
		if frame := w.next(t); frame != ": heartbeat\n\n" {
			t.Fatal(frame)
		}
		client.call(t, "PUT /api/access/server", `{"enabled":true}`, 200)
		if frame := w.next(t); !strings.Contains(frame, `"serverEnabled":true`) {
			t.Fatal(frame)
		}
		client.call(t, "DELETE /api/session", "", 200)
		expired(w)
		request(t, a, httptest.NewRequest("GET", origin+"/api/events", nil), 401)
		client.call(t, "POST /api/session", `{"password":"event-test"}`, 200)
		w = open()
		initial(w, `"serverEnabled":true`)
		if err := a.Server().Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		select {
		case _, ok := <-w.frames:
			if ok {
				t.Fatal("unexpected shutdown frame")
			}
		default:
			t.Fatal("stream held open during shutdown")
		}
	})
}
