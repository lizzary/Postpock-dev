package syncing

import (
	"errors"
	"slices"
	"testing"

	"postpock/internal/library"
	"postpock/internal/tasks"
)

// Same connector, account, author name/handle and remote item numbers. Only
// the library-local author IDs differ. The fixture intercepts all HTTP traffic.
func TestCollectionOwnsEachListAndTask(t *testing.T) {
	ctx := t.Context()
	a := setup(t, 2)
	b := &fixture{dir: t.TempDir(), remote: a.remote, id: "author_01ARZ3NDEKTSV4RRFFQ69G5FAW"}
	b.open(t)
	t.Cleanup(b.close)
	b.Platforms = a.Platforms
	profile := library.AuthorInput{Handle: new("artist"), PlatformID: new("fanbox"), Name: new("My artist")}
	_, err := b.lib.SaveAuthor(ctx, b.id, true, profile, nil)
	must(t, err)
	c := Collection{a.Service, b.Service}
	scope, err := c.Scope(ctx)
	must(t, err)
	if len(scope) != 2 || len(scope[0].Authors) != 2 || scope[0].Authors[0].DatabaseID != a.db.ID || scope[0].Authors[1].DatabaseID != b.db.ID {
		t.Fatalf("lost library identity: %+v", scope)
	}
	check, err := c.FetchLists(ctx, Scope{PlatformIDs: []string{"fanbox"}, AuthorIDs: []string{b.id}})
	must(t, err)
	if len(check.TaskIDs) != 2 {
		t.Fatalf("expected one task per library: %+v", check)
	}
	expect(t, a.await(t, check.TaskIDs[0]), tasks.Done, "unsynced", 2)
	expect(t, b.await(t, check.TaskIDs[1]), tasks.Done, "unsynced", 2)
	lists, err := c.PostLists(ctx, []string{a.id, b.id})
	must(t, err)
	if len(lists) != 2 || lists[0].DatabaseID != a.db.ID || lists[1].DatabaseID != b.db.ID || len(lists[0].Items) != 2 || len(lists[1].Items) != 2 {
		t.Fatalf("wrong lists: %+v", lists)
	}

	// Validate the other library too before starting anything.
	_, err = c.Submit(ctx, []Selection{{AuthorID: a.id, RemoteID: "1"}, {AuthorID: b.id, RemoteID: "bad"}}, false)
	if !errors.Is(err, library.ErrNotFound) || len(a.queue.List()) != 1 || len(b.queue.List()) != 1 {
		t.Fatalf("invalid request partially enqueued: %v", err)
	}
	ignore := []Target{{b.id, "1"}, {a.id, "2"}}
	changed, err := c.SetIgnored(ctx, ignore, true)
	must(t, err)
	if !slices.Equal(changed, ignore) {
		t.Fatalf("undo lost request order: %+v", changed)
	}
	accepted, err := c.Submit(ctx, append(a.selected(), b.selected()...), false)
	must(t, err)
	if len(accepted.TaskIDs) != 2 {
		t.Fatalf("missing task: %+v", accepted)
	}
	for i, f := range []*fixture{a, b} {
		expect(t, f.await(t, accepted.TaskIDs[i]), tasks.Done, "saved", 1)
		for _, item := range f.items(t) {
			ignored := item.RemoteID == []string{"2", "1"}[i]
			if item.Ignored != ignored || (item.PostID == nil) != ignored {
				t.Fatalf("wrong target in library %s: %+v", f.db.ID, item)
			}
		}
	}

	// A restored copy can share an ID. Never guess at a write destination.
	_, err = b.lib.SaveAuthor(ctx, a.id, true, profile, nil)
	must(t, err)
	if _, err := c.SetIgnored(ctx, ignore, false); !errors.Is(err, library.ErrConflict) {
		t.Fatalf("ambiguous author accepted: %v", err)
	}
	b.expectCounts(t, Counts{Synced: 1, Ignored: 1})
}
