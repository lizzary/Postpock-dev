package syncing

import (
	"database/sql"
	"errors"
	"io/fs"
	"slices"
	"strconv"
	"testing"
	"time"

	"postpock/internal/connector"
	"postpock/internal/content"
	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/search"
	"postpock/internal/tasks"
)

func expect(t *testing.T, v tasks.View, state, key string, n int64) {
	t.Helper()
	if v.State != state || v.Result[key] != n {
		t.Fatalf("want %s %s=%d, got %+v", state, key, n, v)
	}
}

func (f *fixture) post(t *testing.T) library.Post {
	t.Helper()
	item := f.items(t)[0]
	if item.PostID == nil {
		t.Fatalf("missing post for %s", item.RemoteID)
	}
	p, err := f.lib.Post(t.Context(), *item.PostID)
	must(t, err)
	return p
}

func (f *fixture) edit(t *testing.T, p library.Post, title string) library.Post {
	t.Helper()
	edited, _, err := f.files.Update(t.Context(), p.ID, library.PostPatch{Revision: p.Revision, Title: &title})
	must(t, err)
	return edited
}

func (f *fixture) search(t *testing.T, text, field string, want int) {
	t.Helper()
	q, err := (search.WordQuery{Text: text, Fields: []string{field}}).Prepare()
	must(t, err)
	r, err := q.Run(t.Context(), f.lib)
	must(t, err)
	if r.Total != want || len(r.Posts) != min(60, want) {
		t.Fatalf("search %q returned %d hits with %d previews, want %d hits", text, r.Total, len(r.Posts), want)
	}
}

func TestSyncedVideoCover(t *testing.T) {
	ctx := t.Context()
	f := setup(t, 1)
	expect(t, f.list(t), tasks.Done, "unsynced", 1)

	archive, err := filestore.New("extras.zip")
	must(t, err)
	archive.Kind, archive.MIME = "attachment", "application/zip"
	video, err := filestore.New("clip.mp4")
	must(t, err)
	video.Kind, video.MIME, video.Width, video.Height = "video", "video/mp4", 320, 180
	in := library.NewPost{Title: "Clip", Body: content.Body{{Type: "file", FileID: archive.ID}, {Type: "video", FileID: video.ID}}}
	src := library.Source{Platform: "fanbox", Post: connector.Post{ID: "1"}, Files: map[string]connector.File{
		archive.ID: {SourceID: "archive", Name: archive.Name},
		video.ID:   {SourceID: "video", Name: video.Name},
	}}
	edit, err := f.lib.PrepareRemote(ctx, "post_01ARZ3NDEKTSV4RRFFQ69G5FAV", f.id, in.Patch(), []filestore.File{archive, video}, src)
	must(t, err)
	p, err := f.lib.SavePost(ctx, edit, "")
	must(t, err)
	item := f.items(t)[0]
	if p.ExplicitCoverID != nil || p.CoverID == nil || *p.CoverID != video.ID || p.LocalModified || item.LocalModified {
		t.Fatalf("unexpected video cover: post %+v, item %+v", p, item)
	}
	f.edit(t, p, "Local title")
	if fields := f.items(t)[0].ModifiedFields; !slices.Equal(fields, []string{"title"}) {
		t.Fatalf("automatic cover changed the source fingerprint: %v", fields)
	}
}

