package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/oklog/ulid/v2"

	"postpock/internal/content"
	"postpock/internal/doctext"
	"postpock/internal/filestore"
	"postpock/internal/host"
	"postpock/internal/library"
	"postpock/internal/media"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

type Accepted struct {
	TaskID string `json:"taskId"`
	PostID string `json:"postId"`
}

// The manifest contains no absolute paths, task state, or extracted text.
// A recovery revalidates the edit and regenerates disposable results.
type submission struct {
	ID       string            `json:"id"`
	PostID   string            `json:"postId"`
	AuthorID string            `json:"authorId"`
	Patch    library.PostPatch `json:"patch"`
	Files    []filestore.File  `json:"files"`
}

func (b *submission) dir() string                    { return filestore.Uploads + "/" + b.ID }
func (b *submission) staged(f filestore.File) string { return b.dir() + "/" + f.DiskName() }

func (s *Service) Create(ctx context.Context, author string, in library.NewPost) (Accepted, error) {
	b := submission{PostID: "post_" + ulid.Make().String(), AuthorID: author, Patch: in.Patch()}
	_, job, err := s.submit(ctx, &b)
	return job, err
}

func (s *Service) Update(ctx context.Context, id string, in library.PostPatch) (library.Post, Accepted, error) {
	return s.submit(ctx, &submission{PostID: id, Patch: in})
}

func (s *Service) submit(ctx context.Context, b *submission) (library.Post, Accepted, error) {
	refs := []*string{b.Patch.CoverID}
	if b.Patch.Body != nil {
		for i := range *b.Patch.Body {
			refs = append(refs, &(*b.Patch.Body)[i].FileID)
		}
	}
	files, restore, err := s.claim(refs)
	if err != nil {
		return library.Post{}, Accepted{}, err
	}
	b.Files = files
	edit, err := s.lib.PreparePost(ctx, b.PostID, b.AuthorID, b.Patch, b.Files)
	if err != nil {
		restore()
		return library.Post{}, Accepted{}, err
	}
	if b.AuthorID == "" && len(files) == 0 {
		p, err := s.lib.SavePost(ctx, edit, "")
		return p, Accepted{}, err
	}
	author, err := s.lib.Author(ctx, edit.AuthorID())
	if err != nil {
		restore()
		return library.Post{}, Accepted{}, err
	}
	b.ID = "submission_" + ulid.Make().String()
	if err := s.stage(b); err != nil {
		restore()
		return library.Post{}, Accepted{}, err
	}
	job, err := s.enqueue(b, edit, author)
	if err != nil {
		s.unstage(b, b.Files)
		restore()
		return library.Post{}, Accepted{}, err
	}
	return library.Post{}, Accepted{job, b.PostID}, nil
}

