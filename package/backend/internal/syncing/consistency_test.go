package syncing

import (
	"errors"
	"io/fs"
	"testing"

	"postpock/internal/connector"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

func TestPartialAuthorFailureAndMissingAsset(t *testing.T) {
	f := setup(t, 1)
	ctx := t.Context()
	_, err := f.lib.SaveAuthor(ctx, "bad", true, library.AuthorInput{Handle: new("bad"), PlatformID: new("fanbox"), Name: new("bad")}, nil)
	must(t, err)
	accepted, err := f.FetchLists(ctx, Scope{AuthorIDs: []string{"bad", f.id}})
	must(t, err)
	v := f.await(t, accepted.TaskIDs[0])
	expect(t, v, tasks.Done, "unsynced", 1)
	if v.Result["failed"] != 1 || len(v.Issues) != 1 || v.Issues[0].AuthorID != "bad" || v.Issues[0].Reason != "gone" {
		t.Fatalf("unexpected failure: %+v", v)
	}
	f.remote.pictures.Store(true)
	f.remote.document.Store(true)
	f.remote.failFile.Store(404)
	v = f.sync(t)
	expect(t, v, tasks.Failed, "failed", 1)
	if len(v.Issues) != 1 || v.Issues[0].Reason != "fileUnavailable" {
		t.Fatalf("missing file lost: %+v", v)
	}
	if i := f.items(t)[0]; i.Status != "unsynced" || i.PostID != nil {
		t.Fatalf("partial article saved or marked deleted: %+v", i)
	}
	for _, dir := range []string{"temp/downloads", "media"} {
		entries, err := fs.ReadDir(f.root.FS(), dir)
		must(t, err)
		if len(entries) != 0 {
			t.Fatalf("stale files: %v", entries)
		}
	}
	f.remote.failFile.Store(0)
	expect(t, f.sync(t), tasks.Done, "saved", 1)
	p := f.post(t)
	if len(p.Files) != 2 {
		t.Fatal("incomplete article")
	}
	f.remote.version.Store(1)
	f.remote.pictures.Store(false)
	f.remote.document.Store(false)
	_, err = f.lib.SaveNotes(ctx, p.Files[0].ID, []library.Note{{Text: "obsolete"}})
	must(t, err)
	expect(t, f.update(t), tasks.Done, "ready", 1)
	f.search(t, "obsolete", "notes", 1)
	f.apply(t)
	f.search(t, "obsolete", "notes", 0)
	f.search(t, "searchable", "file", 0)
	if len(f.post(t).Files) != 0 {
		t.Fatal("removed file is still attached")
	}
}

func TestUpdateComparesFreshContentEveryTime(t *testing.T) {
	f := setup(t, 1)
	expect(t, f.list(t), tasks.Done, "unsynced", 1)
	expect(t, f.sync(t), tasks.Done, "saved", 1)
	original := f.post(t)
	fetch := func(result, status string) {
		t.Helper()
		before := f.remote.read.Load()
		expect(t, f.update(t), tasks.Done, result, 1)
		if got := f.remote.read.Load() - before; got != 1 {
			t.Fatalf("the update made %d detail requests, want 1", got)
		}
		if item := f.items(t)[0]; item.Status != status {
			t.Fatalf("got status %s, want %s", item.Status, status)
		}
	}

	// The first response omitted an image. Only the detail changes, while
	// the title and platform update time stay the same.
	fetch("unchanged", "synced")
	f.remote.pictures.Store(true)
	fetch("ready", "updated")
	fetch("ready", "updated")
	if p := f.post(t); p.Revision != original.Revision || len(p.Files) != 0 || f.remote.downloads.Load() != 1 {
		t.Fatalf("fetching changed the saved post, or downloaded the image %d times", f.remote.downloads.Load())
	}

	// A malformed detail response cannot clear an update that was found before.
	f.remote.failRead.Store(200)
	v := f.update(t)
	expect(t, v, tasks.Failed, "failed", 1)
	if v.Error != "incomplete" || v.Result["unchanged"] != 0 || f.items(t)[0].Status != "updated" {
		t.Fatalf("failed comparison lost the waiting update: %+v", v)
	}
	f.remote.failRead.Store(0)

	// The author takes the change back, despite a newer update time.
	f.remote.pictures.Store(false)
	f.remote.updated.Store(1)
	fetch("unchanged", "synced")
	if list, err := f.lib.Updates(t.Context()); err != nil || len(list) != 0 {
		t.Fatalf("an obsolete update still waits: %+v %v", list, err)
	}
}

func TestRemoteCommitGuards(t *testing.T) {
	ctx := t.Context()
	f := setup(t, 1)
	expect(t, f.list(t), tasks.Done, "unsynced", 1)
	expect(t, f.sync(t), tasks.Done, "saved", 1)
	p := f.post(t)
	// Only an update that waits can replace a saved post.
	src := library.Source{Platform: "fanbox", Post: connector.Post{ID: "1"}}
	e, err := f.lib.PrepareRemote(ctx, p.ID, "", library.PostPatch{Title: new("Remote")}, nil, src)
	must(t, err)
	_, err = f.lib.SavePost(ctx, e, "")
	if !errors.Is(err, library.ErrConflict) || f.post(t).Title != p.Title {
		t.Fatalf("commit guard: %v", err)
	}
	// The same post cannot be saved a second time either.
	e, err = f.lib.PrepareRemote(ctx, "post_second", f.id, library.NewPost{Title: "Remote"}.Patch(), nil, src)
	must(t, err)
	if _, err = f.lib.SavePost(ctx, e, ""); !errors.Is(err, library.ErrConflict) {
		t.Fatalf("duplicate post: %v", err)
	}
	move := func() {
		_, err := f.lib.SaveAuthor(ctx, f.id, false, library.AuthorInput{PlatformID: new("x")}, nil)
		if !errors.Is(err, library.ErrConflict) {
			t.Fatalf("cross-platform ID reuse: %v", err)
		}
	}
	move()
	_, err = f.lib.DeletePosts(ctx, []string{p.ID})
	must(t, err)
	move()
}

func TestParallelListAndSync(t *testing.T) {
	f := setup(t, 3)
	ctx := t.Context()
	expect(t, f.list(t), tasks.Done, "unsynced", 3)
	stop := f.remote.pause(2)
	ids, err := f.Submit(ctx, f.selected(), false)
	must(t, err)
	stop.wait(t)
	v := f.list(t)
	expect(t, v, tasks.Done, "synced", 1)
	if v.Result["unsynced"] != 2 {
		t.Fatalf("wrong partial count: %+v", v)
	}
	f.remote.denied.Store(2)
	close(stop.resume)
	v = f.await(t, ids.TaskIDs[0])
	expect(t, v, tasks.Done, "saved", 2)
	if v.Result["skipped"] != 1 || len(v.Issues) != 1 || v.Issues[0].Reason != "noAccess" {
		t.Fatalf("denied item: %+v", v)
	}
	for _, item := range f.items(t) {
		if item.RemoteID == "2" {
			if item.Status != "unavailable" || item.PostID != nil {
				t.Fatalf("denied article: %+v", item)
			}
		} else if item.Status != "synced" || item.PostID == nil {
			t.Fatalf("lost committed article: %+v", item)
		}
	}
}

func TestDeletedMediaIsDownloadedAgain(t *testing.T) {
	f := setup(t, 1)
	f.remote.pictures.Store(true)
	expect(t, f.list(t), tasks.Done, "unsynced", 1)
	expect(t, f.sync(t), tasks.Done, "saved", 1)
	p := f.post(t)
	body := p.Body[:1]
	_, _, err := f.files.Update(t.Context(), p.ID, library.PostPatch{Revision: p.Revision, Body: &body})
	must(t, err)
	original := f.selected()
	original[0].Restore = true
	expect(t, f.submit(t, original, true), tasks.Done, "ready", 1)
	f.apply(t)
	after := f.post(t)
	if len(after.Files) != 1 || p.Files[0].ID == after.Files[0].ID || f.remote.downloads.Load() != 2 {
		t.Fatal("deleted media was not restored")
	}
}