func TestListSyncAndUpdate(t *testing.T) {
	ctx := t.Context()
	f := setup(t, 1)
	s := f.remote
	s.profile.Store(true)
	s.pictures.Store(true)
	s.document.Store(true)
	expect(t, f.list(t), tasks.Done, "unsynced", 1)
	if s.read.Load() != 0 || s.downloads.Load() != 1 {
		t.Fatal("listing read article or files")
	}
	a, err := f.lib.Author(ctx, f.id)
	must(t, err)
	if a.Bio == nil || *a.Bio != "Remote bio" || a.Name != "My artist" || a.Avatar == nil {
		t.Fatalf("profile = %+v", a)
	}
	expect(t, f.update(t), tasks.Done, "missing", 1)
	expect(t, f.sync(t), tasks.Done, "saved", 1)
	p := f.post(t)
	if len(p.Body) != 4 || p.Body[0].Type != "paragraph" || p.Body[1].Type != "image" || p.Body[2].Type != "file" || p.Body[3].Runs[0].Text != "last paragraph" ||
		len(p.Files) != 2 || p.CoverID == nil || p.Files[0].ID != *p.CoverID || p.Files[0].Width != 3 || p.Files[1].TextStatus == nil || *p.Files[1].TextStatus != "ready" {
		t.Fatalf("invalid post: %+v", p)
	}
	f.search(t, "searchable", "file", 1)
	f.search(t, "first paragraph", "body", 1)
	before := s.downloads.Load()
	_, err = f.lib.SaveNotes(ctx, p.Files[0].ID, []library.Note{{Text: "persistent note"}})
	must(t, err)
	f.search(t, "persistent", "notes", 1)
	p = f.edit(t, p, "Local title")
	expect(t, f.update(t), tasks.Done, "unchanged", 1)
	if s.read.Load() != 2 {
		t.Fatal("the update did not read the locally edited article again")
	}
	item := f.items(t)[0]
	if !item.LocalModified || !slices.Equal(item.ModifiedFields, []string{"title"}) || item.Status != "synced" || item.EditedAt == nil {
		t.Fatalf("local status: %+v", item)
	}

	// Syncing saves what is missing, and is no way around the confirmation.
	expect(t, f.sync(t), tasks.Failed, "skipped", 1)
	original := f.selected()
	original[0].Restore = true
	if _, err := f.Submit(ctx, original, false); !errors.Is(err, library.InvalidField("items")) {
		t.Fatalf("restoring by syncing: %v", err)
	}
	expect(t, f.submit(t, original, true), tasks.Done, "ready", 1)
	if item := f.items(t)[0]; item.Status != "synced" || f.post(t).Title != "Local title" {
		t.Fatalf("the original took effect, or counts as news from the platform: %+v", item)
	}
	if got := f.apply(t); !slices.Equal(got.Applied, []string{p.ID}) {
		t.Fatalf("restore: %+v", got)
	}
	p = f.post(t)
	if p.LocalModified || p.Title != "Original 1 v0" || p.EditedAt != nil {
		t.Fatal("did not restore original")
	}

	p = f.edit(t, p, "Local title")
	s.version.Store(1)
	expect(t, f.update(t), tasks.Done, "ready", 1)
	expect(t, f.list(t), tasks.Done, "updated", 1)
	item = f.items(t)[0]
	if item.Status != "updated" || !item.LocalModified || *item.LocalTitle != p.Title || s.downloads.Load() != before {
		t.Fatalf("fetching an update changed files or lost the edit: %+v", item)
	}
	f.apply(t)
	next := f.post(t)
	if !next.ArchivedAt.Equal(p.ArchivedAt) || next.ID != p.ID || next.Title != "Original 1 v1" || next.LocalModified || s.downloads.Load() != before || next.Files[0].ID != p.Files[0].ID {
		t.Fatalf("applied = %+v", next)
	}
	s.version.Store(2)
	s.asset.Store(2)
	expect(t, f.update(t), tasks.Done, "ready", 1)
	f.apply(t)
	next = f.post(t)
	if next.Files[0].ID != p.Files[0].ID || s.downloads.Load() != before+1 {
		t.Fatal("identical file with a new source ID lost its local identity")
	}
	f.search(t, "persistent", "notes", 1)
	f.search(t, "original 1 v2", "title", 1)
	must(t, f.db.Read(ctx, func(tx *sql.Tx) error {
		var keys int
		if err := tx.QueryRow("SELECT count(*) FROM post_keys WHERE labels IS NOT NULL").Scan(&keys); err != nil {
			return err
		}
		if keys != 2 {
			t.Fatalf("got %d custom keys", keys)
		}
		return nil
	}))

	// A picture that was uploaded once more makes no difference to a reader.
	s.asset.Store(3)
	for range 2 {
		expect(t, f.update(t), tasks.Done, "unchanged", 1)
	}
	if got := f.post(t); got.Files[0].ID != p.Files[0].ID || s.downloads.Load() != before+2 {
		t.Fatalf("the new reference was not remembered: %d downloads", s.downloads.Load()-before)
	}
	next = f.post(t)
	s.denied.Store(1)
	expect(t, f.update(t), tasks.Done, "hidden", 1)
	item = f.items(t)[0]
	if item.Status != "synced" || !item.Hidden || *item.Reason != "noAccess" {
		t.Fatalf("hidden = %+v", item)
	}
	if f.post(t).Revision != next.Revision {
		t.Fatal("invisible article was changed")
	}
}

