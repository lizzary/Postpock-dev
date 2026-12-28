package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"time"

	"postpock/internal/content"
	"postpock/internal/filestore"
	"postpock/internal/library"
)

var submissionID = regexp.MustCompile(`^submission_[0-7][0-9A-HJKMNP-TV-Z]{25}$`)

// Start runs before requests can stage new work. A committed receipt
// takes precedence over a manifest even if the post was later deleted.
func (s *Service) Start(ctx context.Context) error {
	entries, err := fs.ReadDir(s.root.FS(), filestore.Uploads)
	if err != nil {
		return err
	}
	receipts, err := s.lib.Receipts(ctx)
	if err != nil {
		return err
	}
	protected := map[string]bool{}
	var live map[string]bool
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || !submissionID.MatchString(id) {
			continue
		}
		b := &submission{ID: id}
		if receipts[id] {
			if !s.clear(b) {
				delete(receipts, id)
			}
			continue
		}
		if live == nil {
			live, err = s.lib.MediaReferences(ctx)
			if err != nil {
				return err
			}
		}
		if err := s.resume(ctx, b, protected, live); err != nil {
			if errors.Is(err, library.ErrNotFound) {
				s.discard(b)
				continue
			}
			s.log.Error("Resume submission", "submissionId", id, "error", err)
		}
	}
	for id := range receipts {
		if err := s.lib.ForgetReceipt(ctx, id); err != nil {
			s.log.Warn("Remove old receipt", "error", err)
		}
	}
	s.maintenance.Go(func() {
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(time.Minute):
		}
		if err := s.sweep(protected); err != nil && s.ctx.Err() == nil {
			s.log.Warn("Clean up media", "error", err)
		}
	})
	return nil
}

func (s *Service) sweep(protected map[string]bool) error {
	release, err := s.gate.Enter(s.ctx)
	if err != nil {
		return err
	}
	// The references must remain valid until the sweep completes. A load
	// can make an old, previously orphaned file part of the library again.
	defer release()
	keep, err := s.lib.MediaReferences(s.ctx)
	if err != nil {
		return err
	}
	for id := range protected {
		keep[id] = true
	}
	return filestore.Sweep(s.ctx, s.root, keep, time.Now().Add(-24*time.Hour))
}

func (s *Service) resume(ctx context.Context, b *submission, protected, live map[string]bool) error {
	id := b.ID
	f, err := filestore.Open(s.root, b.dir()+"/submission.json")
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, 64<<20))
	if err := dec.Decode(b); err != nil {
		return err
	}
	if id != b.ID {
		return errors.New("submission ID mismatch")
	}
	for _, file := range b.Files {
		protected[file.ID] = true
	}
	edit, err := s.lib.PreparePost(ctx, b.PostID, b.AuthorID, b.Patch, b.Files)
	if err != nil {
		return err
	}
	author, err := s.lib.Author(ctx, edit.AuthorID())
	if err != nil {
		return err
	}
	// Files already moved by an interrupted commit must not be taken
	// from a live post. Check ownership before returning any to staging.
	for _, file := range b.Files {
		if live[file.ID] || live["media/"+author.ID+"/"+b.PostID] || !file.Valid() {
			return library.ErrConflict
		}
		dst, err := file.Path(author.ID, b.PostID)
		if err != nil {
			return err
		}
		src := b.staged(file)
		if _, err = s.root.Lstat(src); errors.Is(err, fs.ErrNotExist) {
			if err = s.root.Rename(dst, src); err != nil {
				return err
			}
		}
		if err := s.verify(src, file); err != nil {
			return err
		}
	}
	_, err = s.enqueue(b, edit, author, true)
	return err
}

func (s *Service) verify(name string, file filestore.File) error {
	f, err := filestore.Open(s.root, name)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	sum, err := content.SampleHash(f, info.Size())
	if err != nil {
		return err
	}
	if info.Size() != file.Size || sum != file.SampleHash {
		return fmt.Errorf("damaged upload %s", file.ID)
	}
	return nil
}
