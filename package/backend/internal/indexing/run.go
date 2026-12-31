package indexing

import (
	"context"
	"database/sql"
	"errors"

	"postpock/internal/events"
	"postpock/internal/library"
	"postpock/internal/models"
	"postpock/internal/store"
	"postpock/internal/tasks"
)

func (j *job) run(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
	defer j.release()
	counts := tasks.Result{"indexed": 0, "failed": 0, "skipped": 0}
	done, total := int64(0), int64(len(j.items))
	for _, kind := range []string{"text", "image"} {
		stage := indexStage(kind)
		var pending []target
		for _, target := range j.items {
			if target.kind == kind {
				pending = append(pending, target)
			}
		}
		for len(pending) > 0 {
			if err := ctx.Err(); err != nil {
				return counts, err
			}
			item := pending[0]
			pending = pending[1:]
			t.Progress(stage, done, total)
			status, err := j.one(ctx, item, func() { t.Progress("loading-model", done, total) })
			switch {
			case errors.Is(err, errChanged):
				// Re-read only after giving the other waiting articles a turn.
				pending = append(pending, item)
				continue
			case errors.Is(err, sql.ErrNoRows), errors.Is(err, library.ErrNotFound):
				status = "skipped"
			case errors.Is(err, models.ErrGone):
				return counts, tasks.Fail("modelGone", err)
			case errors.Is(err, models.ErrGPU):
				return counts, tasks.Fail("gpuUnavailable", err)
			case errors.Is(err, models.ErrMemory):
				return counts, tasks.Fail("modelMemory", err)
			case errors.Is(err, models.ErrRuntime):
				return counts, tasks.Fail("modelRuntime", err)
			case store.DiskFull(err):
				return counts, tasks.Fail("diskFull", err)
			case err != nil:
				return counts, err
			}
			j.mu.Lock()
			if j.queued[item.key()] == j {
				delete(j.queued, item.key())
			}
			j.mu.Unlock()
			j.bus.Publish(events.Change{Topic: events.Index, PostIDs: []string{item.post}, Progress: true})
			counts[status]++
			done++
			t.Progress(stage, done, total)
		}
	}
	return counts, nil
}

func indexStage(kind string) string {
	if kind == "image" {
		return "indexing-images"
	}
	return "indexing-text"
}

func (j *job) one(ctx context.Context, t target, loading func()) (string, error) {
	if !j.owns(t.key()) {
		return "skipped", nil
	}
	m, err := j.load(ctx, t)
	if err != nil {
		return "", err
	}
	if err := j.infer(ctx, m, loading); err != nil {
		return "", err
	}
	status := indexed
	if m.reason != "" {
		status = failed
	}
	err = j.models.WithCurrent([]models.Spec{m.spec}, func() error {
		release, err := j.gate.EnterTask(ctx)
		if err != nil {
			return err
		}
		defer release()
		if !j.owns(t.key()) {
			return sql.ErrNoRows
		}
		return j.db.Write(ctx, func(tx *sql.Tx) error { return m.save(ctx, tx) })
	})
	return status, err
}
