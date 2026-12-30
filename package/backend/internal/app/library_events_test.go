package app

import (
	"context"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type streamRecorder struct {
	*httptest.ResponseRecorder
	frames chan string
}

func (s *streamRecorder) Flush() {
	s.ResponseRecorder.Flush()
	s.frames <- s.Body.String()
	s.Body.Reset()
}

func TestLibraryStream(t *testing.T) {
	c := client(t)
	ctx, cancel := context.WithCancel(t.Context())
	req := httptest.NewRequestWithContext(ctx, "GET", testOrigin+"/api/events", nil)
	recorder := &streamRecorder{httptest.NewRecorder(), make(chan string, 8)}
	done := make(chan struct{})
	go func() { defer close(done); c.ServeHTTP(recorder, req) }()
	defer func() { cancel(); <-done }()
	check := func(topic, fragment string) {
		t.Helper()
		select {
		case frame := <-recorder.frames:
			if !strings.HasPrefix(frame, "event: "+topic+"\ndata: ") || !strings.Contains(frame, fragment) || !strings.HasSuffix(frame, "\n\n") {
				t.Fatalf("expected %s %s, got %q", topic, fragment, frame)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("missing %s", topic)
		}
	}
	check("access", "loginRequired")
	check("databases", `"generation":0`)
	check("settings", `"theme":"light"`)
	check("connections", `"platformId":"x"`)
	check("tasks", "[]")
	check("models", "qwen3_06b_int8")
	check("gpu", `"enabled":false`)
	check("index", "unindexed")
	c.call(t, "PATCH settings", `{"theme":"dark"}`, 200)
	check("settings", `"theme":"dark"`)
	c.call(t, "PUT views/home", `{"columns":1}`, 200)
	check("snapshots", "{}")
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Test"}`, 200), "id")
	check("library", author)
	check("index", "unindexed")
	check("indexStatus", author)
	check("snapshots", author)
	check("stats", "{}")
	c.call(t, "PUT database", fmt.Sprintf(`{"path":%q}`, filepath.Join(c.ProgramDir, "other")), 200)
	values := func() {
		t.Helper()
		check("databases", "other")
		check("settings", `"theme":"dark"`)
		check("connections", `"platformId":"fanbox"`)
		check("tasks", "[]")
		check("models", "siglip2_224")
		check("gpu", `"enabled":false`)
		check("index", "unindexed")
	}
	check("reset", "{}")
	values()
	// The page stays valid while its primary stays open. It is told what is
	// open now instead of having to start again.
	id := field(t, c.call(t, "GET database", "", 200), "primaryId")
	first := filepath.Join(c.ProgramDir, "data")
	c.call(t, "POST database/mount", databasePath(first), 200)
	values()
	c.call(t, "PUT database/primary", fmt.Sprintf(`{"id":%q}`, c.dbs.members[1].ID), 200)
	check("databases", `"generation":3`)
	check("settings", `"theme":"dark"`)
	check("connections", `"platformId":"fanbox"`)
	check("tasks", "[]")
	check("models", "siglip2_224")
	check("gpu", `"enabled":false`)
	check("index", "unindexed")
	c.call(t, "DELETE database/mount/"+id, "", 200)
	check("databases", `"generation":4`)
}

// A body can start in one library, take time to arrive, and finish in
// another. The switch must not wait for the network or apply that edit.
type pausedBody struct {
	started chan struct{}
	resume  chan struct{}
	input   *strings.Reader
}

func (b *pausedBody) Read(p []byte) (int, error) {
	if b.started != nil {
		close(b.started)
		b.started = nil
		<-b.resume
	}
	return b.input.Read(p)
}

func TestSlowEditDuringSwitch(t *testing.T) {
	c := client(t)
	started, resume := make(chan struct{}), make(chan struct{})
	r := httptest.NewRequest("PATCH", testOrigin+"/api/settings", &pausedBody{started, resume, strings.NewReader(`{"theme":"dark"}`)})
	r.Header.Set("Origin", testOrigin)
	rr := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); c.ServeHTTP(rr, r) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(resume)
		t.Fatal("body not read")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := c.dbs.Switch(ctx, filepath.Join(c.ProgramDir, "next"))
	close(resume)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if rr.Code != 503 || !strings.Contains(rr.Body.String(), "switching") {
		t.Fatalf("wrong edit response: %d %s", rr.Code, rr.Body)
	}
	c.call(t, "GET settings", "", 200, `"theme":"light"`)
}
