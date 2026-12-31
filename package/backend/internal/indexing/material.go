package indexing

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"

	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/media"
	"postpock/internal/models"
	"postpock/internal/store"
)

// material contains no open readers or locks. A file and an article may
// change independently, so each carries only its own verification data.
type material struct {
	post, file       string
	author, filename string
	revision         int64
	spec             models.Spec
	parts            []segment
	cached           map[string][]byte
	path             string
	reason           string
	chunks           []chunk
	video            *media.Info
	images           []imageSource
}

type imageSource struct {
	atMS              int64
	vector, thumbnail []byte
	reuse             bool
}

func (m *material) article(ctx context.Context, tx *sql.Tx, p library.Post) error {
	m.post, m.revision = p.ID, p.TextRevision
	if err := tx.QueryRowContext(ctx, "SELECT name FROM authors WHERE id=?", p.AuthorID).Scan(&m.author); err != nil {
		return err
	}
	m.parts = []segment{{field: store.FieldTitle, text: m.author + "\n" + p.Title + "\n" + p.Subtitle},
		{field: store.FieldBody, text: p.Body.Text()}}
	for _, f := range p.Files {
		if f.Alt != "" {
			m.parts = append(m.parts, segment{field: store.FieldBody, file: f.ID, text: f.Alt})
		}
		if f.Role == "attachment" {
			m.parts = append(m.parts, segment{field: store.FieldFilename, file: f.ID, text: f.Filename()})
		}
	}
	return nil
}

