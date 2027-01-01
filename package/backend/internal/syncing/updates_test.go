package syncing

import (
	"errors"
	"io/fs"
	"maps"
	"slices"
	"testing"
	"time"

	"postpock/internal/content"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

// saved has one post with this content, synced from the platform.
func saved(t *testing.T, blocks ...string) *fixture {
	t.Helper()
	f := setup(t, 1)
	f.remote.write(blocks...)
	expect(t, f.list(t), tasks.Done, "unsynced", 1)
	expect(t, f.sync(t), tasks.Done, "saved", 1)
	return f
}

func (f *fixture) waiting(t *testing.T) []library.PendingUpdate {
	t.Helper()
	list, err := f.lib.Updates(t.Context())
	must(t, err)
	return list
}

func (f *fixture) originals(t *testing.T) []string {
	t.Helper()
	f.lib.Wait()
	names := []string{}
	must(t, fs.WalkDir(f.root.FS(), "media", func(name string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			names = append(names, name)
		}
		return err
	}))
	return names
}

func TestUpdateDifference(t *testing.T) {
	const line = "The full set is at https://example.com/a and here"
	before := []string{"Hello there", line, "", "#1", "#2", "The end…"}
	for name, tc := range map[string]struct {
		after      []string
		characters int
		links      int
		images     [3]int // added, removed, replaced
		less       bool
	}{
		"more":              {append(slices.Clone(before), "One more line", "#3"), 11, 0, [3]int{1, 0, 0}, false},
		"shorter text":      {[]string{"Hello", line, "", "#1", "#2", "The end…"}, -5, 0, [3]int{}, true},
		"missing picture":   {[]string{"Hello there", line, "", "#1", "The end… and much more text than before"}, 25, 0, [3]int{0, 1, 0}, true},
		"another picture":   {[]string{"Hello there", line, "", "#1", "#3", "The end…"}, 0, 0, [3]int{0, 0, 1}, false},
		"picture elsewhere": {[]string{"#3", "#1", "Hello there", line, "", "The end…"}, 0, 0, [3]int{1, 1, 0}, true},
		"fewer uploaded":    {[]string{"Hello there", line, "", "#3", "The end…"}, 0, 0, [3]int{0, 1, 1}, true},
		"blank line":        {[]string{"Hello there", line, "#1", "#2", "The end…"}, 0, 0, [3]int{}, false},
		"spaces":            {[]string{"Hello　 there ", "The full set is at https://example.com/a  and here", "", "", "#1", "#2", "The end..."}, 0, 0, [3]int{}, false},
		"invisible":         {[]string{"Hello\u200b there", line, "\u2800", "#1", "#2", "The end…"}, 0, 0, [3]int{}, false},
		"joined paragraphs": {[]string{"Hello there " + line, "", "#1", "#2", "The end…"}, 0, 0, [3]int{}, false},
		"order":             {[]string{"#2", "#1", "", "Hello there", line, "The end…"}, 0, 0, [3]int{}, false},
		"same length":       {[]string{"Howdy there", line, "", "#1", "#2", "The end…"}, 0, 0, [3]int{}, false},
		"missing link":      {[]string{"Hello there", "The full set is at ___________________ and here", "", "#1", "#2", "The end…"}, -2, -1, [3]int{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := saved(t, before...)
			f.remote.write(tc.after...)
			expect(t, f.update(t), tasks.Done, "ready", 1)
			list := f.waiting(t)
			if len(list) != 1 {
				t.Fatalf("got %d updates", len(list))
			}
			d := list[0].Difference
			if d.Characters != tc.characters || d.Links != tc.links || d.Added["image"] != tc.images[0] || d.Removed["image"] != tc.images[1] || d.Replaced["image"] != tc.images[2] || d.Less != tc.less {
				t.Fatalf("got %+v", d)
			}
			field := "body"
			if slices.Contains([]string{"blank line", "spaces", "invisible", "joined paragraphs"}, name) {
				field = "format"
			}
			if !slices.Equal(d.Fields, []string{field}) || !list[0].Changed || len(list[0].ModifiedFields) != 0 {
				t.Fatalf("unexpected fields: %+v", list[0])
			}
		})
	}
}

