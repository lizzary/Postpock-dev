package ingest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/oklog/ulid/v2"

	"postpock/internal/content"
	"postpock/internal/filestore"
	"postpock/internal/host"
	"postpock/internal/library"
	"postpock/internal/store"
	"postpock/internal/tasks"
)

type ImportRequest struct {
	PlatformID string   `json:"platformId"`
	AuthorID   string   `json:"authorId"`
	Paths      []string `json:"paths" jsonschema:"One or more absolute local .md paths on the PostPock computer."`
}

type ImportAccepted struct {
	TaskID string `json:"taskId"`
}

func (s *Service) Import(ctx context.Context, in ImportRequest, keyID string) (ImportAccepted, error) {
	switch {
	case in.PlatformID == "":
		return ImportAccepted{}, library.InvalidField("platformId")
	case in.AuthorID == "":
		return ImportAccepted{}, library.InvalidField("authorId")
	case len(in.Paths) == 0:
		return ImportAccepted{}, library.InvalidField("paths")
	}
	a, err := s.lib.Author(ctx, in.AuthorID)
	if err != nil {
		return ImportAccepted{}, err
	}
	if a.PlatformID != in.PlatformID {
		return ImportAccepted{}, library.InvalidField("platformId")
	}
	target := library.ImportTarget{PlatformID: a.PlatformID, AuthorID: a.ID, KeyID: keyID}
	id, err := s.tasks.Submit(tasks.Job{
		Type: "import", OwnerID: keyID, Platform: a.PlatformID, AuthorID: a.ID, Author: a.Name,
		Unit: "posts", Total: int64(len(in.Paths)),
		Remove: func(authors, _ []string) bool { return slices.Contains(authors, a.ID) },
		Run: func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
			return s.importBatch(ctx, task, target, in.Paths)
		},
	})
	return ImportAccepted{id}, err
}

func (s *Service) checkTarget(ctx context.Context, d library.ImportTarget) error {
	release, err := s.gate.EnterTask(ctx)
	if err != nil {
		return err
	}
	defer release()
	return s.lib.Read(ctx, func(tx *sql.Tx) error { return s.lib.CheckImport(ctx, tx, d) })
}

// Plan IDs before processing bodies so self-links, forward links and cycles
// work independently of the selection order. No exported ID is ever reused.
func (s *Service) importBatch(ctx context.Context, t *tasks.Task, d library.ImportTarget, paths []string) (tasks.Result, error) {
	result := tasks.Result{"saved": 0, "failed": 0, "files": 0}
	if err := s.checkTarget(ctx, d); err != nil {
		return result, taskError(err)
	}
	type entry struct {
		old, id string
		err     error
	}
	entries := make([]entry, len(paths))
	ids := make(map[string]string)
	for i, path := range paths {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		old, err := importIdentity(path)
		id := "post_" + ulid.Make().String()
		if old != "" {
			if _, duplicate := ids[old]; duplicate {
				err = library.ErrConflict
			} else {
				ids[old] = id
			}
		}
		entries[i] = entry{old, id, err}
	}
	t.Progress("importing-posts", 0, int64(len(paths)))
	for i, e := range entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		var count int
		err := e.err
		if err == nil {
			count, err = s.importPost(ctx, d, paths[i], e.old, e.id, ids)
		}
		if err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			result["failed"]++
			t.ReportImport(tasks.ImportResult{Name: filepath.Base(paths[i]), Reason: importReason(err)})
			s.log.Warn("Import post", "index", i, "error", err)
			continue
		}
		result["saved"]++
		result["files"] += int64(count)
		t.ReportImport(tasks.ImportResult{PostID: e.id})
	}
	if result["saved"] == 0 {
		return result, tasks.Fail("nothingSaved", errors.New("no Markdown post imported"))
	}
	return result, nil
}

var errDocument = errors.New("cannot read attached document")

func importReason(err error) string {
	var field library.InvalidField
	switch {
	case errors.Is(err, os.ErrPermission):
		return "accessDenied"
	case errors.Is(err, os.ErrNotExist), errors.Is(err, library.ErrNotFound):
		return "notFound"
	case errors.Is(err, host.ErrPath), errors.Is(err, host.ErrNetwork), errors.Is(err, filestore.ErrName):
		return "invalidPath"
	case errors.Is(err, library.ErrTooLarge):
		return "tooLarge"
	case errors.Is(err, library.ErrConflict):
		return "conflict"
	case errors.As(err, &field):
		return "invalidMarkdown"
	case host.DiskFull(err), store.DiskFull(err):
		return "diskFull"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "fileChanged"
	case errors.Is(err, errDocument):
		return "unreadableDocument"
	default:
		return "importFailed"
	}
}

func (s *Service) importPost(ctx context.Context, d library.ImportTarget, path, old, id string, ids map[string]string) (int, error) {
	doc, err := readMarkdown(path)
	if err != nil {
		return 0, err
	}
	if doc.ID != old {
		return 0, library.ErrConflict
	}
	d.Existing = remapLinks(doc.Body, ids)
	if err := s.checkTarget(ctx, d); err != nil {
		return 0, err
	}
	// Import has no recoverable manifest. On failure or cancellation no
	// submission can be replayed at startup, and the source stays intact.
	b := &submission{ID: "import_" + ulid.Make().String(), AuthorID: d.AuthorID, PostID: id}
	if err := s.root.Mkdir(b.dir(), 0700); err != nil {
		return 0, err
	}
	saved := false
	defer func() {
		if !saved {
			s.discard(b)
		}
	}()
	if err := s.importAssets(ctx, b, path, &doc); err != nil {
		return 0, err
	}
	in := library.NewPost{Title: doc.Title, Subtitle: doc.Subtitle, CoverID: doc.Cover, Body: doc.Body,
		PublishedAt: doc.PublishedAt, ArchivedAt: doc.ArchivedAt}
	edit, err := s.lib.PrepareImport(ctx, id, d, in, doc.SourceURL, b.Files)
	if err != nil {
		return 0, err
	}
	for _, f := range b.Files {
		document, err := s.processor.PrepareImport(ctx, b.staged(f), f)
		if err != nil {
			return 0, err
		}
		if document != nil {
			// A password does not mean that anything is wrong with the file. It
			// is attached like any other, only its content cannot be searched.
			if document.Reason != "" && document.Reason != "encrypted" {
				return 0, fmt.Errorf("%w: %s", errDocument, document.Reason)
			}
			edit.Documents[f.ID] = document
		}
	}
	commit := func() error {
		release, err := s.gate.EnterTask(ctx)
		if err != nil {
			return err
		}
		defer release()
		return s.commit(ctx, b, edit, "")
	}
	if s.Index != nil {
		err = s.Index.Import(ctx, edit, b.Files, b.staged, commit)
	} else {
		err = commit()
	}
	saved = err == nil
	return len(b.Files), err
}

func remapLinks(body content.Body, ids map[string]string) []string {
	var existing []string
	remap := func(ref **content.Link) {
		l := *ref
		if l == nil || l.PostID == "" {
			return
		}
		if id, ok := ids[l.PostID]; ok {
			// A formatted hyperlink may span runs sharing one pointer.
			link := *l
			link.PostID = id
			*ref = &link
		} else {
			existing = append(existing, l.PostID)
		}
	}
	for i := range body {
		b := &body[i]
		remap(&b.Link)
		for j := range b.Runs {
			remap(&b.Runs[j].Link)
		}
		existing = append(existing, remapLinks(b.Children, ids)...)
	}
	return existing
}