func (m *material) fileText(ctx context.Context, tx *sql.Tx, id string) error {
	f := filestore.File{ID: id}
	var d filestore.Document
	err := tx.QueryRowContext(ctx, `SELECT f.name,f.extension,d.text,coalesce(d.reason,'')
     FROM files f JOIN file_texts d ON d.file_id=f.pk WHERE f.id=?`, id).Scan(&f.Name, &f.Extension, &d.Text, &d.Reason)
	if err == nil {
		m.document(f, &d)
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	m.file = id
	rows, err := tx.QueryContext(ctx, `SELECT f.note_revision, coalesce(json_extract(n.data,'$.title'),''), json_extract(n.data,'$.text'),json_extract(n.data,'$.atMs')
		FROM files f JOIN notes n ON n.file_id=f.pk WHERE f.id=? ORDER BY n.position`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var n library.Note
		if err := rows.Scan(&m.revision, &n.Title, &n.Text, &n.AtMS); err != nil {
			return err
		}
		if text := n.PlainText(); text != "" {
			m.parts = append(m.parts, segment{field: store.FieldNote, file: id, text: text, atMS: n.AtMS})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(m.parts) == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// Only missing timestamps need inference when the video and model are unchanged.
// Do not load thumbnail blobs or vectors for frames that can stay in place.
func (m *material) visual(ctx context.Context, tx *sql.Tx, t target, force bool) error {
	f := filestore.File{ID: t.id}
	err := tx.QueryRowContext(ctx, `SELECT f.extension,f.kind,coalesce(f.duration_ms,0),f.note_revision
		FROM files f WHERE f.id=? AND `+isVisual, t.id).Scan(&f.Extension, &f.Kind, &f.DurationMS, &m.revision)
	if err != nil {
		return err
	}
	m.file = t.id
	m.path, err = f.Path(t.author, t.post)
	if err != nil {
		return err
	}
	if f.Kind != "video" {
		m.images = []imageSource{{atMS: -1}}
		m.revision = 1
		return nil
	}
	m.video = &f.Info
	rows, err := tx.QueryContext(ctx, `WITH times(ms) AS (
		SELECT -1 UNION SELECT json_extract(data,'$.atMs') FROM notes WHERE file_id=(SELECT pk FROM files WHERE id=?)
	) SELECT ms, i.pk IS NOT NULL FROM times
	LEFT JOIN image_sources i ON i.file_id=(SELECT pk FROM files WHERE id=?) AND i.at_ms=ms
	    AND EXISTS(SELECT 1 FROM vec_`+m.spec.ID+` v WHERE v.rowid=i.pk)
	ORDER BY ms`, t.id, t.id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var im imageSource
		if err := rows.Scan(&im.atMS, &im.reuse); err != nil {
			return err
		}
		im.reuse = im.reuse && !force
		m.images = append(m.images, im)
	}
	return rows.Err()
}

func (m *material) document(f filestore.File, d *filestore.Document) {
	m.file, m.filename, m.revision = f.ID, f.Name, 1
	m.reason = d.Reason
	m.parts = []segment{{field: store.FieldDocument, file: f.ID, text: f.Filename() + "\n" + d.Text}}
}

// Force a rowid lookup rather than scanning all vectors to rebuild one post.
func (m *material) reuse(ctx context.Context, tx *sql.Tx) error {
	filter := "c.post_id=(SELECT pk FROM posts WHERE id=?) AND c.field NOT IN (?,?)"
	arg := m.post
	if m.file != "" {
		filter = "c.file_id=(SELECT pk FROM files WHERE id=?) AND c.field IN (?,?)"
		arg = m.file
	}
	rows, err := tx.QueryContext(ctx, "SELECT c.hash,v.vector FROM text_chunks c CROSS JOIN vec_"+m.spec.ID+" v ON v.rowid=c.pk WHERE "+filter, arg, store.FieldNote, store.FieldDocument)
	if err != nil {
		return err
	}
	defer rows.Close()
	m.cached = map[string][]byte{}
	for rows.Next() {
		var hash string
		var vector []byte
		if err := rows.Scan(&hash, &vector); err != nil {
			return err
		}
		m.cached[hash] = vector
	}
	return rows.Err()
}

func (j *job) load(ctx context.Context, t target) (*material, error) {
	m := &material{post: t.post, spec: j.spec(t.kind)}
	release, err := j.gate.EnterTask(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	err = j.db.Read(ctx, func(tx *sql.Tx) error {
		switch {
		case t.id == t.post:
			p, err := library.ReadPost(ctx, tx, t.post)
			if err != nil {
				return err
			}
			if err := m.article(ctx, tx, p); err != nil {
				return err
			}
		case t.kind == "text":
			if err := m.fileText(ctx, tx, t.id); err != nil {
				return err
			}
		default:
			return m.visual(ctx, tx, t, j.force)
		}
		if !j.force && m.reason == "" {
			return m.reuse(ctx, tx)
		}
		return nil
	})
	return m, err
}

func (s *Service) infer(ctx context.Context, m *material, loading func()) error {
	if m.reason != "" {
		return nil
	}
	var err error
	if m.spec.Kind == "image" {
		err = s.encodeImages(ctx, m, loading)
	} else {
		m.chunks, err = s.embed(ctx, m.spec, m.parts, m.cached, loading)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, models.ErrGone) || errors.Is(err, models.ErrMemory) || errors.Is(err, models.ErrRuntime) || errors.Is(err, models.ErrGPU) {
		return err
	}
	if err != nil {
		m.reason = "inference"
	}
	return nil
}

func (s *Service) encodeImages(ctx context.Context, m *material, loading func()) error {
	var f *os.File
	for i := range m.images {
		im := &m.images[i]
		if im.reuse {
			continue
		}
		if f == nil {
			var err error
			f, err = filestore.Open(s.root, m.path)
			if err != nil {
				m.reason = "fileUnavailable"
				return nil
			}
			defer f.Close()
		}
		input := models.Input{Image: f, Loading: loading}
		if m.video != nil {
			var at *int64
			if im.atMS >= 0 {
				at = &im.atMS
			}
			free, err := s.queue.Compute(ctx)
			if err != nil {
				return err
			}
			data, thumb, err := s.frames(ctx, f, *m.video, at)
			free()
			if err != nil {
				m.reason = "frameUnavailable"
				return nil
			}
			input.Image = bytes.NewReader(data)
			im.thumbnail = thumb
		}
		v, err := s.models.Encode(ctx, m.spec, input)
		if err != nil {
			return err
		}
		im.vector = store.VectorBytes(v)
	}
	return nil
}
