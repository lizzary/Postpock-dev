package snapshots

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/oklog/ulid/v2"

	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/media"
)

// An imported commit cannot advertise an image from a different snapshot.
func validPreviews(x Snapshot, c catalog, files objects) bool {
	want := make(map[string]bool, len(x.Previews))
	for _, id := range x.Previews {
		if want[id] || files[id].IsZero() || !(filestore.File{ID: id}).Valid() {
			return false
		}
		want[id] = true
	}
	for _, record := range c {
		for _, f := range record.Files {
			if f.Kind == "image" {
				delete(want, f.ID)
			}
		}
	}
	return len(want) == 0
}

func (s *Service) previewBlob(ctx context.Context, id, fileID string) (io.ReadCloser, error) {
	if !(filestore.File{ID: fileID}).Valid() {
		return nil, library.ErrNotFound
	}
	// Once opened the handle owns the read. Serialize lookup with hiding a
	// ref or clearing history, but don't hold the lock while decoding.
	if err := s.ensure(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var commit, hash string
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT s.commit_hash,coalesce(o.object_hash,'')
			FROM snapshots s JOIN json_each(s.previews) p
			LEFT JOIN snapshot_objects o ON o.file_id=p.value
			WHERE s.id=? AND NOT s.hidden AND p.value=?`, id, fileID).Scan(&commit, &hash)
	})
	if err == sql.ErrNoRows {
		return nil, library.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	repo, err := s.repository(false)
	if err != nil {
		return nil, err
	}
	co, err := repo.CommitObject(plumbing.NewHash(commit))
	if err != nil {
		return nil, err
	}
	x, err := parseCommit(co)
	if err != nil {
		return nil, err
	}
	if x.ID != id || !slices.Contains(x.Previews, fileID) {
		return nil, library.ErrNotFound
	}
	h := plumbing.NewHash(hash)
	if hash == "" {
		// A history directory copied without its database has no object cache.
		c, files, err := readCatalog(ctx, repo, x.hash)
		if err != nil {
			return nil, err
		}
		if !validPreviews(x, c, files) {
			return nil, library.ErrNotFound
		}
		h = files[fileID]
	} else if h.IsZero() || h.String() != hash {
		return nil, errCorrupt
	}
	// EncodedObjectSize in go-git v5.19.5 leaves loose-file handles open.
	// BlobObject uses the repository's streaming threshold and closes them.
	blob, err := repo.BlobObject(h)
	if err != nil {
		return nil, err
	}
	return checkedReader(blob, h)
}

// Preview never uses the live file. A bounded, re-encoded first frame is the
// only data returned, even for a tiny image or an untrusted MIME declaration.
func (s *Service) Preview(ctx context.Context, id, fileID string) ([]byte, string, error) {
	src, err := s.previewBlob(ctx, id, fileID)
	if err != nil {
		return nil, "", err
	}
	defer src.Close()
	key := "preview_" + ulid.Make().String()
	tmp := "temp/" + key
	f, err := s.root.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, "", err
	}
	defer s.root.Remove(tmp)
	defer f.Close()
	if _, err := io.Copy(f, archiveReader{ctx, src}); err != nil {
		return nil, "", err
	}
	// Omitting dimensions prevents Thumbnail from returning the original.
	name, mime, err := media.New("").Thumbnail(ctx, s.root, f, key, media.Info{Kind: "image"}, "small")
	if err != nil {
		return nil, "", err
	}
	if name == "" || mime != "image/jpeg" && mime != "image/png" {
		return nil, "", media.ErrNoPreview
	}
	defer s.root.Remove(name)
	thumb, err := filestore.Open(s.root, name)
	if err != nil {
		return nil, "", err
	}
	defer thumb.Close()
	// A 400 by 400 RGBA frame fits comfortably within one MiB.
	data, err := io.ReadAll(io.LimitReader(thumb, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return nil, "", errors.Join(media.ErrNoPreview, err)
	}
	return data, mime, nil
}
