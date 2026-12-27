package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"postpock/internal/tasks"
	"postpock/internal/tui"
)

func TestTaskSnapshotAndConsole(t *testing.T) {
	c := client(t)
	a := &App{api: c.API, access: c.Access, quit: make(chan struct{}, 2), service: tui.Service{Phase: tui.Running}}
	synctest.Test(t, func(t *testing.T) {
		defer c.Tasks.Shutdown(t.Context())
		output := func(command string) string {
			t.Helper()
			out := &strings.Builder{}
			a.readCommands(t.Context(), strings.NewReader(command), out)
			return out.String()
		}
		if got := output("/tasks\n"); got != "No tasks\n" {
			t.Fatalf("initial: %s", got)
		}
		submit := func(j tasks.Job) string {
			t.Helper()
			id, err := c.Tasks.Submit(j)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		submit(tasks.Job{Type: "ingest", Run: func(context.Context, *tasks.Task) (tasks.Result, error) {
			return tasks.Result{"saved": 1, "files": 2}, nil
		}})
		synctest.Wait()
		submit(tasks.Job{Type: "ingest", Run: func(context.Context, *tasks.Task) (tasks.Result, error) {
			return nil, tasks.Fail("conflict", errors.New("sensitive error"))
		}})
		synctest.Wait()
		j := tasks.Job{Type: "ingest", Platform: "Fanbox", Author: "Alice", Subject: "Post 1", Unit: "files", Total: 3,
			Run: func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
				task.Progress("extracting", 1, 3)
				<-ctx.Done()
				return nil, ctx.Err()
			}}
		first := submit(j)
		submit(j)
		queued := submit(j)
		synctest.Wait()
		list := a.Snapshot().Tasks
		if len(list) != 5 || list[0].ID != first || list[0].State != tui.Active || list[0].Started.IsZero() || list[0].Done != 1 ||
			list[0].Unit != tui.Files || list[0].Total != 3 || list[0].AuthorN != 1 || list[0].Authors[0] != "Alice" || list[0].Platform != "Fanbox" ||
			list[2].State != tui.Queued || list[2].Queue != 1 || list[3].State != tui.Failed || list[3].Error != "conflict" ||
			list[4].State != tui.Done || list[4].Finished.IsZero() || len(list[4].Result) != 2 || list[4].Result[0] != (tui.Count{Key: "files", N: 2}) {
			t.Fatalf("task projection: %+v", list)
		}
		list[0].Authors[0] = "Other"
		list[4].Result[0].N = 0
		if next := a.Snapshot().Tasks; next[0].Authors[0] != "Alice" || next[4].Result[0].N != 2 {
			t.Fatal("snapshot aliases scheduler data")
		}
		got := output("/tasks\n/quit\nno\n")
		for _, want := range []string{first, queued, `author="Alice"`, "extracting  1/3 files", "queue=1", "files=2  saved=1", "error=conflict", "Quit canceled"} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q: %s", want, got)
			}
		}
		if strings.Contains(got, "sensitive error") || len(a.quit) != 0 {
			t.Fatalf("unexpected console result: %s", got)
		}
		if err := c.Tasks.Cancel(queued); err != nil {
			t.Fatal(err)
		}
		if after := a.Snapshot().Tasks; after[2].State != tui.Canceled || after[2].Started != (time.Time{}) {
			t.Fatalf("queued cancel: %+v", after)
		}
		a.readCommands(t.Context(), strings.NewReader("/quit\nyes\n"), io.Discard)
		if len(a.quit) != 1 {
			t.Fatal("confirmed quit ignored")
		}
	})
}
