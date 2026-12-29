package syncing

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector"
	"postpock/internal/tasks"
)

func TestCheckCalendarDays(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	must(t, err)
	for day, hours := range map[string]int{"2024-02-29": 24, "2024-03-10": 23, "2024-11-03": 25} {
		r, err := (Scope{From: &day, To: &day}).checkRange(zone)
		must(t, err)
		start, err := time.ParseInLocation(time.DateOnly, day, zone)
		must(t, err)
		end := start.Add(time.Duration(hours) * time.Hour)
		if !r.days.Contains(start.UTC()) || !r.days.Contains(end.Add(-time.Nanosecond)) ||
			r.days.Contains(start.Add(-time.Nanosecond)) || r.days.Contains(end) || r.days.Contains(time.Time{}) {
			t.Fatalf("wrong local day %s: %+v", day, r.days)
		}
	}
}

func TestCheckMidnightTransitions(t *testing.T) {
	for _, tc := range []struct {
		name, day string
		start     time.Time
		hours     int
	}{
		{"America/Santiago", "2025-09-07", time.Date(2025, 9, 7, 4, 0, 0, 0, time.UTC), 23},
		{"America/Havana", "2025-11-02", time.Date(2025, 11, 2, 4, 0, 0, 0, time.UTC), 25},
	} {
		zone, err := time.LoadLocation(tc.name)
		must(t, err)
		r, err := (Scope{From: &tc.day, To: &tc.day}).checkRange(zone)
		must(t, err)
		if !r.days.From.Equal(tc.start) || !r.days.Until.Equal(tc.start.Add(time.Duration(tc.hours)*time.Hour)) {
			t.Errorf("wrong day in %s: %+v", tc.name, r.days)
		}
	}
}

