package events

import (
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func take(t *testing.T, s *Subscription, want ...Change) {
	t.Helper()
	select {
	case <-s.Ready():
		if got := s.Drain(); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	default:
		t.Fatal("missing notification")
	}
}

func quiet(t *testing.T, s *Subscription) {
	t.Helper()
	select {
	case <-s.Ready():
		t.Fatalf("unexpected notification: %+v", s.Drain())
	default:
	}
}

func TestDomainAndBrowserDelivery(t *testing.T) {
	var b Bus
	var received []Change
	b.OnChange(func(c Change) { received = append(received, c) })
	a, slow := b.Subscribe(), b.Subscribe()
	defer a.Close()
	defer slow.Close()
	changes := []Change{
		{Topic: "library", PostIDs: []string{"p1", "p2"}},
		{Topic: Access},
		{Topic: "library", PostIDs: []string{"p2", "p3"}, AuthorIDs: []string{"a"}},
		{Topic: Access},
	}
	for _, c := range changes {
		b.Publish(c)
	}
	if !reflect.DeepEqual(received, changes) {
		t.Fatalf("domain changes lost or reordered: %+v", received)
	}
	access := Change{Topic: Access}
	take(t, a, Change{Topic: "library", PostIDs: []string{"p1", "p2", "p3"}, AuthorIDs: []string{"a"}}, access)
	quiet(t, a)
	b.Publish(Change{Topic: "library"})
	b.Publish(changes[0])
	take(t, slow, Change{Topic: "library"}, access)
	slow.Close()
	b.Publish(access)
	quiet(t, slow)
}

func TestRateLimitsAreIndependent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b Bus
		sub := b.Subscribe()
		defer sub.Close()
		library := Change{Topic: "library", PostIDs: []string{"p"}}
		stats := Change{Topic: "stats"}
		progress := Change{Topic: "tasks", Progress: true}
		access := Change{Topic: Access}
		publish := func() {
			b.Publish(library)
			b.Publish(progress)
			b.Publish(stats)
			b.Publish(access)
		}
		publish()
		take(t, sub, library, progress, stats, access)
		publish()
		take(t, sub, access)
		advance := func(d time.Duration) {
			time.Sleep(d)
			synctest.Wait()
		}
		advance(299 * time.Millisecond)
		quiet(t, sub)
		b.Publish(Change{Topic: "library", PostIDs: []string{"p2"}})
		advance(time.Millisecond)
		take(t, sub, Change{Topic: "library", PostIDs: []string{"p", "p2"}})
		advance(199 * time.Millisecond)
		quiet(t, sub)
		advance(time.Millisecond)
		take(t, sub, progress)
		b.Publish(progress)
		quiet(t, sub)
		stage := Change{Topic: "tasks"}
		b.Publish(stage)
		take(t, sub, stage)
		advance(4499 * time.Millisecond)
		quiet(t, sub)
		advance(time.Millisecond)
		take(t, sub, stats)
		b.Publish(stats)
		sub.Close()
		advance(5 * time.Second)
		quiet(t, sub)
	})
}

func TestResetDropsOldLibraryChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b Bus
		sub := b.Subscribe()
		defer sub.Close()
		old := Change{Topic: Library, PostIDs: []string{"old"}}
		b.Publish(old)
		take(t, sub, old)
		b.Publish(old)
		b.Publish(Change{Topic: Settings})
		b.Publish(Change{Topic: Connections})
		b.Publish(Change{Topic: Access})
		b.Publish(Change{Topic: Reset})
		fresh := Change{Topic: Library, PostIDs: []string{"new"}}
		b.Publish(fresh)
		take(t, sub, Change{Topic: Access}, Change{Topic: Reset}, fresh)
		time.Sleep(time.Second)
		synctest.Wait()
		quiet(t, sub)
	})
}

func TestConcurrentPublishAndClose(t *testing.T) {
	var b Bus
	var calls atomic.Int32
	b.OnChange(func(Change) { calls.Add(1) })
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 100 {
				s := b.Subscribe()
				b.Publish(Change{Topic: Access})
				<-s.Ready()
				s.Drain()
				s.Close()
			}
		})
	}
	group.Wait()
	if got := calls.Load(); got != 800 {
		t.Fatalf("got %d domain changes, want 800", got)
	}
}

func TestLibraryRevisionsAndResets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var bus Bus
		a, b := bus.ForDatabase("A"), bus.ForDatabase("B")
		stream := bus.Subscribe()
		defer stream.Close()
		change := Change{Topic: Library, PostIDs: []string{"post"}}
		a.Publish(change)
		if a.Revision() != 1 || b.Revision() != 0 {
			t.Fatal("edit invalidated another library's snapshot")
		}
		b.Publish(change)
		editA, editB := change, change
		editA.DatabaseID, editB.DatabaseID = "A", "B"
		take(t, stream, editA, editB)
		a.Publish(change)
		b.Publish(change)
		a.Publish(Change{Topic: Reset})
		a.Publish(change)
		take(t, stream, Change{Topic: Reset, DatabaseID: "A"}, editA)
		time.Sleep(300 * time.Millisecond)
		synctest.Wait()
		take(t, stream, editB)
		b.Publish(change)
		bus.Publish(Change{Topic: Reset})
		b.Publish(change)
		take(t, stream, Change{Topic: Reset}, editB)
	})
}
