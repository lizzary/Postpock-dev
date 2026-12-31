package indexing

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"postpock/internal/content"
	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/models"
	"postpock/internal/tasks"
)

func edit(t *testing.T, lib *library.Service, p library.Post, title string) library.Post {
	t.Helper()
	e, err := lib.PreparePost(t.Context(), p.ID, "", library.PostPatch{Revision: p.Revision, Title: &title}, nil)
	check(t, err)
	p, err = lib.SavePost(t.Context(), e, "")
	check(t, err)
	return p
}

func reopen(s *Service, provider Provider) *Service {
	return New(s.db, s.root, s.gate, s.queue, s.bus, provider)
}

// The only index job that has not ended yet, or the newest one.
func newest(t *testing.T, s *Service, count int) tasks.View {
	t.Helper()
	jobs := s.queue.List()
	if len(jobs) != count || jobs[0].Type != "index" {
		t.Fatalf("want %d jobs, got %+v", count, jobs)
	}
	return jobs[0]
}

func TestCountRuleRemindsAtEveryMultiple(t *testing.T) {
	ctx := t.Context()
	s, lib, provider := testIndex(t)
	cfg, err := s.Update(ctx, Patch{Count: &RulePatch{Enabled: new(true), Every: new(3)}})
	check(t, err)
	if !cfg.Reminders || !cfg.Count.Remind || cfg.Time.Every != 168 {
		t.Fatal(cfg)
	}
	waiting := 0
	expect := func(want bool) {
		t.Helper()
		check(t, s.CheckRules(ctx, time.Now()))
		got, err := s.Overview(ctx)
		check(t, err)
		if got.Waiting != waiting || got.Schedule.NextCount != (waiting/3+1)*3 {
			t.Fatalf("want %d waiting, got %+v", waiting, got)
		}
		if want != (got.Reminder != nil) || want && (!got.Reminder.Count || got.Reminder.Time) {
			t.Fatalf("%d waiting: want reminder %t, got %+v", waiting, want, got.Reminder)
		}
	}
	add := func(n int) {
		for range n {
			create(t, lib, "title")
		}
		waiting += n
	}
	index := func(ids ...string) {
		t.Helper()
		job, err := s.Submit(ctx, Request{PostIDs: ids})
		check(t, err)
		waitJob(t, s, job.TaskID, tasks.Done)
		waiting -= len(ids)
	}
	first := create(t, lib, "first")
	waiting++
	add(1)
	expect(false)
	spec := provider.Current("text")
	add(1)
	provider.switchText(models.Spec{})
	expect(false)
	provider.switchText(spec)
	expect(true)
	expect(true) // it stays until it is answered
	check(t, s.Dismiss(ctx, false))
	add(2)
	expect(false)
	s = reopen(s, provider)
	expect(false)
	add(1)
	expect(true)
	check(t, s.Dismiss(ctx, false))
	add(7) // past two more multiples at once
	expect(true)
	check(t, s.Dismiss(ctx, false))
	expect(false)

	// A post that has changed since it was indexed waits again. The count
	// falls to 12 and back to 13, which is not another multiple.
	index(first.ID)
	expect(false)
	edit(t, lib, first, "second")
	waiting++
	expect(false)

	// 12 again, but only after the others were indexed. Nothing was looked at meanwhile.
	posts, err := s.Posts(ctx, "", "", false)
	check(t, err)
	var ids []string
	for _, p := range posts {
		ids = append(ids, p.ID)
	}
	index(ids...)
	add(12)
	expect(true)

	// Once there are fewer than that, an unanswered reminder is not true any more.
	posts, err = s.Posts(ctx, "", "", false)
	check(t, err)
	ids = nil
	for _, p := range posts {
		if p.Status == none && len(ids) < 10 {
			ids = append(ids, p.ID)
		}
	}
	index(ids...)
	expect(false)
	check(t, s.Dismiss(ctx, true))
	add(5)
	expect(false)
}