func (s *Service) stage(b *submission) (err error) {
	if err = s.root.Mkdir(b.dir(), 0700); err != nil {
		return err
	}
	moved := 0
	defer func() {
		if err != nil {
			s.unstage(b, b.Files[:moved])
		}
	}()
	for _, f := range b.Files {
		if err = s.root.Rename(f.Temporary(), b.staged(f)); err != nil {
			return err
		}
		moved++
	}
	name := b.dir() + "/submission.tmp"
	out, err := s.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(out).Encode(b); err == nil {
		err = out.Sync()
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	return s.root.Rename(name, b.dir()+"/submission.json")
}

func (s *Service) unstage(b *submission, files []filestore.File) {
	for _, f := range files {
		if err := s.root.Rename(b.staged(f), f.Temporary()); err != nil {
			s.log.Error("Restore staged upload", "error", err)
			return
		}
	}
	s.clear(b)
}

func (s *Service) clear(b *submission) bool {
	if err := s.root.RemoveAll(b.dir()); err != nil {
		s.log.Warn("Remove submission", "submissionId", b.ID, "error", err)
		return false
	}
	return true
}

func (s *Service) discard(b *submission) {
	if !s.clear(b) {
		return
	}
	for _, f := range b.Files {
		if f.Valid() {
			if err := media.RemoveThumbnails(s.root, f.ID); err != nil {
				s.log.Warn("Remove preview", "error", err)
			}
		}
	}
}

func (s *Service) enqueue(b *submission, e *library.Edit, author library.Author) (string, error) {
	cancel := func(cause error) {
		if errors.Is(cause, context.Canceled) {
			s.discard(b)
		}
	}
	return s.tasks.Submit(tasks.Job{
		Type: "ingest", AuthorID: author.ID, Author: author.Name, PostID: b.PostID, Unit: "files", Total: int64(len(b.Files)), OnCancel: cancel,
		Run: func(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
			err := s.run(ctx, t, b, e)
			if err != nil {
				if errors.Is(err, library.ErrNotFound) {
					s.discard(b)
				} else {
					cancel(context.Cause(ctx))
				}
				return nil, taskError(err)
			}
			return tasks.Result{"saved": 1, "files": int64(len(b.Files))}, nil
		},
	})
}

func taskError(err error) error {
	switch {
	case host.DiskFull(err), store.DiskFull(err):
		return tasks.Fail("diskFull", err)
	case errors.Is(err, library.ErrConflict):
		return tasks.Fail("conflict", err)
	case errors.Is(err, library.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return tasks.Fail("notFound", err)
	case errors.Is(err, workspace.ErrSwitching):
		return tasks.Fail("switching", err)
	case errors.Is(err, workspace.ErrBusy):
		return tasks.Fail("busy", err)
	}
	return err
}

func (s *Service) run(ctx context.Context, t *tasks.Task, b *submission, e *library.Edit) error {
	select {
	case <-s.ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	total := int64(len(b.Files))
	for i, f := range b.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		file := b.staged(f)
		if f.Kind == "image" || f.Kind == "video" {
			t.Progress("preparing", int64(i), total)
			if err := s.preview(ctx, file, f); err != nil {
				return err
			}
		}
		if f.Kind == "attachment" && doctext.Supported(f.Filename()) {
			t.Progress("extracting", int64(i), total)
			doc, err := s.extract(ctx, file, f.Filename())
			if err != nil {
				return err
			}
			e.Documents[f.ID] = doc
		}
		t.Progress("preparing", int64(i+1), total)
	}
	release, err := s.gate.EnterTask(ctx)
	if err != nil {
		return err
	}
	defer release()
	if err := t.Commit(); err != nil {
		return err
	}
	return s.commit(ctx, b, e)
}

func (s *Service) preview(ctx context.Context, name string, f filestore.File) error {
	release, err := s.tasks.Compute(ctx)
	if err != nil {
		return err
	}
	defer release()
	return s.preparePreview(ctx, name, f)
}

func (s *Service) preparePreview(ctx context.Context, name string, f filestore.File) error {
	src, err := filestore.Open(s.root, name)
	if err != nil {
		return err
	}
	defer src.Close()
	if err = s.media.Prepare(ctx, s.root, src, f.ID, f.Info); err != nil && !errors.Is(err, media.ErrNoPreview) && ctx.Err() == nil {
		s.log.Warn("Prepare preview", "fileId", f.ID, "error", err)
	}
	return ctx.Err()
}

func (s *Service) extract(ctx context.Context, file, name string) (*library.Document, error) {
	release, err := s.tasks.Document(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	src, err := filestore.Open(s.root, file)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	text, reason := doctext.Extract(ctx, src, name)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return &library.Document{Text: text, Reason: reason, Indexed: content.Normalize(text)}, nil
}

// Undo only the files this submission installed. Keeping a failed edit
// staged preserves the user's text and files without replacing a newer edit.
func (s *Service) commit(ctx context.Context, b *submission, e *library.Edit) (err error) {
	// Deletion may have completed while a document worker was running.
	// Avoid recreating directories for a missing author. The transaction
	// also checks the target to cover a deletion during the move.
	if _, err := s.lib.Author(ctx, e.AuthorID()); err != nil {
		return err
	}
	installed := map[string]string{}
	defer func() {
		if err != nil {
			for dst, src := range installed {
				err = errors.Join(err, s.root.Rename(dst, src))
			}
		}
	}()
	for _, f := range b.Files {
		dst, err := f.Path(e.AuthorID(), b.PostID)
		if err != nil {
			return err
		}
		src := b.staged(f)
		if err := filestore.Install(s.root, src, dst); err != nil {
			return fmt.Errorf("install %s: %w", f.ID, err)
		}
		installed[dst] = src
	}
	if _, err = s.lib.SavePost(ctx, e, b.ID); err != nil {
		return err
	}
	if s.clear(b) {
		if err := s.lib.ForgetReceipt(ctx, b.ID); err != nil {
			s.log.Warn("Remove submission receipt", "error", err)
		}
	}
	return nil
}
