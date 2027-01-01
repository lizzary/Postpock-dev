package syncing

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"
	"github.com/oklog/ulid/v2"

	"postpock/internal/connector"
	"postpock/internal/content"
	"postpock/internal/filestore"
	"postpock/internal/library"
)

func sourceHash(d connector.Draft, id string) (string, error) {
	if d.ID != id || d.URL == "" || strings.TrimSpace(d.Title) == "" || d.PublishedAt.IsZero() {
		return "", connector.ErrIncomplete
	}
	ids := make(map[string]bool, len(d.Files))
	var files []content.SourceFile
	for _, f := range d.Files {
		if f.SourceID == "" || ids[f.SourceID] || f.Name == "" || f.Size < 0 {
			return "", connector.ErrIncomplete
		}
		ids[f.SourceID] = true
		name := f.Name
		if f.Extension != "" {
			name += "." + f.Extension
		}
		files = append(files, content.SourceFile{SourceID: f.SourceID, Name: name, Size: f.Size})
	}
	if d.CoverID != "" && !ids[d.CoverID] {
		return "", connector.ErrIncomplete
	}
	body, err := d.Body.Encode(ids)
	if err != nil {
		return "", connector.ErrIncomplete
	}
	groups, data := map[string]string{}, map[string]string{}
	for _, k := range d.Keys {
		if k.ID == "" || k.Value == "" || groups[k.ID] != "" || data[k.ID] != "" {
			return "", connector.ErrIncomplete
		}
		switch k.Kind {
		case "aggregate":
			groups[k.ID] = k.Value
		case "data":
			data[k.ID] = k.Value
		default:
			return "", connector.ErrIncomplete
		}
	}
	original := content.Original{Title: d.Title, Subtitle: d.Subtitle, PublishedAt: d.PublishedAt.UnixMilli(), CoverID: d.CoverID, Body: body}
	return original.SourceHash(groups, data, files), nil
}

// Staging owns only newly downloaded objects, never an existing original.
// A failed transaction removes even those that were already moved into media.
type staging struct {
	job       *run
	paths     map[string]string
	added     []filestore.File
	docs      map[string]*filestore.Document
	waiting   *library.Update // the update that waited for the same post before
	committed bool
}

func (s *staging) cleanup() {
	if s.committed {
		return
	}
	for id, path := range s.paths {
		if err := filestore.Remove(s.job.root, path, id); err != nil {
			s.job.log.Warn("Discard download", "fileId", id, "error", err)
		}
	}
}

func (s *staging) fetch(ctx context.Context, ref connector.File) (filestore.File, error) {
	j := s.job
	name := ref.Name
	if ref.Extension != "" {
		name += "." + ref.Extension
	}
	f, err := filestore.New(name)
	if err != nil {
		return f, connector.ErrIncomplete
	}
	path := "temp/downloads/" + f.DiskName()
	if s.paths == nil {
		s.paths = map[string]string{}
	}
	s.paths[f.ID] = path
	dest := filepath.Join(j.root.Name(), path)
	err = retry(ctx, func() error {
		if err := j.limit.Wait(ctx); err != nil {
			return err
		}
		return j.session.Read(ctx, func(ctx context.Context, page pw.Page) error {
			return connector.Download(ctx, page, j.Info(), ref, dest, &j.limit)
		})
	}, func() bool { info, err := j.root.Stat(path); return err == nil && info.Size() > 0 })
	if err != nil {
		return f, err
	}
	if err = j.processor.InspectDownload(ctx, path, &f); err != nil {
		return f, err
	}
	if ref.Size > 0 && f.Size != ref.Size {
		return f, connector.ErrChecksum
	}
	if f.Kind == "video" || f.Kind == "audio" {
		if f.DurationMS == 0 {
			f.DurationMS = ref.DurationMS
		}
		if f.Width == 0 {
			f.Width, f.Height = ref.Width, ref.Height
		}
	}
	return f, nil
}

func (s *staging) prepare(ctx context.Context, f filestore.File) error {
	doc, err := s.job.processor.Prepare(ctx, s.paths[f.ID], f)
	if err != nil {
		return err
	}
	s.added = append(s.added, f)
	if s.docs == nil {
		s.docs = map[string]*filestore.Document{}
	}
	s.docs[f.ID] = doc
	return nil
}

func (s *staging) install(author, post string) error {
	for _, f := range s.added {
		dest, err := f.Path(author, post)
		if err != nil {
			return err
		}
		if err = filestore.Install(s.job.root, s.paths[f.ID], dest); err != nil {
			return err
		}
		s.paths[f.ID] = dest
	}
	return nil
}

type existing struct {
	id, source, path, hash string
	size                   int64
	crc                    uint32
}