func TestPlatformErrorsAndCircuitBreaker(t *testing.T) {
	f := setup(t, 9)
	f.remote.denied.Store(9)
	expect(t, f.list(t), tasks.Done, "unavailable", 1)
	old := f.items(t)
	f.remote.failList.Store(403)
	if v := f.list(t); v.Error != "challenge" || len(f.items(t)) != len(old) {
		t.Fatalf("failed refresh lost the list: %+v", v)
	}
	f.remote.failList.Store(0)
	for _, tc := range []struct {
		status   int32
		code     string
		attempts int32
	}{{401, "connectionExpired", 1}, {403, "challenge", 1}, {503, "network", 3}, {200, "incomplete", 5}, {429, "rateLimited", 1}} {
		f.remote.failRead.Store(tc.status)
		f.remote.attempts.Store(0)
		v := f.sync(t)
		if v.Error != tc.code || f.remote.attempts.Load() != tc.attempts || len(v.Issues) == 0 {
			t.Fatalf("%d: attempts %d, view %+v", tc.status, f.remote.attempts.Load(), v)
		}
		if tc.status == 429 && (v.ResumeAt == nil || time.Until(*v.ResumeAt) < 15*time.Minute) {
			t.Fatalf("missing long cooldown: %+v", v)
		}
	}
}

func TestCancellationAndConcurrentEdit(t *testing.T) {
	f := setup(t, 1)
	ctx := t.Context()
	expect(t, f.list(t), tasks.Done, "unsynced", 1)
	expect(t, f.sync(t), tasks.Done, "saved", 1)
	p := f.post(t)
	f.remote.version.Store(1)
	barrier := f.remote.pause(f.remote.read.Load() + 1)
	a, err := f.Submit(ctx, f.selected(), true)
	must(t, err)
	barrier.wait(t)
	edited := f.edit(t, p, "Wait for me")
	close(barrier.resume)
	expect(t, f.await(t, a.TaskIDs[0]), tasks.Done, "ready", 1)
	u, err := f.lib.Update(ctx, p.ID)
	must(t, err)
	if u.Post.Revision != edited.Revision || u.Current.Title != "Wait for me" || u.Proposed.Title != "Original 1 v1" || f.post(t).Title != "Wait for me" {
		t.Fatalf("compared with an older version: %+v", u.PendingUpdate)
	}

	// An edit after the comparison has to be looked at again.
	ref := library.UpdateRef{PostID: p.ID, ID: u.ID, Revision: u.Post.Revision}
	edited = f.edit(t, edited, "Later edit")
	out, err := Collection{f.Service}.Apply(ctx, []library.UpdateRef{ref})
	must(t, err)
	if len(out.Applied) != 0 || !slices.Equal(out.Conflicts, []string{p.ID}) || f.post(t).Title != "Later edit" {
		t.Fatalf("lost a concurrent edit: %+v", out)
	}
	if got := f.apply(t); len(got.Applied) != 1 || f.post(t).Title != "Original 1 v1" {
		t.Fatalf("confirmed update: %+v", got)
	}
	_, _, err = f.files.Update(ctx, p.ID, library.PostPatch{Title: new("stale"), Revision: edited.Revision})
	if !errors.Is(err, library.ErrConflict) {
		t.Fatalf("stale edit: %v", err)
	}

	barrier = f.remote.pause(f.remote.read.Load() + 1)
	f.remote.version.Store(2)
	request, err := f.Submit(ctx, f.selected(), true)
	must(t, err)
	barrier.wait(t)
	undo, err := f.lib.DeletePosts(ctx, []string{p.ID})
	must(t, err)
	if v := f.await(t, request.TaskIDs[0]); v.State != tasks.Canceled {
		t.Fatalf("deleted target kept running: %+v", v)
	}
	close(barrier.resume)
	expect(t, f.sync(t), tasks.Done, "saved", 1)
	if _, err = f.lib.RestorePosts(ctx, undo.Token); !errors.Is(err, library.ErrConflict) {
		t.Fatalf("restored over re-sync: %v", err)
	}
}

func (p *pause) wait(t *testing.T) {
	t.Helper()
	select {
	case <-p.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("job never reached test barrier")
	}
}

