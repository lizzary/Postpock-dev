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
	accepted, err := f.Checks(ctx, Scope{AuthorIDs: []string{"bad", f.id}})
	must(t, err)
	v := f.await(t, accepted.TaskIDs[0])
	expect(t, v, tasks.Done, "unsynced", 1)
	if v.Result["failed"] != 1 || len(v.Issues) != 1 || v.Issues[0].AuthorID != "bad" || v.Issues[0].Reason != "gone" {
		t.Fatalf("unexpected failure: %+v", v)
	}
	f.remote.pictures.Store(true)
	f.remote.document.Store(true)
	f.remote.failFile.Store(404)
	v = f.run(t, false, false)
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
	expect(t, f.run(t, false, false), tasks.Done, "saved", 1)
	p := f.post(t)
	if len(p.Files) != 2 {
		t.Fatal("incomplete article")
	}
	f.remote.version.Store(1)
	f.remote.pictures.Store(false)
	f.remote.document.Store(false)
	_, err = f.lib.SaveNotes(ctx, p.Files[0].ID, []library.Note{{Text: "obsolete"}})
	must(t, err)
	expect(t, f.run(t, false, true), tasks.Done, "updated", 1)
	expect(t, f.run(t, false, false), tasks.Done, "updated", 1)
	f.search(t, "obsolete", "notes", 0)
	f.search(t, "searchable", "file", 0)
	if len(f.post(t).Files) != 0 {
		t.Fatal("removed file is still attached")
	}
}

func TestUpdateCheckComparesFreshContentEveryTime(t *testing.T) {
	f := setup(t, 1)
	expect(t, f.check(t), tasks.Done, "unsynced", 1)
	expect(t, f.run(t, false, false), tasks.Done, "saved", 1)
	original := f.post(t)
	check := func(result, status string) {
		t.Helper()
		before := f.remote.read.Load()
		expect(t, f.run(t, false, true), tasks.Done, result, 1)
		if got := f.remote.read.Load() - before; got != 1 {
			t.Fatalf("update check made %d detail requests, want 1", got)
		}
		if item := f.items(t)[0]; item.Status != status {
			t.Fatalf("got status %s, want %s", item.Status, status)
		}
	}

	// The first response omitted an image. Only the detail changes, while
	// the title and platform update time stay the same.
	check("unchanged", "synced")
	f.remote.pictures.Store(true)
	check("updated", "updated")
	check("updated", "updated")
	if p := f.post(t); p.Revision != original.Revision || len(p.Files) != 0 || f.remote.downloads.Load() != 0 {
		t.Fatal("checking for updates changed the saved post or downloaded the image")
	}

	// A malformed detail response cannot clear a previously detected difference.
	f.remote.failRead.Store(200)
	v := f.run(t, false, true)
	expect(t, v, tasks.Failed, "failed", 1)
	if v.Error != "incomplete" || v.Result["unchanged"] != 0 || f.items(t)[0].Status != "updated" {
		t.Fatalf("failed comparison lost the pending update: %+v", v)
	}
	f.remote.failRead.Store(0)

	// The original content matches again despite a newer update time.
	f.remote.pictures.Store(false)
	f.remote.updated.Store(1)
	check("unchanged", "synced")
}

func TestRemoteCommitGuards(t *testing.T) {
	ctx := t.Context()
	f := setup(t, 1)
	expect(t, f.check(t), tasks.Done, "unsynced", 1)
	expect(t, f.run(t, false, false), tasks.Done, "saved", 1)
	p := f.post(t)
	// A concurrent save after PrepareRemote must win even inside the last
	// few instructions between validation and the write transaction.
	src := library.Source{Platform: "fanbox", Post: connector.Post{ID: "1"}}
	e, err := f.lib.PrepareRemote(ctx, p.ID, "", library.PostPatch{Title: new("Remote")}, nil, src)
	must(t, err)
	f.edit(t, p, "New local edit")
	_, err = f.lib.SavePost(ctx, e, "")
	if !errors.Is(err, library.ErrKeepLocal) || f.post(t).Title != "New local edit" {
		t.Fatalf("commit guard: %v", err)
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

func TestParallelStatusAndSync(t *testing.T) {
	f := setup(t, 3)
	ctx := t.Context()
	expect(t, f.check(t), tasks.Done, "unsynced", 3)
	stop := f.remote.pause(2)
	ids, err := f.Submit(ctx, f.selected(false), false)
	must(t, err)
	stop.wait(t)
	v := f.check(t)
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
	expect(t, f.check(t), tasks.Done, "unsynced", 1)
	expect(t, f.run(t, false, false), tasks.Done, "saved", 1)
	p := f.post(t)
	body := p.Body[:1]
	_, _, err := f.files.Update(t.Context(), p.ID, library.PostPatch{Revision: p.Revision, Body: &body})
	must(t, err)
	expect(t, f.run(t, true, false), tasks.Done, "updated", 1)
	after := f.post(t)
	if len(after.Files) != 1 || p.Files[0].ID == after.Files[0].ID || f.remote.downloads.Load() != 2 {
		t.Fatal("deleted media was not restored")
	}
}
