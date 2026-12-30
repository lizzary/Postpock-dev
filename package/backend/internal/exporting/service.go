package exporting

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"postpock/internal/library"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
	"postpock/internal/zipstream"
)

type Service struct {
	lib    *library.Service
	tasks  *tasks.Scheduler
	gate   *workspace.Gate
	mu     sync.Mutex
	direct []registration
}

type registration struct {
	token   string
	archive *zipstream.Archive
	files   owners
}

func New(lib *library.Service, queue *tasks.Scheduler, gate *workspace.Gate) *Service {
	return &Service{lib: lib, tasks: queue, gate: gate}
}

type Accepted struct {
	TaskID string `json:"taskId"`
}

func (s *Service) Submit(ctx context.Context, req Request, lang string) (Accepted, error) {
	return s.SubmitForKey(ctx, req, lang, "")
}

func (s *Service) SubmitForKey(ctx context.Context, req Request, lang, keyID string) (Accepted, error) {
	return Collection{s}.SubmitForKey(ctx, req, lang, keyID)
}

func (c Collection) SubmitForKey(ctx context.Context, req Request, lang, keyID string) (Accepted, error) {
	req.Mode = ResolveMode(req.Mode)
	req.keyID = keyID
	sel, err := c.selectAuthors(ctx, req)
	if err != nil {
		return Accepted{}, err
	}
	authors, err := sel.check(ctx, req.AuthorIDs)
	if err != nil {
		return Accepted{}, err
	}
	now := time.Now()
	job := tasks.Job{Type: "export", Unit: "files", OwnerID: keyID, ExportMode: req.Mode}
	for _, p := range sel[1:] {
		job.DatabaseIDs = append(job.DatabaseIDs, p.service.lib.DatabaseID())
	}
	job.Run = func(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
		t.Progress("planning", 0, 0)
		entries, origins, err := sel.taskPlan(ctx, lang, now)
		if err != nil {
			var field library.InvalidField
			var problems Problems
			if errors.As(err, &field) || errors.As(err, &problems) {
				err = tasks.Fail("invalid", err)
			} else if errors.Is(err, library.ErrNotFound) {
				err = tasks.Fail("notFound", err)
			}
			return nil, err
		}
		var files, posts int64
		for _, e := range entries {
			if !e.IsDir() {
				files++
			}
			if e.Data != nil {
				posts++
			}
		}
		if files == 0 {
			return nil, tasks.Fail("notFound", errors.New("no files in export selection"))
		}
		if err := origins.verify(ctx, t, entries, files); err != nil {
			return nil, err
		}
		archive, err := zipstream.New(entries)
		if err != nil {
			return nil, err
		}
		if err := t.Commit(); err != nil {
			return nil, err
		}
		t.SetDownload(func(ctx context.Context) io.ReadSeekCloser {
			return origins.reader(ctx, archive)
		})
		result := tasks.Result{"files": files, "bytes": archive.Size()}
		if req.Mode == ModePosts {
			result["posts"] = posts
		}
		return result, nil
	}
	if len(authors) == 1 {
		job.AuthorID, job.Author = authors[0].ID, authors[0].Name
	} else {
		job.Authors = authors
	}
	id, err := sel[0].service.tasks.Submit(job)
	return Accepted{TaskID: id}, err
}

// Validate against the same snapshot used for task labels. Planning will
// recheck the selection when this job reaches the front of its lane.
func check(ctx context.Context, lib *library.Service, req Request) ([]tasks.Author, error) {
	sel, err := single(lib).selectAuthors(ctx, req)
	if err != nil {
		return nil, err
	}
	return sel.check(ctx, req.AuthorIDs)
}

func (sel selection) taskPlan(ctx context.Context, lang string, now time.Time) ([]zipstream.Entry, owners, error) {
	for _, p := range sel {
		g := p.service.gate
		release, err := g.EnterTask(ctx)
		if err != nil {
			return nil, nil, err
		}
		defer release()
	}
	return sel.plan(ctx, lang, now)
}

func (files owners) verify(ctx context.Context, t *tasks.Task, entries []zipstream.Entry, total int64) error {
	var done int64
	t.Progress("verifying", 0, total)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := files[e.FileID].verifyFile(ctx, e); err != nil {
			if errors.Is(err, library.ErrNotFound) {
				return tasks.Fail("notFound", fmt.Errorf("verify %s: %w", e.FileID, err))
			}
			return err
		}
		done++
		t.Progress("verifying", done, total)
	}
	return nil
}

func (src owner) verifyFile(ctx context.Context, e zipstream.Entry) error {
	if e.Data != nil {
		return nil
	}
	release, err := src.gate.EnterTask(ctx)
	if err != nil {
		return err
	}
	defer release()
	if src.generation != src.gate.Generation() {
		return workspace.ErrSwitching
	}
	f, _, err := src.lib.OpenFile(ctx, e.FileID)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if info.Size() != e.Size {
		return tasks.Fail("checksum", fmt.Errorf("size changed for %s", e.FileID))
	}
	return nil
}

// Multi-selection downloads aren't tasks. Retain only the last few plans
// in this library so retries can reuse their names and byte positions.
func (s *Service) Register(ctx context.Context, ids []string) (string, error) {
	return Collection{s}.Register(ctx, ids)
}

func (c Collection) Register(ctx context.Context, ids []string) (string, error) {
	entries, files, err := c.download(ctx, ids)
	if err != nil {
		return "", err
	}
	a, err := zipstream.New(entries)
	if err != nil {
		return "", err
	}
	s := c[slices.IndexFunc(c, func(s *Service) bool { return s.lib == files[ids[0]].lib })]
	token := "download_" + ulid.Make().String()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.direct) == 32 {
		s.direct = slices.Delete(s.direct, 0, 1)
	}
	s.direct = append(s.direct, registration{token, a, files})
	return token, nil
}

func (s *Service) Open(ctx context.Context, token string) (io.ReadSeekCloser, error) {
	return Collection{s}.Open(ctx, token)
}

func (c Collection) Open(ctx context.Context, token string) (io.ReadSeekCloser, error) {
	for _, s := range c {
		s.mu.Lock()
		for _, r := range s.direct {
			if r.token == token {
				s.mu.Unlock()
				for _, src := range r.files {
					if src.generation != src.gate.Generation() || !slices.ContainsFunc(c, func(s *Service) bool { return s.lib == src.lib }) {
						return nil, library.ErrNotFound
					}
				}
				return r.files.reader(ctx, r.archive), nil
			}
		}
		s.mu.Unlock()
	}
	return nil, library.ErrNotFound
}

// The handle outlives the lease. Do not hold a gate while waiting on the
// HTTP client, or open a subsequent file from a replacement library.
func (files owners) reader(ctx context.Context, a *zipstream.Archive) io.ReadSeekCloser {
	return a.Reader(func(id string) (io.ReadSeekCloser, error) {
		src, ok := files[id]
		if !ok {
			return nil, library.ErrNotFound
		}
		release, err := src.gate.Enter(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
		if src.generation != src.gate.Generation() {
			return nil, workspace.ErrSwitching
		}
		f, _, err := src.lib.OpenFile(ctx, id)
		return f, err
	})
}
