package indexing

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"postpock/internal/filestore"
	"postpock/internal/library"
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
	vector           []byte
}

func (m *material) article(ctx context.Context, tx *sql.Tx, p library.Post) error {
	m.post, m.revision = p.ID, p.TextRevision
	if err := tx.QueryRowContext(ctx, "SELECT name FROM authors WHERE id=?", p.AuthorID).Scan(&m.author); err != nil {
		return err
	}
	m.parts = []segment{{field: store.FieldTitle, text: m.author + "\n" + p.Title + "\n" + p.Subtitle},
		{field: store.FieldBody, text: p.Body.Text()}}
	kept := map[string]bool{}
	for _, f := range p.Files {
		kept[f.ID] = true
		if f.Alt != "" {
			m.parts = append(m.parts, segment{field: store.FieldBody, file: f.ID, text: f.Alt})
		}
		if f.Role == "attachment" {
			m.parts = append(m.parts, segment{field: store.FieldFilename, file: f.ID, text: f.Filename()})
		}
	}
	if len(p.Files) > 0 {
		rows, err := tx.QueryContext(ctx, `SELECT f.id,coalesce(json_extract(n.data,'$.title'),'') || ' ' || json_extract(n.data,'$.text')
   FROM posts p JOIN files f ON f.post_id=p.pk JOIN notes n ON n.file_id=f.pk
   WHERE p.id=? ORDER BY f.position,n.position`, p.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var part segment
			part.field = store.FieldNote
			if err := rows.Scan(&part.file, &part.text); err != nil {
				return err
			}
			if kept[part.file] && strings.TrimSpace(part.text) != "" {
				m.parts = append(m.parts, part)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

func (m *material) document(f filestore.File, d *filestore.Document) {
	m.file, m.filename, m.revision = f.ID, f.Name, 1
	m.reason = d.Reason
	m.parts = []segment{{field: store.FieldDocument, file: f.ID, text: f.Filename() + "\n" + d.Text}}
}

// Force a rowid lookup rather than scanning all vectors to rebuild one post.
func (m *material) reuse(ctx context.Context, tx *sql.Tx) error {
	filter := "c.post_id=(SELECT pk FROM posts WHERE id=?) AND c.field<>?"
	arg := m.post
	if m.file != "" {
		filter = "c.file_id=(SELECT pk FROM files WHERE id=?) AND c.field=?"
		arg = m.file
	}
	rows, err := tx.QueryContext(ctx, "SELECT c.hash,v.vector FROM text_chunks c CROSS JOIN vec_"+m.spec.ID+" v ON v.rowid=c.pk WHERE "+filter, arg, store.FieldDocument)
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
			f := filestore.File{ID: t.id}
			var d filestore.Document
			if err := tx.QueryRowContext(ctx, `SELECT f.name,f.extension,d.text,coalesce(d.reason,'')
     FROM files f JOIN file_texts d ON d.file_id=f.pk WHERE f.id=?`, t.id).Scan(&f.Name, &f.Extension, &d.Text, &d.Reason); err != nil {
				return err
			}
			m.document(f, &d)
		default:
			f := filestore.File{ID: t.id}
			if err := tx.QueryRowContext(ctx, "SELECT f.extension FROM files f WHERE f.id=? AND "+isPicture, t.id).Scan(&f.Extension); err != nil {
				return err
			}
			m.file, m.revision = t.id, 1
			path, err := f.Path(t.author, t.post)
			m.path = path
			return err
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
		f, openErr := filestore.Open(s.root, m.path)
		if openErr != nil {
			m.reason = "fileUnavailable"
			return nil
		}
		defer f.Close()
		var v []float32
		v, err = s.models.Encode(ctx, m.spec, models.Input{Image: f, Loading: loading})
		if err == nil {
			m.vector = store.VectorBytes(v)
		}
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
