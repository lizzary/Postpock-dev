package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"postpock/internal/access"
	"postpock/internal/events"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

func TestDownloadLifetimeAndWholeAuthorSet(t *testing.T) {
	queue := tasks.New(1, &events.Bus{}, slog.New(slog.DiscardHandler))
	committed := make(chan struct{})
	id, err := queue.Submit(tasks.Job{Type: "export", OwnerID: "key", Authors: []tasks.Author{{ID: "a"}, {ID: "b"}},
		Run: func(_ context.Context, task *tasks.Task) (tasks.Result, error) {
			err := task.Commit()
			close(committed)
			return tasks.Result{"files": 2}, err
		}})
	if err != nil {
		t.Fatal(err)
	}
	<-committed
	if err := queue.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	list := queue.List()
	if len(list) != 1 || list[0].State != tasks.Done {
		t.Fatal(list)
	}
	end := list[0].Finished.Add(15 * time.Minute)
	scope := Scope{Key: access.Key{ID: "key", AuthorIDs: []string{"a", "b"}, Permissions: []string{access.Export}}, Tasks: queue}
	if ready, err := scope.export(id, end.Add(-time.Millisecond)); err != nil || ready.URL == "" || !ready.ExpiresAt.Equal(end) {
		t.Fatal(ready, err)
	}
	if _, err := scope.export(id, end); !errors.Is(err, library.ErrNotFound) {
		t.Fatal("expired URL:", err)
	}
	scope.Key.AuthorIDs = []string{"a"}
	if _, err := scope.export(id, time.Now()); !errors.Is(err, library.ErrNotFound) {
		t.Fatal("missing author:", err)
	}
}
