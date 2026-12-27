package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"

	"postpock/internal/tasks"
)

func TestTaskAPI(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := accessAPI(t, t.TempDir())
		defer a.Access.Close()
		defer a.Tasks.Shutdown(t.Context())
		call := func(method, path, body string, status int) string {
			t.Helper()
			r := httptest.NewRequest(method, origin+"/api/tasks"+path, strings.NewReader(body))
			r.Header.Set("Origin", origin)
			return request(t, a, r, status).Body.String()
		}
		list := func() []tasks.View {
			t.Helper()
			var out []tasks.View
			if err := json.Unmarshal([]byte(call("GET", "", "", 200)), &out); err != nil || out == nil {
				t.Fatalf("task list: %v", err)
			}
			return out
		}
		if len(list()) != 0 {
			t.Fatal("tasks at service start")
		}
		id, err := a.Tasks.Submit(tasks.Job{Type: "ingest", Unit: "files", AuthorID: "author_a", PostID: "post_1", Run: func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
			task.Progress("extracting", 1, 2)
			<-ctx.Done()
			return nil, ctx.Err()
		}})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		cancel := "/" + id + "/cancel"
		call("GET", "?unknown=1", "", 400)
		call("POST", cancel, `{"force":true}`, 400)
		call("POST", "/missing/cancel", "", 404)
		if got := list(); len(got) != 1 || got[0].ID != id || got[0].Done != 1 || got[0].Total != 2 || got[0].State != tasks.Active {
			t.Fatalf("active task: %+v", got)
		}
		call("POST", cancel, "", 200)
		synctest.Wait()
		call("POST", cancel, "{}", 409)
		call("DELETE", "/history", `{"all":true}`, 400)
		if got := list(); len(got) != 1 || got[0].State != tasks.Canceled || got[0].Finished == nil {
			t.Fatalf("canceled task: %+v", got)
		}
		call("DELETE", "/history", "", 200)
		if len(list()) != 0 {
			t.Fatal("history not cleared")
		}
		call("POST", cancel, "", 404)

		client := accessClient{api: a, addr: "127.0.0.1:10000"}
		client.call(t, "POST /api/setup", `{"password":"tasks-test"}`, 200)
		call("GET", "", "", 401)
		call("POST", cancel, "", 401)
		call("DELETE", "/history", "", 401)
	})
}

func TestTaskEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := accessAPI(t, t.TempDir())
		defer a.Access.Close()
		defer a.Tasks.Shutdown(t.Context())
		started := make(chan *tasks.Task, 1)
		finish := make(chan struct{}, 1)
		defer close(finish)
		id, err := a.Tasks.Submit(tasks.Job{Type: "ingest", Unit: "files", Total: 2,
			Run: func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
				started <- task
				<-finish
				return tasks.Result{"saved": 1}, nil
			}})
		if err != nil {
			t.Fatal(err)
		}
		task := <-started
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r := httptest.NewRequestWithContext(ctx, "GET", origin+"/api/events", nil)
		w := &eventRecorder{httptest.NewRecorder(), make(chan string, 8)}
		go func() { defer close(w.frames); a.ServeHTTP(w, r) }()
		if access := w.next(t); !strings.HasPrefix(access, "event: access") {
			t.Fatalf("expected access, got %s", access)
		}
		check := func(fragment string) {
			t.Helper()
			frame := w.next(t)
			if !strings.HasPrefix(frame, "event: tasks\ndata: [") || !strings.Contains(frame, id) || !strings.Contains(frame, fragment) {
				t.Fatalf("missing %q in %s", fragment, frame)
			}
		}
		check(`"state":"active"`)
		task.Progress("extracting", 1, 2)
		check(`"stage":"extracting"`)
		task.Progress("extracting", 2, 2)
		check(`"done":2`)
		if err := task.Commit(); err != nil {
			t.Fatal(err)
		}
		check(`"cancelable":false`)
		finish <- struct{}{}
		check(`"result":{"saved":1}`)
		a.Tasks.ClearHistory()
		if frame := w.next(t); frame != "event: tasks\ndata: []\n\n" {
			t.Fatalf("history not cleared: %s", frame)
		}
	})
}
