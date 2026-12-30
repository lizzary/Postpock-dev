package indexing

import (
	"errors"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"postpock/internal/content"
	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

func TestCollectionSubmitsAndCancelsByLibrary(t *testing.T) {
	ctx := t.Context()
	a, first, model := testIndex(t)
	b, second, _ := testIndex(t)
	b.UseRules(a)
	all := Collection{a, b}
	p := create(t, first, "Primary")
	doc, err := filestore.New("notes.pdf")
	check(t, err)
	doc.Kind = "attachment"
	input := library.NewPost{Title: "Attached", Body: content.Body{{Type: "file", FileID: doc.ID}}}
	edit, err := second.PreparePost(ctx, "post_"+ulid.Make().String(), testAuthor, input.Patch(), []filestore.File{doc})
	check(t, err)
	edit.Documents[doc.ID] = &filestore.Document{Text: "A document on the other disk."}
	_, err = second.SavePost(ctx, edit, "")
	check(t, err)
	entered, resume := model.block(t)
	defer resume()
	accepted, err := all.Submit(ctx, Request{PostIDs: []string{p.ID, "missing"}, FileIDs: []string{doc.ID}})
	check(t, err)
	if accepted.Accepted != 2 || accepted.Unavailable != 1 || len(accepted.TaskIDs) != 2 || accepted.TaskID != accepted.TaskIDs[0] {
		t.Fatal(accepted)
	}
	entered()
	check(t, a.queue.Cancel(accepted.TaskIDs[0]))
	waitJob(t, a, accepted.TaskIDs[0], tasks.Canceled)
	waitJob(t, b, accepted.TaskIDs[1], tasks.Done)
	v, err := all.Overview(ctx)
	check(t, err)
	if v.Total != 2 || v.Indexed != 0 || v.Files != 1 || v.IndexedFiles != 1 || len(v.Databases) != 2 || v.LastIndexedAt == nil {
		t.Fatalf("wrong totals: %+v", v)
	}
	if v.Databases[0].LastIndexedAt != nil || v.Databases[1].IndexedFiles != 1 || v.Databases[1].DatabaseID != b.db.ID {
		t.Fatalf("wrong owners: %+v", v.Databases)
	}
	accepted, err = all.Submit(ctx, Request{All: true})
	check(t, err)
	if accepted.Accepted != 2 || accepted.Skipped != 1 || len(accepted.TaskIDs) != 2 {
		t.Fatal(accepted)
	}
	waitJob(t, a, accepted.TaskIDs[0], tasks.Done)
	waitJob(t, b, accepted.TaskIDs[1], tasks.Done)
	v, err = all.Overview(ctx)
	check(t, err)
	if v.Indexed != 2 || v.Pending != 0 {
		t.Fatalf("unexpected coverage: %+v", v)
	}
}

func TestAmbiguousIndexTargetRejectedBeforeEnqueue(t *testing.T) {
	ctx := t.Context()
	a, first, _ := testIndex(t)
	b, second, _ := testIndex(t)
	p := create(t, first, "Original")
	edit, err := second.PreparePost(ctx, p.ID, testAuthor, library.NewPost{Title: "Copy"}.Patch(), nil)
	check(t, err)
	_, err = second.SavePost(ctx, edit, "")
	check(t, err)
	req := Request{PostIDs: []string{p.ID}}
	_, err = (Collection{a, b}).Submit(ctx, req)
	if !errors.Is(err, library.ErrConflict) || len(a.queue.List())+len(b.queue.List()) != 0 {
		t.Fatalf("ambiguous write started: %v", err)
	}
	result, err := b.Submit(ctx, req)
	check(t, err)
	waitJob(t, b, result.TaskID, tasks.Done)
	if len(a.queue.List()) != 0 {
		t.Fatal("explicitly scoped request reached the other library")
	}
}

func TestAttachedIndexUsesPrimaryRulesAndLocalProgress(t *testing.T) {
	ctx := t.Context()
	a, first, _ := testIndex(t)
	b, second, _ := testIndex(t)
	own, err := b.Update(ctx, Patch{OnCreate: &Options{Image: true}})
	check(t, err)
	b.UseRules(a)
	cfg, err := b.Update(ctx, Patch{OnSync: &Options{Text: true}, Count: &RulePatch{Enabled: new(true), Every: new(5)}})
	check(t, err)
	got, err := a.Settings(ctx)
	check(t, err)
	if got != cfg || !got.OnSync.Text || got.OnCreate.Image {
		t.Fatalf("unexpected primary rules: %+v", got)
	}
	p := create(t, second, "Synced")
	check(t, b.Synced(ctx, []string{p.ID}))
	jobs := b.queue.List()
	if len(jobs) != 1 {
		t.Fatal(jobs)
	}
	waitJob(t, b, jobs[0].ID, tasks.Done)
	create(t, first, "single")
	for range 5 {
		create(t, second, "batch")
	}
	now := time.Now().UTC()
	check(t, a.CheckRules(ctx, now))
	check(t, b.CheckRules(ctx, now))
	all := Collection{a, b}
	v, err := all.Overview(ctx)
	check(t, err)
	if v.Reminder == nil || !v.Reminder.Count || v.Databases[0].Reminder != nil || v.Databases[1].Reminder == nil || v.Unindexed != 6 || v.Schedule.NextCount != 10 {
		t.Fatalf("wrong reminders: %+v", v)
	}
	check(t, b.Dismiss(ctx, true))
	got, err = a.Settings(ctx)
	check(t, err)
	if got.Reminders {
		t.Fatal("global preference did not reach primary")
	}
	b.UseRules(nil)
	got, err = b.Settings(ctx)
	check(t, err)
	if got != own {
		t.Fatalf("attached settings overwritten: %+v", got)
	}
	vb, err := b.Overview(ctx)
	check(t, err)
	if vb.Indexed != 1 || vb.Reminder != nil || len(a.queue.List()) != 0 {
		t.Fatalf("wrong local progress: %+v", vb)
	}
}