func TestCountRuleStartsWithTheFirstPost(t *testing.T) {
	ctx := t.Context()
	s, lib, provider := testIndex(t)
	_, err := s.Update(ctx, Patch{Count: &RulePatch{Enabled: new(true), Every: new(1), Remind: new(false), Background: new(true)}})
	check(t, err)
	look := func() { t.Helper(); check(t, s.CheckRules(ctx, time.Now())) }
	look()
	if jobs := s.queue.List(); len(jobs) != 0 {
		t.Fatal(jobs)
	}
	p := create(t, lib, "New")
	look()
	waitJob(t, s, newest(t, s, 1).ID, tasks.Done)
	p = edit(t, lib, p, "Updated") // before anybody has noticed that it was indexed
	look()
	waitJob(t, s, newest(t, s, 2).ID, tasks.Done)

	// What arrives during a job is not lost, even if the total stays the same.
	entered, resume := provider.block(t)
	other := create(t, lib, "Another one")
	look()
	job := newest(t, s, 3)
	entered()
	late := create(t, lib, "During the job")
	look()
	newest(t, s, 3)
	resume()
	waitJob(t, s, job.ID, tasks.Done)
	look()
	waitJob(t, s, newest(t, s, 4).ID, tasks.Done)
	for _, id := range []string{p.ID, other.ID, late.ID} {
		status(t, s, id, indexed)
	}
	look()
	newest(t, s, 4)

	// A canceled job is not repeated until there is something new.
	entered, resume = provider.block(t)
	edit(t, lib, late, "Canceled")
	look()
	job = newest(t, s, 5)
	entered()
	check(t, s.queue.Cancel(job.ID))
	waitJob(t, s, job.ID, tasks.Canceled)
	resume()
	look()
	look()
	newest(t, s, 5)
	late, err = lib.Post(ctx, late.ID)
	check(t, err)
	edit(t, lib, late, "Edited after that")
	look()
	waitJob(t, s, newest(t, s, 6).ID, tasks.Done)
	status(t, s, late.ID, indexed)

	// Neither is a failed one, but a restart takes it up, and so does another model.
	s.models = unavailableGPU{provider}
	create(t, lib, "No graphics card")
	look()
	waitJob(t, s, newest(t, s, 7).ID, tasks.Failed)
	look()
	newest(t, s, 7)
	s = reopen(s, unavailableGPU{provider})
	look()
	waitJob(t, s, newest(t, s, 8).ID, tasks.Failed)
	provider.switchText(models.Spec{ID: "qwen3_06b", Kind: "text", Dimension: 4})
	look()
	waitJob(t, s, newest(t, s, 9).ID, tasks.Failed)
	look()
	newest(t, s, 9)
}

func status(t *testing.T, s *Service, id, want string) {
	t.Helper()
	posts, err := s.Posts(t.Context(), "", "", false)
	check(t, err)
	i := slices.IndexFunc(posts, func(p Post) bool { return p.ID == id })
	if i < 0 || posts[i].Status != want {
		t.Fatalf("%s: want %s, got %+v", id, want, posts)
	}
}

func TestReminderWaitsForIndexingUnderWay(t *testing.T) {
	ctx := t.Context()
	s, lib, provider := testIndex(t)
	_, err := s.Update(ctx, Patch{OnSync: &Options{Text: true}, Count: &RulePatch{Enabled: new(true), Every: new(1)}, Time: &RulePatch{Enabled: new(true), Every: new(1)}})
	check(t, err)
	expect := func(want bool) {
		t.Helper()
		check(t, s.CheckRules(ctx, time.Now().Add(2*time.Hour)))
		v, err := s.Overview(ctx)
		check(t, err)
		if want != (v.Reminder != nil) {
			t.Fatalf("want reminder %t, got %+v", want, v.Reminder)
		}
	}
	running := func(kind, platform string) (id string, end func()) {
		ch := make(chan struct{})
		id, err := s.queue.Submit(tasks.Job{Type: kind, Platform: platform, Run: func(ctx context.Context, _ *tasks.Task) (tasks.Result, error) {
			<-ch
			return nil, nil
		}})
		check(t, err)
		return id, func() { close(ch); waitJob(t, s, id, tasks.Done) }
	}
	// The sync indexes its posts itself once it is done with them.
	_, end := running("sync", "fanbox")
	p := create(t, lib, "Synced")
	expect(false)
	entered, resume := provider.block(t)
	check(t, s.Synced(ctx, []string{p.ID}))
	end()
	entered()
	expect(false)
	resume()
	waitJob(t, s, newest(t, s, 2).ID, tasks.Done)
	expect(false)
	// Without that it is worth a reminder right away.
	_, err = s.Update(ctx, Patch{OnSync: &Options{Image: true, Files: true}})
	check(t, err)
	_, end = running("sync", "fanbox")
	create(t, lib, "Only its pictures")
	expect(true)
	end()
}

