package settings

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"postpock/internal/events"
	"postpock/internal/store"
)

func TestUpdatePreservesOtherFieldsAndPublishesAfterCommit(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "postpock.db"), 4)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var bus events.Bus
	s, err := Open(ctx, db, &bus, nil)
	if err != nil {
		t.Fatal(err)
	}
	var count atomic.Int32
	bus.OnChange(func(c events.Change) {
		if c.Topic != events.Settings {
			t.Errorf("topic: %s", c.Topic)
		}
		count.Add(1)
	})
	var wg sync.WaitGroup
	for _, patch := range []Patch{{Theme: new("dark")}, {Language: new("en")}, {SyncThreads: new(7)}} {
		wg.Go(func() {
			if _, err := s.Update(ctx, patch); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	want := Values{"en", "dark", 7}
	if s.Snapshot() != want {
		t.Fatal(s.Snapshot())
	}
	if _, err := s.Update(ctx, Patch{Theme: new("dark")}); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Update(canceled, Patch{SyncThreads: new(1)}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	again, err := Open(ctx, db, &bus, nil)
	if err != nil {
		t.Fatal(err)
	}
	if count.Load() != 3 || s.Snapshot() != want || again.Snapshot() != want {
		t.Fatalf("count=%d, cached=%v, stored=%v", count.Load(), s.Snapshot(), again.Snapshot())
	}
}