func TestShutdownAndResume500(t *testing.T) {
	f := setup(t, 500)
	ctx := t.Context()
	f.remote.delay.Store(int64(time.Millisecond))
	expect(t, f.list(t), tasks.Done, "unsynced", 500)
	p := f.remote.pause(60)
	_, err := f.Submit(ctx, f.selected(), false)
	must(t, err)
	p.wait(t)
	// While all workers are active, read, edit and search the committed prefix.
	var saved *string
	for _, item := range f.items(t) {
		if item.PostID != nil {
			saved = item.PostID
			break
		}
	}
	if saved == nil {
		t.Fatal("no partial progress")
	}
	post, err := f.lib.Post(ctx, *saved)
	must(t, err)
	f.edit(t, post, "Kept on restart")
	f.search(t, "Kept on restart", "title", 1)
	f.close()
	close(p.resume)
	f.open(t)
	n := f.list(t).Result["synced"]
	if n < 5 || n >= 500 {
		t.Fatalf("committed %d", n)
	}
	f.remote.read.Store(0)
	v := f.sync(t)
	expect(t, v, tasks.Done, "saved", 500-n)
	if v.Result["skipped"] != n || int64(f.remote.read.Load()) != 500-n {
		t.Fatalf("wrong resume: %+v", v)
	}
	f.search(t, "Kept on restart", "title", 1)
	f.search(t, "first paragraph", "body", 500)
	if entries, err := fs.ReadDir(f.root.FS(), "temp/downloads"); err != nil || len(entries) != 0 {
		t.Fatalf("staging cleanup: %v %v", entries, err)
	}
	t.Logf("%d articles persisted before shutdown, %d new articles after reopening", n, 500-n)
}

func TestRateWaitAndCancellation(t *testing.T) {
	f := setup(t, 1)
	l := &f.sites["fanbox"].limit
	l.Until(time.Now().Add(10 * time.Second))
	ctx := t.Context()
	a, err := f.FetchLists(ctx, Scope{AuthorIDs: []string{f.id}})
	must(t, err)
	deadline := time.Now().Add(3 * time.Second)
	for {
		v := f.queue.List()[0]
		if v.Stage == "waiting" && v.ResumeAt != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("missing waiting state: %+v", v)
		}
		time.Sleep(time.Millisecond)
	}
	must(t, f.queue.Cancel(a.TaskIDs[0]))
	if v := f.await(t, a.TaskIDs[0]); v.State != tasks.Canceled {
		t.Fatalf("task did not stop: %+v", v)
	}
}

func TestInvalidSource(t *testing.T) {
	if _, err := sourceHash(connector.Draft{}, "1"); !errors.Is(err, connector.ErrIncomplete) {
		t.Fatal(err)
	}
}

// Sample actual UI operations against the same library while the workers
// are writing, and assert that both sides made progress. Avoid a fixed
// latency threshold that depends on the local machine and race detector.
func TestReadingDuringSync(t *testing.T) {
	f := setup(t, 150)
	f.remote.delay.Store(int64(8 * time.Millisecond))
	expect(t, f.list(t), tasks.Done, "unsynced", 150)
	a, err := f.Submit(t.Context(), f.selected(), false)
	must(t, err)
	var elapsed [3]time.Duration
	samples, first, last := 0, 0, 0
	edited := map[string]bool{}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		start := time.Now()
		page, err := f.lib.Posts(t.Context(), f.id, library.PostQuery{PageSize: 10})
		must(t, err)
		if page.Total == 150 {
			break
		}
		if page.Total > 5 {
			if samples == 0 {
				first = page.Total
			}
			last = page.Total
			p, err := f.lib.Post(t.Context(), page.Posts[0].ID)
			must(t, err)
			editStart := time.Now()
			f.edit(t, p, "My copy "+strconv.Itoa(samples))
			searchStart := time.Now()
			edited[p.ID] = true
			f.search(t, "My copy", "title", len(edited))
			elapsed[0] += editStart.Sub(start)
			elapsed[1] += searchStart.Sub(editStart)
			elapsed[2] += time.Since(searchStart)
			samples++
		}
		time.Sleep(20 * time.Millisecond)
	}
	expect(t, f.await(t, a.TaskIDs[0]), tasks.Done, "saved", 150)
	if samples < 2 || first >= last {
		t.Fatalf("no overlapping writes: %d samples, %d to %d", samples, first, last)
	}
	t.Logf("%d samples, mean list + read %v, edit %v, search %v", samples, elapsed[0]/time.Duration(samples), elapsed[1]/time.Duration(samples), elapsed[2]/time.Duration(samples))
}