func TestTimeRuleChecksEveryInterval(t *testing.T) {
	ctx := t.Context()
	s, lib, provider := testIndex(t)
	_, err := s.Update(ctx, Patch{Time: &RulePatch{Enabled: new(true), Every: new(3)}})
	check(t, err)
	_, p, err := s.rulesSnapshot(ctx)
	check(t, err)
	start := p.Since
	if start.IsZero() {
		t.Fatal("missing start time")
	}
	// next: in how many hours after the start the rule looks again
	examine := func(after time.Duration, want bool, next time.Duration) {
		t.Helper()
		check(t, s.CheckRules(ctx, start.Add(after)))
		v, err := s.Overview(ctx)
		check(t, err)
		if want != (v.Reminder != nil) || want && (!v.Reminder.Time || v.Reminder.Count) {
			t.Fatalf("after %s: want reminder %t, got %+v", after, want, v.Reminder)
		}
		if due := v.Schedule.TimeDueAt; due == nil || !due.Equal(start.Add(next)) {
			t.Fatalf("after %s: want %s, got %v", after, start.Add(next), due)
		}
		check(t, s.Dismiss(ctx, false))
	}
	const h = time.Hour
	// Nothing to index: the check passes without a reminder, and the interval starts over.
	examine(0, false, 3*h)
	check(t, s.CheckRules(ctx, start.Add(3*h)))
	post := create(t, lib, "a") // too late for that check, and in time for the next one
	examine(3*h, false, 6*h)
	examine(6*h-time.Second, false, 6*h)
	examine(6*h, true, 9*h)
	examine(6*h+time.Minute, false, 9*h)
	s = reopen(s, provider)
	examine(9*h-time.Second, false, 9*h)
	examine(10*h, true, 13*h)

	// It starts over with an index as well, whoever asked for it.
	index := func(at time.Duration) {
		t.Helper()
		a, err := s.Submit(ctx, Request{All: true})
		check(t, err)
		waitJob(t, s, a.TaskID, tasks.Done)
		check(t, s.db.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE app_state SET value=? WHERE key='lastIndexedAt'", start.Add(at).UnixMilli())
			return err
		}))
		start = time.UnixMilli(start.Add(at).UnixMilli()).Add(-at)
	}
	index(11 * h)
	examine(13*h, false, 14*h)
	examine(14*h, false, 17*h)
	edit(t, lib, post, "changed")
	examine(17*h, true, 20*h)

	// In the background it indexes what there is, and nothing when there is nothing.
	_, err = s.Update(ctx, Patch{Time: &RulePatch{Remind: new(false), Background: new(true)}})
	check(t, err)
	jobs := len(s.queue.List())
	check(t, s.CheckRules(ctx, start.Add(21*h)))
	waitJob(t, s, newest(t, s, jobs+1).ID, tasks.Done)
	check(t, s.CheckRules(ctx, time.Now().Add(100*h)))
	newest(t, s, jobs+1)
	info, err := s.Overview(ctx)
	check(t, err)
	if info.LastIndexedAt == nil || info.Pending != 0 || info.Waiting != 0 || info.Indexed != 1 || info.Reminder != nil {
		t.Fatal(info)
	}
}

func TestReminderEndsWithTheNextIndex(t *testing.T) {
	ctx := t.Context()
	s, lib, _ := testIndex(t)
	_, err := s.Update(ctx, Patch{Time: &RulePatch{Enabled: new(true), Every: new(1)}, Count: &RulePatch{Enabled: new(true), Every: new(2)}})
	check(t, err)
	a := create(t, lib, "a")
	create(t, lib, "b")
	create(t, lib, "c")
	expect := func(count, elapsed bool) {
		t.Helper()
		v, err := s.Overview(ctx)
		check(t, err)
		if r := v.Reminder; (r == nil) != (!count && !elapsed) || r != nil && (r.Count != count || r.Time != elapsed) {
			t.Fatalf("want %t %t, got %+v", count, elapsed, r)
		}
	}
	check(t, s.CheckRules(ctx, time.Now()))
	expect(true, false)
	check(t, s.CheckRules(ctx, time.Now().Add(time.Hour)))
	expect(true, true)
	check(t, s.db.Write(ctx, func(tx *sql.Tx) error { // the reminder is from now, not from the future
		_, err := tx.Exec("UPDATE app_state SET value=json_set(value,'$.Reminder.at',?) WHERE key='indexRules'", time.Now().UTC().Format(time.RFC3339Nano))
		return err
	}))
	job, err := s.Submit(ctx, Request{PostIDs: []string{a.ID}})
	check(t, err)
	waitJob(t, s, job.TaskID, tasks.Done)
	expect(true, false)
	job, err = s.Submit(ctx, Request{All: true})
	check(t, err)
	waitJob(t, s, job.TaskID, tasks.Done)
	expect(false, false)
}