// The update itself must be all it takes: no platform, no network.
func TestUpdateWaitsAndAppliesOffline(t *testing.T) {
	ctx := t.Context()
	f := saved(t, "Hello", "#1", "#2")
	p := f.post(t)
	_, err := f.lib.SaveNotes(ctx, p.Files[1].ID, []library.Note{{Text: "one"}, {Text: "two"}})
	must(t, err)
	must(t, f.lib.ChangeFavorites(ctx, library.FavoriteChange{Add: []string{p.ID, p.Files[1].ID}}))
	f.remote.write("Hello again", "#1", "#3")
	f.remote.version.Store(1)
	expect(t, f.update(t), tasks.Done, "ready", 1)

	u, err := f.lib.Update(ctx, p.ID)
	must(t, err)
	if u.Current.Title != "Original 1 v0" || u.Proposed.Title != "Original 1 v1" || len(u.Proposed.Files) != 2 || u.Proposed.Files[0].ID != p.Files[0].ID ||
		u.Proposed.CoverID == nil || *u.Proposed.CoverID != p.Files[0].ID || u.Current.Links == nil || u.Proposed.Links == nil {
		t.Fatalf("versions: %+v", u)
	}
	if d := u.Difference; d.Notes != 2 || d.Favorites != 1 || d.Less || !maps.Equal(d.Replaced, map[string]int{"image": 1}) || !slices.Equal(d.Fields, []string{"title", "body"}) {
		t.Fatalf("difference: %+v", d)
	}
	// A new picture can be looked at, in every size, before it belongs to the post.
	added := u.Proposed.Files[1].ID
	for _, size := range []string{"", "small"} {
		file, name, mime, err := f.files.Open(ctx, added, size)
		must(t, err)
		file.Close()
		if mime != "image/png" || name == "" {
			t.Fatalf("served %q as %q", name, mime)
		}
	}
	if exists, err := f.lib.FileExists(ctx, added); err != nil || !exists {
		t.Fatalf("new picture unknown: %v", err)
	}
	owners, err := library.Collection{f.lib}.Owners(ctx, "file", []string{added, p.Files[0].ID})
	if err != nil || len(owners) != 2 {
		t.Fatalf("owners: %v %v", owners, err)
	}
	keep, err := f.lib.MediaReferences(ctx)
	if err != nil || !keep[added] {
		t.Fatalf("the sweep would take the new picture: %v", err)
	}
	if now := f.post(t); now.Revision != p.Revision || len(now.Files) != 2 || now.Files[1].ID != p.Files[1].ID {
		t.Fatalf("the post changed before it was confirmed: %+v", now)
	}

	f.close()
	f.open(t)
	must(t, f.files.Start(ctx))
	f.remote.failRead.Store(503)
	f.remote.failList.Store(503)
	reads, downloads := f.remote.read.Load(), f.remote.downloads.Load()
	if got := f.apply(t); !slices.Equal(got.Applied, []string{p.ID}) {
		t.Fatalf("apply: %+v", got)
	}
	now := f.post(t)
	if now.Title != "Original 1 v1" || now.Files[1].ID != added || now.LocalModified || f.remote.read.Load() != reads || f.remote.downloads.Load() != downloads {
		t.Fatalf("applied: %+v", now)
	}
	if files := f.originals(t); len(files) != 2 {
		t.Fatalf("the replaced picture is still there: %v", files)
	}
	if item := f.items(t)[0]; item.Status != "synced" || len(f.waiting(t)) != 0 {
		t.Fatalf("still waiting: %+v", item)
	}
	f.search(t, "Hello again", "body", 1)
	if got, err := (Collection{f.Service}).Apply(ctx, []library.UpdateRef{{PostID: p.ID, ID: u.ID, Revision: now.Revision}}); err != nil || len(got.Conflicts) != 1 {
		t.Fatalf("applied twice: %+v %v", got, err)
	}
}

func TestNewerUpdateTakesThePlace(t *testing.T) {
	ctx := t.Context()
	f := saved(t, "Hello", "#1")
	p := f.post(t)
	f.remote.write("Hello", "#1", "#2", "#3")
	expect(t, f.update(t), tasks.Done, "ready", 1)
	first := f.waiting(t)[0]
	if files := f.originals(t); len(files) != 3 || f.remote.downloads.Load() != 3 {
		t.Fatalf("%d downloads: %v", f.remote.downloads.Load(), files)
	}
	f.remote.write("Hello", "#1", "#3", "#4")
	expect(t, f.update(t), tasks.Done, "ready", 1)
	second := f.waiting(t)[0]
	if files := f.originals(t); len(files) != 3 || f.remote.downloads.Load() != 4 || first.ID == second.ID {
		t.Fatalf("a picture was lost, kept or downloaded again: %d downloads, %v", f.remote.downloads.Load(), files)
	}
	c := Collection{f.Service}
	old := []library.UpdateRef{{PostID: p.ID, ID: first.ID, Revision: p.Revision}}
	out, err := c.Apply(ctx, old)
	must(t, err)
	if len(out.Conflicts) != 1 || f.post(t).Revision != p.Revision {
		t.Fatalf("applied an update the reader has not seen: %+v", out)
	}
	must(t, c.Discard(ctx, old))
	if len(f.waiting(t)) != 1 {
		t.Fatal("discarded an update the reader has not seen")
	}
	must(t, c.Discard(ctx, []library.UpdateRef{{PostID: p.ID, ID: second.ID}}))
	if files := f.originals(t); len(files) != 1 || len(f.waiting(t)) != 0 || f.items(t)[0].Status != "synced" {
		t.Fatalf("discarding left something: %v", files)
	}
	for _, refs := range [][]library.UpdateRef{nil, {{PostID: p.ID}}, {old[0], old[0]}, make([]library.UpdateRef, 201)} {
		if _, err := c.Apply(ctx, refs); !errors.Is(err, library.InvalidField("items")) {
			t.Fatalf("accepted %d invalid updates: %v", len(refs), err)
		}
	}
}