// Originals of the post can be used again, and so can those of an update that
// still waits, which would otherwise be downloaded with every fetch.
func (s *staging) originals(ctx context.Context, item article) ([]existing, error) {
	j := s.job
	if item.postID == "" {
		return nil, nil
	}
	release, err := j.gate.EnterTask(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	var out []existing
	s.waiting, err = j.lib.WaitingUpdate(ctx, item.postID)
	if err != nil && !errors.Is(err, library.ErrNotFound) {
		return nil, err
	}
	err = j.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT f.id,f.extension,f.source_id,f.size,f.sample_hash,f.crc32 FROM files f
   JOIN posts p ON f.post_id=p.pk WHERE p.id=? AND f.source_id IS NOT NULL ORDER BY f.position`, item.postID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var old existing
			var ext string
			if err = rows.Scan(&old.id, &ext, &old.source, &old.size, &old.hash, &old.crc); err != nil {
				return err
			}
			old.path, err = (filestore.File{ID: old.id, Extension: ext}).Path(item.AuthorID, item.postID)
			if err != nil {
				return err
			}
			out = append(out, old)
		}
		return rows.Err()
	})
	if err != nil || s.waiting == nil {
		return out, err
	}
	for _, f := range s.waiting.Added {
		path, err := f.Path(item.AuthorID, item.postID)
		if err != nil {
			return nil, err
		}
		out = append(out, existing{f.ID, s.waiting.Source.Files[f.ID].SourceID, path, f.SampleHash, f.Size, f.CRC32})
	}
	return out, nil
}

func sameBytes(ctx context.Context, root *os.Root, left, right string) (bool, error) {
	a, err := filestore.Open(root, left)
	if err != nil {
		return false, err
	}
	defer a.Close()
	b, err := filestore.Open(root, right)
	if err != nil {
		return false, err
	}
	defer b.Close()
	x, y := make([]byte, 128<<10), make([]byte, 128<<10)
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		n, err := io.ReadFull(a, x)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return false, err
		}
		m, err2 := io.ReadFull(b, y)
		if err2 != nil && err2 != io.EOF && err2 != io.ErrUnexpectedEOF {
			return false, err2
		}
		if n != m || !bytes.Equal(x[:n], y[:m]) {
			return false, nil
		}
		if n < len(x) {
			return true, nil
		}
	}
}

// Reserve all exact matches first. This prevents a changed source with
// identical bytes from taking the file and notes of a later exact match.
func (s *staging) resolve(ctx context.Context, item article, refs []connector.File) (map[string]string, error) {
	j := s.job
	old, err := s.originals(ctx, item)
	if err != nil {
		return nil, err
	}
	ids := map[string]string{}
	want := map[string]connector.File{}
	for _, f := range refs {
		want[f.SourceID] = f
	}
	var candidates []existing
	for _, e := range old {
		stat, err := j.root.Lstat(e.path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !stat.Mode().IsRegular() || stat.Size() != e.size {
			continue
		}
		if f, ok := want[e.source]; ok && (f.Size == 0 || f.Size == e.size) {
			ids[e.source] = e.id
		} else {
			candidates = append(candidates, e)
		}
	}
	for _, ref := range refs {
		if ids[ref.SourceID] != "" {
			continue
		}
		// A large attachment can finish long after the user ignored the post.
		// Skip the remaining files and let staging discard the partial set.
		if ignored, err := j.ignored(ctx, item); err != nil {
			return nil, err
		} else if ignored {
			return nil, library.ErrNotFound
		}
		f, err := s.fetch(ctx, ref)
		if errors.Is(err, connector.ErrGone) || errors.Is(err, connector.ErrNoAccess) {
			return nil, fileUnavailable
		}
		if err != nil {
			return nil, err
		}
		for i, e := range candidates {
			if e.size != f.Size || e.hash != f.SampleHash || e.crc != f.CRC32 {
				continue
			}
			same, err := sameBytes(ctx, j.root, e.path, s.paths[f.ID])
			if err != nil {
				return nil, err
			}
			if !same {
				continue
			}
			if err = j.root.Remove(s.paths[f.ID]); err != nil {
				return nil, err
			}
			delete(s.paths, f.ID)
			ids[ref.SourceID] = e.id
			candidates = slices.Delete(candidates, i, i+1)
			break
		}
		if ids[ref.SourceID] == "" {
			if err := s.prepare(ctx, f); err != nil {
				return nil, err
			}
			ids[ref.SourceID] = f.ID
		}
	}
	return ids, nil
}

// content puts local file IDs in place of those the platform uses. Download
// addresses can carry a signature, so they end here.
func (item article) content(d connector.Draft, hash string, ids map[string]string) (library.PostPatch, library.Source) {
	body := slices.Clone(d.Body)
	for i := range body {
		b := &body[i]
		b.FileID, b.PosterID = ids[b.FileID], ids[b.PosterID]
	}
	src := library.Source{Platform: item.author.platform, Hash: hash, Post: d.Post, Keys: d.Keys, Files: map[string]connector.File{}}
	for _, f := range d.Files {
		src.Files[ids[f.SourceID]] = connector.File{SourceID: f.SourceID, Name: f.Name}
	}
	return library.PostPatch{Title: &d.Title, Subtitle: &d.Subtitle, PublishedAt: &d.PublishedAt, Body: &body, CoverID: new(ids[d.CoverID])}, src
}

func (j *run) save(ctx context.Context, item article, d connector.Draft, hash string) error {
	stage := staging{job: j}
	defer stage.cleanup()
	ids, err := stage.resolve(ctx, item, d.Files)
	if err != nil {
		return err
	}
	input, src := item.content(d, hash, ids)
	input.ArchivedAt = new(time.Now())
	release, err := j.gate.EnterTask(ctx)
	if err != nil {
		return err
	}
	defer release()
	if j.deleted(item.AuthorID, "") {
		return library.ErrNotFound
	}
	id := "post_" + ulid.Make().String()
	edit, err := j.lib.PrepareRemote(ctx, id, item.AuthorID, input, stage.added, src)
	if err != nil {
		return err
	}
	edit.Documents = stage.docs
	if err = stage.install(item.AuthorID, id); err != nil {
		return err
	}
	if _, err = j.lib.SavePost(ctx, edit, ""); err != nil {
		return err
	}
	stage.committed = true
	j.mu.Lock()
	j.saved = append(j.saved, id)
	j.mu.Unlock()
	return nil
}