func TestCheckRangeContinuity(t *testing.T) {
	last := time.Date(2024, 2, 29, 13, 0, 0, 123000000, time.UTC)
	now := last.AddDate(0, 0, 10)
	previous := last.UnixMilli()
	incremental := checkRange{sinceLastSync: true}
	span, next := incremental.resolve(nil, now)
	if span != (connector.PostRange{}) || !next.Equal(now) {
		t.Fatalf("first check: %+v through %v", span, next)
	}
	span, next = incremental.resolve(&previous, now)
	if !span.Contains(last.Truncate(time.Second)) || span.Contains(last.Add(-time.Second)) ||
		span.Contains(now.Add(time.Second)) || !next.Equal(now) {
		t.Fatalf("incremental check: %+v through %v", span, next)
	}
	for _, tc := range []struct {
		from, to string
		want     time.Time
	}{
		{"2024-02-01", "2024-02-27", last}, // Older than the last check.
		{"2024-03-04", "", last},           // Several days would be skipped.
		{"2024-02-29", "2024-03-01", time.Date(2024, 3, 2, 0, 0, 0, 0, time.UTC)},
		{"2024-02-20", "", now},
	} {
		s := Scope{From: &tc.from}
		if tc.to != "" {
			s.To = &tc.to
		}
		r, err := s.checkRange(time.UTC)
		must(t, err)
		if _, got := r.resolve(&previous, now); !got.Equal(tc.want) {
			t.Errorf("checking %s to %s: through %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func (f *fixture) checkPeriod(t *testing.T, s Scope) tasks.View {
	t.Helper()
	if len(s.PlatformIDs) == 0 {
		s.AuthorIDs = []string{f.id}
	}
	a, err := f.Checks(t.Context(), s)
	must(t, err)
	return f.await(t, a.TaskIDs[0])
}

func TestDateCheckMergesOnlyReadItems(t *testing.T) {
	ctx := t.Context()
	from := time.Date(2024, 2, 29, 0, 0, 0, 0, time.Local)
	until := from.AddDate(0, 0, 2)
	f := setupServer(t, &platformServer{count: 4, published: []time.Time{
		until.UTC(), until.Add(-time.Millisecond).UTC(), from.UTC(), from.Add(-time.Millisecond).UTC(),
	}})
	expect(t, f.checkPeriod(t, Scope{SinceLastSync: true}), tasks.Done, "unsynced", 4)
	a, err := f.Submit(ctx, f.selected(false)[:1], false)
	must(t, err)
	expect(t, f.await(t, a.TaskIDs[0]), tasks.Done, "saved", 1)
	_, err = f.SetIgnored(ctx, []Target{{f.id, "4"}}, true)
	must(t, err)
	before := f.items(t)
	f.remote.version.Store(1)
	f.remote.denied.Store(3)
	v := f.checkPeriod(t, Scope{From: new("2024-02-29"), To: new("2024-03-01")})
	expect(t, v, tasks.Done, "unsynced", 1)
	if v.Result["unavailable"] != 1 || v.Result["synced"] != 0 || v.Result["ignored"] != 0 {
		t.Fatalf("counted posts outside the check: %+v", v)
	}
	after := f.items(t)
	if len(after) != 4 || !reflect.DeepEqual(after[0], before[0]) || !reflect.DeepEqual(after[3], before[3]) ||
		after[1].Title != "Original 2 v1" || after[2].Status != "unavailable" {
		t.Fatalf("incorrect merge: %+v", after)
	}
	f.expectCounts(t, Counts{Synced: 1, Unsynced: 1, Unavailable: 1, Ignored: 1})
	// Even an empty partial result must keep the entire checklist intact.
	f.sites["fanbox"].Platform = emptyListing{f.sites["fanbox"].Platform}
	expect(t, f.checkPeriod(t, Scope{From: new("2024-02-29")}), tasks.Done, "unsynced", 0)
	if !reflect.DeepEqual(after, f.items(t)) {
		t.Fatal("empty partial check modified existing items")
	}
	expect(t, f.check(t), tasks.Done, "synced", 1)
	if items := f.items(t); len(items) != 1 || !items[0].Hidden || *items[0].Reason != "gone" {
		t.Fatalf("full refresh did not reconcile missing posts: %+v", items)
	}
}

func TestIncrementalCheckCatchesGapAfterReopen(t *testing.T) {
	ctx := t.Context()
	start := time.Date(2024, 2, 28, 12, 0, 0, 0, time.Local)
	f := setupServer(t, &platformServer{count: 3, published: []time.Time{
		start.AddDate(0, 0, 2), start.AddDate(0, 0, 1), start,
	}})
	expect(t, f.checkPeriod(t, Scope{From: new("2024-02-28"), To: new("2024-02-28")}), tasks.Done, "unsynced", 1)
	expect(t, f.checkPeriod(t, Scope{From: new("2024-03-01")}), tasks.Done, "unsynced", 1)
	before, err := f.Checklists(ctx, []string{f.id})
	must(t, err)
	if len(before[0].Items) != 2 || before[0].Items[0].RemoteID != "1" || before[0].Items[1].RemoteID != "3" {
		t.Fatalf("expected a gap on leap day: %+v", before)
	}
	f.close()
	f.open(t)
	incremental := Scope{SinceLastSync: true}
	f.remote.failList.Store(403)
	expect(t, f.checkPeriod(t, incremental), tasks.Failed, "failed", 1)
	after, err := f.Checklists(ctx, []string{f.id})
	must(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("failed check advanced the checklist")
	}
	f.remote.failList.Store(0)
	expect(t, f.checkPeriod(t, incremental), tasks.Done, "unsynced", 2)
	if items := f.items(t); len(items) != 3 || items[1].RemoteID != "2" {
		t.Fatalf("missing leap day post: %+v", items)
	}
	expect(t, f.checkPeriod(t, incremental), tasks.Done, "unsynced", 0)
	f.expectCounts(t, Counts{Unsynced: 3})
}

func TestIncrementalCheckUsesEachAuthorsCheckpoint(t *testing.T) {
	f := setup(t, 1)
	// The existing author was checked after the platform post was published.
	// The new author in the same platform job still needs a complete listing.
	must(t, f.db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO authors(id,platform_id,handle,name)
			SELECT 'existing',pk,'artist','Existing' FROM platforms WHERE id='fanbox';
			INSERT INTO checklists SELECT pk,? FROM authors WHERE id='existing'`, time.Now().UnixMilli())
		return err
	}))
	v := f.checkPeriod(t, Scope{PlatformIDs: []string{"fanbox"}, SinceLastSync: true})
	expect(t, v, tasks.Done, "unsynced", 1)
	if v.Total != 2 || v.Result["failed"] != 0 || len(f.items(t)) != 1 {
		t.Fatalf("wrong author ranges: %+v", v)
	}
}

type observedListing struct {
	connector.Platform
	span, batch connector.PostRange
}

func (l *observedListing) OpenBatch(a connector.Author, ids []string, span connector.PostRange) connector.Batch {
	l.batch = span
	return l.Platform.OpenBatch(a, ids, span)
}

func (l *observedListing) Posts(ctx context.Context, page pw.Page, a connector.Author, span connector.PostRange, limit *connector.Limiter, progress func(int)) ([]connector.Post, error) {
	l.span = span
	return l.Platform.Posts(ctx, page, a, span, limit, progress)
}

func TestUpdateCheckStopsAtOldestSelection(t *testing.T) {
	ctx := t.Context()
	start := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	f := setupServer(t, &platformServer{count: 3, published: []time.Time{
		start.Add(time.Hour), start, start.Add(-time.Hour),
	}})
	expect(t, f.check(t), tasks.Done, "unsynced", 3)
	expect(t, f.run(t, false, false), tasks.Done, "saved", 3)
	listing := &observedListing{Platform: f.sites["fanbox"].Platform}
	f.sites["fanbox"].Platform = listing
	a, err := f.Submit(ctx, f.selected(false)[:2], true)
	must(t, err)
	expect(t, f.await(t, a.TaskIDs[0]), tasks.Done, "unchanged", 2)
	if !listing.span.From.Equal(start) || listing.batch != listing.span || f.remote.read.Load() != 3 {
		t.Fatalf("selected updates used %+v and %+v, total detail requests %d", listing.span, listing.batch, f.remote.read.Load())
	}
	// A changed publication date can move a post outside the fast listing.
	// The worker must then check its detail instead of assuming it disappeared.
	must(t, f.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE checklist_items SET published_at=published_at+1000 WHERE remote_id='1'")
		return err
	}))
	a, err = f.Submit(ctx, f.selected(false)[:1], true)
	must(t, err)
	expect(t, f.await(t, a.TaskIDs[0]), tasks.Done, "unchanged", 1)
	if f.remote.read.Load() != 4 {
		t.Fatal("missing post was not checked individually")
	}
}