// An update shares the originals that did not change with its post.
func TestEditOfSharedOriginalEndsUpdate(t *testing.T) {
	ctx := t.Context()
	f := saved(t, "Hello", "#1", "#2")
	f.remote.write("Hello", "#1", "#3")
	expect(t, f.update(t), tasks.Done, "ready", 1)
	edit := func(keep int) {
		t.Helper()
		p := f.post(t)
		body := slices.Concat(p.Body[:1], p.Body[keep:keep+1])
		_, _, err := f.files.Update(ctx, p.ID, library.PostPatch{Revision: p.Revision, Body: &body})
		must(t, err)
	}
	edit(1) // the picture that goes is not part of the update
	if list := f.waiting(t); len(list) != 1 || !slices.Equal(list[0].ModifiedFields, []string{"body"}) || list[0].Difference.Less {
		t.Fatalf("lost an update that can still be applied: %+v", list)
	}
	p := f.post(t)
	_, _, err := f.files.Update(ctx, p.ID, library.PostPatch{Revision: p.Revision, Body: &content.Body{}})
	must(t, err)
	if files := f.originals(t); len(f.waiting(t)) != 0 || len(files) != 0 || f.items(t)[0].Status != "synced" {
		t.Fatalf("an update without its picture still waits: %v", files)
	}
}

func TestUpdateSurvivesUndoAndLostAccess(t *testing.T) {
	ctx := t.Context()
	f := saved(t, "Hello", "#1")
	p := f.post(t)
	f.remote.write("Hello", "#1", "#2")
	expect(t, f.update(t), tasks.Done, "ready", 1)
	undo, err := f.lib.DeletePosts(ctx, []string{p.ID})
	must(t, err)
	if item := f.items(t)[0]; item.Status != "unsynced" || len(f.waiting(t)) != 0 {
		t.Fatalf("deleted: %+v", item)
	}
	_, err = f.lib.RestorePosts(ctx, undo.Token)
	must(t, err)
	if item := f.items(t)[0]; item.Status != "updated" || len(f.waiting(t)) != 1 {
		t.Fatalf("restored: %+v", item)
	}
	// What was fetched may be all that is left of the new version.
	f.remote.denied.Store(1)
	v := f.update(t)
	expect(t, v, tasks.Done, "hidden", 1)
	if item := f.items(t)[0]; !item.Hidden || item.Status != "updated" || len(v.Issues) != 1 || v.Issues[0].Reason != "noAccess" {
		t.Fatalf("hidden: %+v, task %+v", item, v)
	}
	f.apply(t)
	if item := f.items(t)[0]; !item.Hidden || item.Status != "synced" || len(f.post(t).Files) != 2 {
		t.Fatalf("applied: %+v", item)
	}
	// Of a hidden post nothing can be fetched any more once it is deleted.
	_, err = f.lib.DeletePosts(ctx, []string{p.ID})
	must(t, err)
	if item := f.items(t)[0]; item.Status != "unavailable" || *item.Reason != "noAccess" {
		t.Fatalf("deleted hidden post: %+v", item)
	}
}

// Going back to the original is no news from the platform, and a fetch that
// finds none must not forget about it.
func TestRestoringTheOriginalWaitsOn(t *testing.T) {
	f := saved(t, "Hello", "#1")
	f.edit(t, f.post(t), "Mine")
	original := f.selected()
	original[0].Restore = true
	expect(t, f.submit(t, original, true), tasks.Done, "ready", 1)
	expect(t, f.update(t), tasks.Done, "unchanged", 1)
	list := f.waiting(t)
	if len(list) != 1 || list[0].Changed || !slices.Equal(list[0].ModifiedFields, []string{"title"}) || f.items(t)[0].Status != "synced" {
		t.Fatalf("lost: %+v", list)
	}
	f.apply(t)
	if p := f.post(t); p.Title != "Original 1 v0" || p.LocalModified || len(p.Files) != 1 {
		t.Fatalf("restored: %+v", p)
	}
	// There is nothing to restore in a post that was not modified.
	expect(t, f.submit(t, original, true), tasks.Done, "unchanged", 1)
}

func TestManyUpdatesAreListedQuickly(t *testing.T) {
	const n = 300
	f := setup(t, n)
	expect(t, f.list(t), tasks.Done, "unsynced", n)
	expect(t, f.sync(t), tasks.Done, "saved", n)
	f.remote.version.Store(1)
	expect(t, f.update(t), tasks.Done, "ready", n)
	start := time.Now()
	if list := f.waiting(t); len(list) != n {
		t.Fatalf("got %d", len(list))
	}
	t.Logf("listed %d updates in %v", n, time.Since(start))
}
