package tasks

import (
	"context"
	"maps"
	"slices"
	"time"
)

// List returns active tasks first, then the lane queues and newest history.
// A caller can keep or modify its snapshot without touching scheduler state.
func (s *Scheduler) List() []View {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]View, 0, len(s.live)+len(s.history))
	for _, t := range s.live {
		if t.view.State == Active && s.includes(&t.view) {
			out = append(out, t.view)
		}
	}
	queues := make(map[laneKey]int)
	for _, t := range s.live {
		if v := t.view; v.State == Queued && s.includes(&v) {
			queues[t.lane]++
			v.Queue = queues[t.lane]
			out = append(out, v)
		}
	}
	for _, c := range slices.Backward(s.history) {
		if !s.includes(&c.View) {
			continue
		}
		v := c.View
		v.Result = maps.Clone(v.Result)
		out = append(out, v)
	}
	for i := range out {
		out[i].DatabaseIDs = slices.Clone(out[i].DatabaseIDs)
		out[i].Authors = slices.Clone(out[i].Authors)
		out[i].Issues = slices.Clone(out[i].Issues)
		out[i].Imports = slices.Clone(out[i].Imports)
		out[i].ResumeAt = copyTime(out[i].ResumeAt)
		out[i].Started = copyTime(out[i].Started)
		out[i].Finished = copyTime(out[i].Finished)
	}
	return out
}

func copyTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := *t
	return &v
}

func (s *Scheduler) ClearHistory() {
	s.mu.Lock()
	s.history = slices.DeleteFunc(s.history, func(v completion) bool { return s.includes(&v.View) })
	s.mu.Unlock()
	s.changed(false)
}

// Keep canceled entries live until their cleanup returns. In particular,
// a simultaneous switch must wait for an in-progress OnCancel callback.
func (s *Scheduler) Cancel(id string) error {
	s.mu.Lock()
	for _, t := range s.live {
		if t.view.ID != id || !s.includes(&t.view) {
			continue
		}
		if !t.view.Cancelable {
			s.mu.Unlock()
			return ErrConflict
		}
		if t.skipIndex != nil {
			t.skipIndex()
			s.mu.Unlock()
			return nil
		}
		t.view.Cancelable = false
		t.cancel(context.Canceled)
		queued := t.view.State == Queued
		s.mu.Unlock()
		if queued {
			t.execute()
		} else {
			t.s.changed(false)
		}
		return nil
	}
	defer s.mu.Unlock()
	for _, v := range s.history {
		if v.ID == id && s.includes(&v.View) {
			return ErrConflict
		}
	}
	return ErrNotFound
}

// CancelLibrary runs under the exclusive workspace gate, so no new work
// belonging to the outgoing library can arrive while its jobs drain.
func (s *Scheduler) CancelLibrary(ctx context.Context) error {
	return s.cancelLibrary(ctx, nil)
}

// CancelOthers runs inside the exclusive gate during snapshot loading.
// Draining must exclude the calling task and discard staged ingest jobs.
func (t *Task) CancelOthers(ctx context.Context) error {
	return t.s.cancelLibrary(ctx, t)
}

func (s *Scheduler) cancelLibrary(ctx context.Context, except *Task) error {
	if err := s.stop(ctx, stopLibrary, except); err != nil {
		return err
	}
	s.mu.Lock()
	before := len(s.history)
	s.history = slices.DeleteFunc(s.history, func(v completion) bool {
		return s.includes(&v.View) && v.Type != "model-download"
	})
	changed := len(s.history) != before
	s.mu.Unlock()
	if changed {
		s.changed(false)
	}
	return nil
}

func (s *Scheduler) Shutdown(ctx context.Context) error {
	return s.stop(ctx, stopAll, nil)
}

// CancelSync is called with submissions paused while switching primary.
// Keep task history, unrelated work and the global scheduler alive.
func (s *Scheduler) CancelSync() {
	_ = s.stop(context.Background(), stopSync, nil)
}

type stopMode int

const (
	stopLibrary stopMode = iota
	stopSync
	stopAll
)

func (s *Scheduler) stop(ctx context.Context, mode stopMode, except *Task) error {
	s.mu.Lock()
	if mode == stopAll {
		if s.databaseID == "" {
			s.closed = true
		} else {
			s.stopped = true
		}
	}
	var waiting, queued []*Task
	// Mark every queued item before a worker can promote its successor.
	for _, t := range s.live {
		if t == except || !s.includes(&t.view) {
			continue
		}
		if mode == stopLibrary && t.job.Type == "model-download" || mode == stopSync && !t.job.usesConnection() {
			continue
		}
		waiting = append(waiting, t)
		if t.view.Cancelable {
			t.view.Cancelable = false
			if except != nil {
				t.cancel(context.Canceled)
			} else {
				t.cancel(ErrStopped)
			}
			if t.view.State == Queued {
				queued = append(queued, t)
			}
		}
	}
	s.mu.Unlock()

	if len(queued) > 0 {
		go func() {
			for _, t := range queued {
				t.execute()
			}
		}()
	}
	for _, t := range waiting {
		select {
		case <-t.finished:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
