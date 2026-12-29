package syncing

import (
	"context"
	"errors"
	"slices"
	"testing"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

func (f *fixture) expectCounts(t *testing.T, want Counts) {
	t.Helper()
	platforms, err := f.Scope(t.Context())
	must(t, err)
	for _, platform := range platforms {
		for _, author := range platform.Authors {
			if author.ID == f.id {
				if author.Counts != want {
					t.Fatalf("scope counts %+v, want %+v", author.Counts, want)
				}
				return
			}
		}
	}
	t.Fatalf("missing author %s", f.id)
}

func TestIgnoreBatchAndUndo(t *testing.T) {
	ctx := t.Context()
	f := setup(t, 3)
	f.remote.denied.Store(2)
	expect(t, f.check(t), tasks.Done, "unavailable", 1)
	one, two, three := Target{f.id, "1"}, Target{f.id, "2"}, Target{f.id, "3"}
	for _, invalid := range [][]Target{nil, {three, {"", "2"}}, {three, {f.id, ""}}, {three, three}} {
		if _, err := f.SetIgnored(ctx, invalid, true); !errors.Is(err, library.InvalidField("items")) {
			t.Fatalf("accepted invalid targets %+v: %v", invalid, err)
		}
	}
	f.expectCounts(t, Counts{Unavailable: 1, Unsynced: 2})

	// Undoing a batch must leave a previously ignored post alone.
	_, err := f.SetIgnored(ctx, []Target{two}, true)
	must(t, err)
	added, err := f.SetIgnored(ctx, []Target{three, two, one}, true)
	must(t, err)
	if !slices.Equal(added, []Target{three, one}) {
		t.Fatalf("unexpected changes: %+v", added)
	}
	f.expectCounts(t, Counts{Ignored: 3})
	_, err = f.SetIgnored(ctx, added, false)
	must(t, err)
	f.expectCounts(t, Counts{Ignored: 1, Unsynced: 2})
	v := f.check(t)
	expect(t, v, tasks.Done, "ignored", 1)
	expect(t, v, tasks.Done, "unavailable", 0)
	expect(t, v, tasks.Done, "unsynced", 2)
}

// A limited listing can temporarily omit an unsaved post, then include it again.
type emptyListing struct{ connector.Platform }

func (emptyListing) Posts(context.Context, pw.Page, connector.Author, connector.PostRange, *connector.Limiter, func(int)) ([]connector.Post, error) {
	return nil, nil
}

func TestIgnoreSurvivesReopenAndChecklistReplacement(t *testing.T) {
	ctx := t.Context()
	f := setup(t, 2)
	f.remote.denied.Store(1)
	expect(t, f.check(t), tasks.Done, "unavailable", 1)
	_, err := f.SetIgnored(ctx, []Target{{f.id, "1"}}, true)
	must(t, err)
	f.close()
	f.open(t)
	f.expectCounts(t, Counts{Ignored: 1, Unsynced: 1})

	site := f.sites["fanbox"]
	original := site.Platform
	site.Platform = emptyListing{original}
	expect(t, f.check(t), tasks.Done, "ignored", 0)
	f.expectCounts(t, Counts{})
	site.Platform = original
	f.remote.denied.Store(0)
	v := f.check(t)
	expect(t, v, tasks.Done, "ignored", 1)
	expect(t, v, tasks.Done, "unsynced", 1)
	f.expectCounts(t, Counts{Ignored: 1, Unsynced: 1})
	for _, item := range f.items(t) {
		if item.Status != "unsynced" || item.Reason != nil || item.Ignored != (item.RemoteID == "1") {
			t.Fatalf("wrong status after access returned: %+v", item)
		}
	}
	// A stale tab cannot override an ignore by submitting the old selection.
	empty, err := f.Submit(ctx, f.selected(true)[:1], false)
	must(t, err)
	if len(empty.TaskIDs) != 0 {
		t.Fatalf("queued an ignored post: %+v", empty)
	}
	expect(t, f.run(t, false, false), tasks.Done, "saved", 1)
	f.expectCounts(t, Counts{Ignored: 1, Synced: 1})
	if n := f.remote.read.Load(); n != 1 {
		t.Fatalf("read %d articles, want only the unignored article", n)
	}
}

func TestIgnoreDuringSyncAndInQueue(t *testing.T) {
	ctx := t.Context()
	f := setup(t, 3)
	f.remote.pictures.Store(true)
	expect(t, f.check(t), tasks.Done, "unsynced", 3)
	// The first post is being read, the second has been selected by the
	// active job, and the third waits in the next job on the same lane.
	barrier := f.remote.pause(1)
	selection := f.selected(false)
	first, err := f.Submit(ctx, selection[:2], false)
	must(t, err)
	barrier.wait(t)
	queued, err := f.Submit(ctx, selection[2:], false)
	must(t, err)
	_, err = f.SetIgnored(ctx, []Target{{f.id, "1"}, {f.id, "2"}, {f.id, "3"}}, true)
	close(barrier.resume)
	must(t, err)
	for _, job := range []Accepted{first, queued} {
		got := f.await(t, job.TaskIDs[0])
		expect(t, got, tasks.Failed, "skipped", got.Total)
		if got.Error != "nothingSaved" || got.Total == 0 || len(got.Issues) != 0 {
			t.Fatalf("unexpected task result: %+v", got)
		}
	}
	if n := f.remote.read.Load(); n != 1 {
		t.Fatalf("queued ignored post was fetched (%d reads)", n)
	}
	if n := f.remote.downloads.Load(); n != 0 {
		t.Fatalf("downloaded %d files after ignoring the in-flight post", n)
	}
	f.expectCounts(t, Counts{Ignored: 3})
	f.search(t, "first paragraph", "body", 0)
}

func TestIgnoreAfterPreparationPreventsCommit(t *testing.T) {
	ctx := t.Context()
	f := setup(t, 1)
	expect(t, f.check(t), tasks.Done, "unsynced", 1)
	source := library.Source{Platform: "fanbox", Post: connector.Post{ID: "1"}}
	patch := library.NewPost{Title: "Remote"}.Patch()
	edit, err := f.lib.PrepareRemote(ctx, "post_race", f.id, patch, nil, source)
	must(t, err)
	_, err = f.SetIgnored(ctx, []Target{{f.id, "1"}}, true)
	must(t, err)
	if _, err := f.lib.SavePost(ctx, edit, ""); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("ignored target remained eligible at commit: %v", err)
	}
	f.expectCounts(t, Counts{Ignored: 1})
	f.search(t, "Remote", "title", 0)
}

func TestIgnoreIsClearedOnPlatformChange(t *testing.T) {
	ctx := t.Context()
	f := setup(t, 1)
	expect(t, f.check(t), tasks.Done, "unsynced", 1)
	_, err := f.SetIgnored(ctx, []Target{{f.id, "1"}}, true)
	must(t, err)
	f.expectCounts(t, Counts{Ignored: 1})
	for _, platform := range []string{"x", "fanbox"} {
		_, err = f.lib.SaveAuthor(ctx, f.id, false, library.AuthorInput{PlatformID: &platform}, nil)
		must(t, err)
	}
	expect(t, f.check(t), tasks.Done, "unsynced", 1)
	f.expectCounts(t, Counts{Unsynced: 1})
}
