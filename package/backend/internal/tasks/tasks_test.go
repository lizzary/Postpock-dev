package tasks

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"postpock/internal/events"
)

func scheduler() *Scheduler {
	return New(2, &events.Bus{}, slog.New(slog.DiscardHandler))
}

func submit(t *testing.T, s *Scheduler, j Job) string {
	t.Helper()
	id, err := s.Submit(j)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func block(ctx context.Context, _ *Task) (Result, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestLanes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := scheduler()
		defer s.Shutdown(t.Context())
		for _, j := range []Job{{Type: "connect"}, {Type: "sync"}, {Type: "status-check"}} {
			if _, err := s.Submit(j); err == nil {
				t.Fatalf("accepted %+v", j)
			}
		}
		cases := []struct {
			kind, platform string
			queue          int
		}{
			{"ingest", "", 0}, {"ingest", "", 0}, {"ingest", "", 1}, {"ingest", "", 2}, {"ingest", "", 3},
			{"export", "", 0}, {"export", "", 0}, {"export", "", 1},
			{"model-download", "", 0}, {"model-download", "", 0}, {"model-download", "", 1},
			{"index", "", 0}, {"index", "", 1},
			{"status-check", "x", 0}, {"update-check", "x", 1}, {"status-check", "fanbox", 0},
			{"sync", "x", 0}, {"sync", "x", 1}, {"sync", "fanbox", 0}, {"sync", "fanbox", 1},
			{"gpu-check", "", 0}, {"gpu-install", "", 1}, {"gpu-remove", "", 2},
			{"snapshot-create", "", 0}, {"snapshot-load", "", 1}, {"snapshot-export", "", 2}, {"snapshot-import", "", 3},
		}
		var ids []string
		var canceled error
		for i, tc := range cases {
			j := Job{Type: tc.kind, Platform: tc.platform, Run: block}
			if i == 3 {
				j.OnCancel = func(cause error) { canceled = cause }
			}
			ids = append(ids, submit(t, s, j))
		}
		synctest.Wait()
		views := func() map[string]View {
			m := map[string]View{}
			for _, v := range s.List() {
				m[v.ID] = v
			}
			if len(m) != len(ids) {
				t.Fatalf("lost tasks: got %d, want %d", len(m), len(ids))
			}
			return m
		}
		all := views()
		for i, id := range ids {
			v := all[id]
			q := cases[i].queue
			if v.Queue != q || (q == 0) != (v.State == Active) || (q > 0) != (v.State == Queued) || (q == 0) != (v.Started != nil) {
				t.Fatalf("lane %+v: %+v", cases[i], v)
			}
		}
		if err := s.Cancel(ids[3]); err != nil || canceled != context.Canceled {
			t.Fatalf("queued cancellation = %v, cause = %v", err, canceled)
		}
		if err := s.Cancel(ids[0]); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		all = views()
		if all[ids[3]].State != Canceled || all[ids[3]].Started != nil || all[ids[0]].State != Canceled ||
			all[ids[2]].State != Active || all[ids[4]].Queue != 1 {
			t.Fatal("did not cancel and promote in submission order")
		}
		s.ClearHistory()
		if got := len(s.List()); got != len(ids)-2 {
			t.Fatalf("clear history left %d entries", got)
		}
	})
}

func TestProgressAndCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := scheduler()
		sub := s.bus.Subscribe()
		defer sub.Close()
		ctrl := make(chan *Task, 1)
		finish := make(chan struct{})
		id := submit(t, s, Job{Type: "ingest", AuthorID: "a_1", PostID: "p_1", Unit: "files", Total: 3,
			Run: func(ctx context.Context, task *Task) (Result, error) {
				ctrl <- task
				<-finish
				return Result{"saved": 1}, ctx.Err()
			}})
		task := <-ctrl
		check := func(progress bool) {
			t.Helper()
			synctest.Wait()
			select {
			case <-sub.Ready():
				changes := sub.Drain()
				if len(changes) != 1 || changes[0].Topic != events.Tasks || changes[0].Progress != progress {
					t.Fatalf("wrong notification: %+v", changes)
				}
			default:
				t.Fatal("missing task notification")
			}
		}
		check(false)
		task.Progress("preparing", 1, 3)
		task.Progress("preparing", 2, 3)
		time.Sleep(499 * time.Millisecond)
		synctest.Wait()
		select {
		case <-sub.Ready():
			t.Fatal("progress pushed early")
		default:
		}
		if v := s.List()[0]; v.Done != 2 || v.Total != 3 || v.AuthorID != "a_1" || v.PostID != "p_1" || v.Unit != "files" {
			t.Fatalf("stale progress: %+v", v)
		}
		time.Sleep(time.Millisecond)
		check(true)
		task.Progress("preparing", 3, 3)
		task.Progress("extracting", 0, 1)
		check(false)
		if err := task.Commit(); err != nil {
			t.Fatal(err)
		}
		check(false)
		if v := s.List()[0]; v.Stage != "committing" || v.Cancelable || s.Cancel(id) != ErrConflict {
			t.Fatalf("interrupted commit: %+v", v)
		}
		deadline, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if err := s.Shutdown(deadline); err != context.DeadlineExceeded {
			t.Fatalf("ignored shutdown deadline: %v", err)
		}
		close(finish)
		synctest.Wait()
		check(false)
		if v := s.List()[0]; v.State != Done || v.Result["saved"] != 1 || s.Cancel(id) != ErrConflict {
			t.Fatalf("lost committed work: %+v", v)
		}
		if _, err := s.Submit(Job{Type: "ingest", Run: block}); err != ErrStopped {
			t.Fatalf("accepted work after shutdown: %v", err)
		}
	})
}

