package indexing

import (
	"testing"
	"time"

	"postpock/internal/models"
	"postpock/internal/tasks"
)

func TestRuleStepsAndReminderRestart(t *testing.T) {
	ctx := t.Context()
	s, lib, provider := testIndex(t)
	cfg, err := s.Update(ctx, Patch{Count: &RulePatch{Enabled: new(true), Every: new(1)}})
	check(t, err)
	if !cfg.Reminders || !cfg.Count.Remind || cfg.Time.Every != 168 {
		t.Fatal(cfg)
	}
	now := time.Now().UTC()
	checkReminder := func(want bool) {
		t.Helper()
		check(t, s.CheckRules(ctx, now))
		got, err := s.Overview(ctx)
		check(t, err)
		step := max(5, got.Settings.Count.Every)
		if got.Schedule.CountStep != step || got.Schedule.NextCount != (got.Unindexed/step+1)*step {
			t.Fatal(got.Schedule)
		}
		if want != (got.Reminder != nil) || want && (!got.Reminder.Count || got.Reminder.Time) {
			t.Fatalf("want reminder %t, got %+v", want, got)
		}
	}
	for range 4 {
		create(t, lib, "title")
	}
	checkReminder(false)
	create(t, lib, "fifth")
	spec := provider.Current("text")
	provider.switchText(models.Spec{})
	checkReminder(false)
	provider.switchText(spec)
	checkReminder(true)
	check(t, s.Dismiss(ctx, false))
	s = New(s.db, s.root, s.gate, s.queue, s.bus, provider)
	checkReminder(false)
	for range 12 {
		create(t, lib, "batch")
	}
	checkReminder(true)
	check(t, s.Dismiss(ctx, false))
	checkReminder(false)
	// Editing a rule starts only that rule over. Temporarily disabling it
	// preserves its settings, and opting out must not disable background work.
	_, err = s.Update(ctx, Patch{Automatic: new(false), Count: &RulePatch{Every: new(10), Background: new(true)}})
	check(t, err)
	checkReminder(false)
	check(t, s.Dismiss(ctx, true))
	cfg, err = s.Update(ctx, Patch{Automatic: new(true)})
	check(t, err)
	if !cfg.Count.Background || cfg.Reminders {
		t.Fatal(cfg)
	}
	checkReminder(false)
	jobs := s.queue.List()
	if len(jobs) != 1 || jobs[0].Type != "index" {
		t.Fatal(jobs)
	}
	v := waitJob(t, s, jobs[0].ID, tasks.Done)
	if v.Result["indexed"] != 17 {
		t.Fatal(v)
	}
	checkReminder(false)
}

func TestTimeRulePersistsAndRequiresWork(t *testing.T) {
	ctx := t.Context()
	s, lib, provider := testIndex(t)
	create(t, lib, "a")
	_, err := s.Update(ctx, Patch{Time: &RulePatch{Enabled: new(true), Every: new(3)}})
	check(t, err)
	_, p, err := s.rulesSnapshot(ctx)
	check(t, err)
	start := p.Since
	if start.IsZero() {
		t.Fatal("missing start time")
	}
	overview, err := s.Overview(ctx)
	check(t, err)
	if due := overview.Schedule.TimeDueAt; due == nil || !due.Equal(start.Add(3*time.Hour)) {
		t.Fatal("wrong first deadline", due)
	}
	examine := func(after time.Duration, want bool) {
		t.Helper()
		check(t, s.CheckRules(ctx, start.Add(after)))
		info, err := s.Overview(ctx)
		check(t, err)
		if want != (info.Reminder != nil) || want && !info.Reminder.Time {
			t.Fatal(after, info.Reminder)
		}
		check(t, s.Dismiss(ctx, false))
	}
	examine(3*time.Hour-time.Second, false)
	examine(3*time.Hour, true)
	s = New(s.db, s.root, s.gate, s.queue, s.bus, provider)
	examine(27*time.Hour-time.Minute, false)
	examine(27*time.Hour, true)
	a, err := s.Submit(ctx, Request{All: true})
	check(t, err)
	waitJob(t, s, a.TaskID, tasks.Done)
	examine(51*time.Hour, false)
	info, err := s.Overview(ctx)
	check(t, err)
	if info.LastIndexedAt == nil || info.Pending != 0 || info.Indexed != 1 {
		t.Fatal(info)
	}
}
