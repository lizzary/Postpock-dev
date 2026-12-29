package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"time"

	"postpock/internal/content"
	"postpock/internal/doctext"
	"postpock/internal/filestore"
	"postpock/internal/media"
)

var ErrSnapshotChecksum = errors.New("snapshot file checksum mismatch")

// RestoreMedia and RestoreSnapshot run under one exclusive workspace lease.
// Prepare originals and extracted text before opening the write transaction.
// The repository reader verifies its own blob digest at EOF.
func (s *Service) RestoreMedia(ctx context.Context, records []SnapshotRecord, open func(filestore.File) (io.ReadCloser, error), progress func(done, total int64)) error {
	s.Wait()
	byID := make(map[string]*SnapshotRecord, len(records))
	var done, total int64
	for i := range records {
		r := &records[i]
		r.unchanged = false
		r.documents = nil
		r.lastViewedAt = nil
		total += int64(len(r.Files))
		byID[r.ID] = r
	}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		// Preserve local view deduplication even if an edited article must be
		// reinserted. Viewing history is never transported with a snapshot.
		rows, err := tx.QueryContext(ctx, "SELECT id,last_viewed_at FROM posts WHERE last_viewed_at IS NOT NULL")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var viewed int64
			if err := rows.Scan(&id, &viewed); err != nil {
				return err
			}
			if target := byID[id]; target != nil {
				target.lastViewedAt = &viewed
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return SnapshotRecords(ctx, tx, func(live SnapshotRecord) error {
			if target := byID[live.ID]; target != nil {
				// Favorites are restored separately so changing their membership
				// or order can never discard an otherwise identical article's index.
				if live.Kind == "post" {
					target.unchanged = live.ContentDigest() == target.ContentDigest()
				} else {
					target.unchanged = live.Digest() == target.Digest()
				}
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	if err := s.root.MkdirAll("temp", 0700); err != nil {
		return err
	}
	for i := range records {
		r := &records[i]
		post := ""
		if r.Kind == "post" {
			post = r.ID
		}
		for _, f := range r.Files {
			if err := ctx.Err(); err != nil {
				return err
			}
			name, err := f.Path(r.AuthorID, post)
			if err != nil {
				return err
			}
			ok, err := s.originalMatches(name, f)
			if err != nil {
				return err
			}
			if !ok {
				src, err := open(f)
				if err != nil {
					return err
				}
				if err := s.installOriginal(ctx, name, f, src); err != nil {
					return fmt.Errorf("restore %s: %w", f.ID, err)
				}
			}
			if !r.unchanged && f.Kind == "attachment" && doctext.Supported(f.Filename()) {
				src, err := filestore.Open(s.root, name)
				if err != nil {
					return err
				}
				text, reason := doctext.Extract(ctx, src, f.Filename())
				src.Close()
				if err = ctx.Err(); err != nil {
					return err
				}
				if r.documents == nil {
					r.documents = map[string]*filestore.Document{}
				}
				r.documents[f.ID] = &filestore.Document{Text: text, Indexed: content.Normalize(text), Reason: reason}
			}
			done++
			if progress != nil {
				progress(done, total)
			}
		}
	}
	return nil
}

// IDs denote immutable originals. A matching file may also come from an
// interrupted load whose database transaction has not committed yet.
func (s *Service) originalMatches(name string, f filestore.File) (bool, error) {
	src, err := filestore.Open(s.root, name)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil || info.Size() != f.Size {
		return false, err
	}
	sample, err := content.SampleHash(src, f.Size)
	return sample == f.SampleHash, err
}

func (s *Service) installOriginal(ctx context.Context, name string, f filestore.File, src io.ReadCloser) error {
	tmp := "temp/" + newID("restore")
	dst, err := s.root.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		src.Close()
		return err
	}
	defer s.root.Remove(tmp)
	var received filestore.File
	err = received.Receive(ctx, dst, io.LimitReader(src, f.Size+1))
	if err = errors.Join(err, dst.Close(), src.Close()); err != nil {
		return err
	}
	if received.Size != f.Size || received.SampleHash != f.SampleHash || received.CRC32 != f.CRC32 {
		return ErrSnapshotChecksum
	}
	if err := s.root.MkdirAll(path.Dir(name), 0700); err != nil {
		return err
	}
	if err := s.root.Rename(tmp, name); err != nil {
		return err
	}
	return media.RemoveThumbnails(s.root, f.ID)
}

// SweepSnapshot runs after the database commit and before releasing the gate.
// Reuse the orphan scanner so arbitrary files in media are never removed.
func (s *Service) SweepSnapshot(ctx context.Context) error {
	keep, err := s.MediaReferences(ctx)
	if err != nil {
		return err
	}
	return filestore.Sweep(ctx, s.root, keep, time.Now())
}