func TestSwitchDrainsOldLibraryAndKeepsDownloads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := scheduler()
		model := submit(t, s, Job{Type: "model-download", Run: block})
		causes := make(chan error, 3)
		job := Job{Type: "ingest", Run: func(ctx context.Context, task *Task) (Result, error) {
			<-ctx.Done()
			causes <- task.Commit()
			return nil, ctx.Err()
		}, OnCancel: func(cause error) { causes <- cause }}
		for range 3 {
			submit(t, s, job)
		}
		cleanup := make(chan struct{})
		job.OnCancel = func(cause error) { <-cleanup }
		id := submit(t, s, job)
		result := make(chan error, 2)
		go func() { result <- s.Cancel(id) }()
		synctest.Wait()
		go func() { result <- s.CancelLibrary(t.Context()) }()
		synctest.Wait()
		if len(result) != 0 {
			t.Fatal("switch returned before cleanup")
		}
		close(cleanup)
		for range 2 {
			if err := <-result; err != nil {
				t.Fatal(err)
			}
		}
		if len(causes) != 3 {
			t.Fatalf("stopped %d library tasks", len(causes))
		}
		for range 3 {
			if err := <-causes; err != ErrStopped {
				t.Fatalf("cause: %v", err)
			}
		}
		if list := s.List(); len(list) != 1 || list[0].ID != model || list[0].State != Active {
			t.Fatalf("unexpected switch result: %+v", list)
		}
		submit(t, s, Job{Type: "ingest", Run: block})
		if err := s.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		if list := s.List(); len(list) != 2 || list[0].State != Canceled || list[1].State != Canceled {
			t.Fatalf("incomplete shutdown: %+v", list)
		}
	})
}

func TestCommitAndCancelAreExclusive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := scheduler()
		for range 64 {
			start := make(chan struct{})
			committed, canceled := make(chan error, 1), make(chan error, 1)
			id := submit(t, s, Job{Type: "ingest", Run: func(_ context.Context, task *Task) (Result, error) {
				<-start
				err := task.Commit()
				committed <- err
				return nil, err
			}})
			go func() { <-start; canceled <- s.Cancel(id) }()
			close(start)
			commit, cancel := <-committed, <-canceled
			synctest.Wait()
			v := s.List()[0]
			switch {
			case commit == nil && cancel == ErrConflict && v.State == Done:
			case commit == context.Canceled && cancel == nil && v.State == Canceled:
			default:
				t.Fatalf("commit = %v, cancel = %v, state = %s", commit, cancel, v.State)
			}
		}
	})
}

func TestHistoryAndWorkerFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := scheduler()
		for i := range 205 {
			submit(t, s, Job{Type: "index", Run: func(context.Context, *Task) (Result, error) {
				return Result{"files": int64(i)}, nil
			}})
		}
		synctest.Wait()
		list := s.List()
		if len(list) != 200 || list[0].Result["files"] != 204 || list[199].Result["files"] != 5 {
			t.Fatal("history order or limit")
		}
		*list[0].Started = time.Time{}
		*list[0].Finished = time.Time{}
		list[0].Result["files"] = 0
		if v := s.List()[0]; v.Started.IsZero() || v.Finished.IsZero() || v.Result["files"] != 204 {
			t.Fatal("mutable history")
		}
		s.ClearHistory()
		if got := s.List(); got == nil || len(got) != 0 {
			t.Fatal("empty list must encode as []")
		}
		submit(t, s, Job{Type: "index", Run: func(context.Context, *Task) (Result, error) {
			panic("sensitive input")
		}})
		submit(t, s, Job{Type: "index", Run: func(context.Context, *Task) (Result, error) {
			return nil, Fail("conflict", errors.New("private error"))
		}})
		synctest.Wait()
		list = s.List()
		if len(list) != 2 || list[0].State != Failed || list[0].Error != "conflict" ||
			list[1].State != Failed || list[1].Error != "internal" {
			t.Fatalf("failures: %+v", list)
		}
	})
}

func TestIndependentResourceLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := scheduler()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		for _, acquire := range []func(context.Context) (func(), error){s.Compute, s.Compute, s.Document} {
			release, err := acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
		}
		got := make(chan error, 2)
		go func() { _, err := s.Document(ctx); got <- err }()
		go func() { _, err := s.Compute(ctx); got <- err }()
		synctest.Wait()
		if len(got) != 0 {
			t.Fatal("overcommitted CPU or document slots")
		}
		cancel()
		for range 2 {
			if err := <-got; err != context.Canceled {
				t.Fatalf("waiting for resource: %v", err)
			}
		}
	})
}