// The rules count what the lists show as "none" or "stale", whatever part of a
// post it comes from. Both are worked out on their own.
func TestWaitingMatchesTheLists(t *testing.T) {
	ctx := t.Context()
	s, lib, provider := testIndex(t)
	file := func(name, kind string) filestore.File {
		f, err := filestore.New(name)
		check(t, err)
		f.Kind = kind
		return f
	}
	save := func(title string, files ...filestore.File) library.Post {
		t.Helper()
		body := content.Body{{Type: "paragraph", Runs: []content.Run{{Text: title}}}}
		for _, f := range files {
			kind := f.Kind
			if kind == "attachment" {
				kind = "file"
			}
			body = append(body, content.Block{Type: kind, FileID: f.ID})
		}
		e, err := lib.PreparePost(ctx, "post_"+title, testAuthor, library.NewPost{Title: title, Body: body}.Patch(), files)
		check(t, err)
		for _, f := range files {
			if f.Kind == "attachment" {
				e.Documents[f.ID] = &filestore.Document{Text: "text of " + f.Name}
			}
		}
		p, err := lib.SavePost(ctx, e, "")
		check(t, err)
		return p
	}
	expect := func(step string, want ...string) {
		t.Helper()
		posts, err := s.Posts(ctx, "", "", false)
		check(t, err)
		var listed []string
		for _, p := range posts {
			if p.Status == none || p.Status == stale {
				listed = append(listed, p.Title)
			}
		}
		slices.Sort(listed)
		slices.Sort(want)
		at, err := s.look(ctx, Settings{})
		check(t, err)
		stats, err := s.Stats(ctx)
		check(t, err)
		if !slices.Equal(listed, want) || len(at.posts) != len(want) || stats.Waiting != len(want) {
			t.Fatalf("%s: want %v, listed %v, rules %d, overview %d", step, want, listed, len(at.posts), stats.Waiting)
		}
	}
	entries := func(set, where string) {
		t.Helper()
		check(t, s.db.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE index_entries SET " + set + " WHERE " + where)
			return err
		}))
	}
	text, picture := provider.Current("text"), provider.Current("image")
	provider.image = models.Spec{}
	plain := save("plain")
	photo := save("photo", file("a.png", "image"))
	document := save("document", file("b.pdf", "attachment"))
	movie := save("movie", file("c.mp4", "video"))
	expect("new", "plain", "photo", "document", "movie")
	for _, p := range []library.Post{plain, photo, document, movie} {
		job, err := s.Submit(ctx, Request{PostIDs: []string{p.ID}, Files: new(false)})
		check(t, err)
		waitJob(t, s, job.TaskID, tasks.Done)
	}
	expect("files were left out") // partly indexed
	provider.image = picture
	expect("a video needs its frames", "movie")
	provider.image = models.Spec{}
	_, err := lib.SaveNotes(ctx, photo.Files[0].ID, []library.Note{{Strokes: []library.Stroke{{Width: .1, Points: [][2]float64{{0, 0}}}}}})
	check(t, err)
	expect("only drawn on")
	_, err = lib.SaveNotes(ctx, photo.Files[0].ID, []library.Note{{Text: "note"}})
	check(t, err)
	expect("a note", "photo")
	provider.switchText(models.Spec{})
	expect("no model")
	provider.switchText(text)
	job, err := s.Submit(ctx, Request{All: true})
	check(t, err)
	waitJob(t, s, job.TaskID, tasks.Done)
	expect("all indexed")
	_, err = lib.SaveNotes(ctx, photo.Files[0].ID, []library.Note{{Text: "another"}})
	check(t, err)
	expect("a changed note", "photo")
	entries("text_revision=0", "file_id=(SELECT pk FROM files WHERE name='b')")
	expect("a changed document", "photo", "document")
	edit(t, lib, plain, "plain2")
	expect("an edited post", "photo", "document", "plain2")
	entries("status='failed',text_revision=2", "post_id=(SELECT pk FROM posts WHERE title='plain2')")
	expect("failed is not waiting", "photo", "document")
	provider.switchText(models.Spec{ID: "qwen3_06b", Kind: "text", Dimension: 4})
	expect("another model", "photo", "document", "plain2", "movie")
}
