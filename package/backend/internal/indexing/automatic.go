package indexing

import (
	"context"
	"database/sql"
	"errors"

	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/models"
	"postpock/internal/tasks"
)

func (s *Service) Synced(ctx context.Context, posts []string) error {
	release, err := s.gate.EnterTask(ctx)
	if err != nil {
		return err
	}
	defer release()
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	o := settings.OnSync
	if !o.Text && !o.Image {
		return nil
	}
	_, err = s.Automatic(ctx, Request{PostIDs: posts, Text: &o.Text, Image: &o.Image, Files: &o.Files})
	return err
}

// Prepare the proposed post and the newly attached originals while they are
// still staged. Existing files are immutable and keep their own index entries.
func (s *Service) staged(ctx context.Context, e *library.Edit, files []filestore.File, path func(filestore.File) string) ([]*material, error) {
	c := s.current()
	release, err := s.gate.EnterTask(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	settings, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	o := settings.OnCreate
	var pending, images []*material
	p := e.IndexPost()
	if o.Text && c.text.ID != "" {
		m := &material{spec: c.text}
		err = s.db.Read(ctx, func(tx *sql.Tx) error {
			if err := m.article(ctx, tx, p); err != nil {
				return err
			}
			if p.Revision != 0 {
				return m.reuse(ctx, tx)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		pending = append(pending, m)
	}
	if o.Files {
		added := make(map[string]bool, len(files))
		for _, f := range files {
			added[f.ID] = true
			if d := e.Documents[f.ID]; d != nil && o.Text && c.text.ID != "" {
				m := &material{spec: c.text, post: p.ID}
				m.document(f, d)
				pending = append(pending, m)
			}
		}
		if o.Image && c.image.ID != "" {
			for _, f := range p.Files {
				if (f.ImagePosition != nil || f.Kind == "video") && added[f.ID] {
					m := &material{spec: c.image, post: p.ID, file: f.ID, revision: 1, path: path(f.File), images: []imageSource{{atMS: -1}}}
					if f.Kind == "video" {
						m.video = &f.Info
					}
					images = append(images, m)
				}
			}
		}
	}
	return append(pending, images...), nil
}

// An import can be retried from the original Markdown. Unlike an editor
// submission it must abort on an indexing error or cancellation.
func (s *Service) Import(ctx context.Context, e *library.Edit, files []filestore.File, path func(filestore.File) string, commit func() error) error {
	items, err := s.staged(ctx, e, files, path)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return commit()
	}
	var used []models.Spec
	for _, m := range items {
		// A password-protected document brings its reason along and is saved
		// with it, like a video that has no readable frame. Trying again would
		// not change that, unlike a failed inference.
		known := m.reason
		if err := s.infer(ctx, m, func() {}); err != nil {
			return err
		}
		if m.reason != known && m.reason != "frameUnavailable" {
			return errors.New(m.reason)
		}
		if len(used) == 0 || used[len(used)-1].Kind != m.spec.Kind {
			used = append(used, m.spec)
		}
	}
	return s.models.WithCurrent(used, func() error {
		e.WriteIndex = func(ctx context.Context, tx *sql.Tx) error {
			for _, m := range items {
				if err := m.save(ctx, tx); err != nil {
					return err
				}
			}
			return nil
		}
		return commit()
	})
}

func (s *Service) Ingest(ctx context.Context, t *tasks.Task, e *library.Edit, files []filestore.File, path func(filestore.File) string, commit func() error) error {
	items, err := s.staged(ctx, e, files, path)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return commit()
	}
	compute := t.IndexContext()
	done := []*material{}
	var used []models.Spec
	var blocked string
	var gpuErr error
	total := int64(len(items))
	for i, m := range items {
		if compute.Err() != nil {
			break
		}
		t.Progress(indexStage(m.spec.Kind), int64(i), total)
		if len(used) == 0 || used[len(used)-1].Kind != m.spec.Kind {
			blocked = ""
		}
		if blocked != "" {
			m.reason = blocked
		} else {
			err = s.infer(compute, m, func() { t.Progress("loading-model", int64(i), total) })
			if compute.Err() != nil {
				break
			}
			switch {
			case errors.Is(err, models.ErrGone):
				continue
			case errors.Is(err, models.ErrGPU):
				blocked = "gpuUnavailable"
				gpuErr = err
			case errors.Is(err, models.ErrMemory):
				blocked = "modelMemory"
			case errors.Is(err, models.ErrRuntime):
				blocked = "modelRuntime"
			case err != nil:
				return err
			}
			if blocked != "" {
				m.reason = blocked
			}
		}
		if len(used) == 0 || used[len(used)-1].Kind != m.spec.Kind {
			used = append(used, m.spec)
		}
		done = append(done, m)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(done) == 0 {
		return commit()
	}

	// Index cancellation leaves completed items usable. The article itself is
	// committed even if its author or active model changed during inference.
	err = s.models.WithCurrent(used, func() error {
		e.WriteIndex = func(ctx context.Context, tx *sql.Tx) error {
			for _, m := range done {
				if err := m.save(ctx, tx); errors.Is(err, errChanged) {
					e.RetryTextIndex = true
				} else if err != nil {
					return err
				}
			}
			return nil
		}
		return commit()
	})
	if errors.Is(err, models.ErrGone) && e.WriteIndex == nil {
		return commit()
	}
	// Surface a device failure only after committing the author's work.
	// A storage error takes precedence because the caller can retry it.
	if err == nil && gpuErr != nil {
		return gpuErr
	}
	return err
}
