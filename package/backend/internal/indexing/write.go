package indexing

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"postpock/internal/store"
)

var errChanged = errors.New("index input changed")

// Save only after checking against the current row, inside the same write
// transaction that replaces the vectors and publishes the new status.
func (m *material) save(ctx context.Context, tx *sql.Tx) error {
	var post, author, revision, file int64
	var name string
	err := tx.QueryRowContext(ctx, `SELECT p.pk,p.author_id,p.text_revision,a.name
   FROM posts p JOIN authors a ON a.pk=p.author_id WHERE p.id=?`, m.post).Scan(&post, &author, &revision, &name)
	if err != nil {
		return err
	}
	if m.file == "" {
		if revision != m.revision || name != m.author {
			return errChanged
		}
	} else {
		var filename string
		var fileRevision int64
		query := "SELECT pk,name,note_revision FROM files f WHERE post_id=? AND f.id=?"
		if m.spec.Kind == "image" {
			query += " AND " + isVisual
		}
		if err := tx.QueryRowContext(ctx, query, post, m.file).Scan(&file, &filename, &fileRevision); err != nil {
			return err
		}
		if (m.video != nil || m.spec.Kind == "text") && m.revision != fileRevision {
			return errChanged
		}
		if m.filename != "" && filename != m.filename {
			return errChanged
		}
	}
	status := indexed
	switch {
	case m.reason != "":
		status = failed
	case m.spec.Kind == "image":
		if err := m.writeImages(ctx, tx, file, author); err != nil {
			return err
		}
	default:
		if err := m.writeText(ctx, tx, post, author, file); err != nil {
			return err
		}
	}
	now := time.Now().UnixMilli()
	_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO index_entries(post_id,file_id,kind,model,text_revision,status,reason,updated_at)
   VALUES(?,nullif(?,0),?,?,?,?,nullif(?,''),?)`, post, file, m.spec.Kind, m.spec.ID, m.revision, status, m.reason, now)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO app_state(key,value) VALUES('lastIndexedAt',?)", now)
	return err
}

func (m *material) writeText(ctx context.Context, tx *sql.Tx, post, author, file int64) error {
	query := "DELETE FROM text_chunks WHERE post_id=? AND field NOT IN (?,?)"
	key := post
	if file != 0 {
		query = "DELETE FROM text_chunks WHERE file_id=? AND field IN (?,?)"
		key = file
	}
	if _, err := tx.ExecContext(ctx, query, key, store.FieldNote, store.FieldDocument); err != nil {
		return err
	}
	add, err := tx.PrepareContext(ctx, `INSERT INTO text_chunks(post_id,file_id,field,at_ms,position,text,hash)
  VALUES(?,(SELECT pk FROM files WHERE id=?),?,?,?,?,?) RETURNING pk`)
	if err != nil {
		return err
	}
	defer add.Close()
	vector, err := tx.PrepareContext(ctx, "INSERT INTO vec_"+m.spec.ID+"(rowid,vector,author_id,field) VALUES(?,?,?,?)")
	if err != nil {
		return err
	}
	defer vector.Close()
	for i, c := range m.chunks {
		var id int64
		if err := add.QueryRowContext(ctx, post, c.file, c.field, c.atMS, i, c.text, c.hash).Scan(&id); err != nil {
			return err
		}
		if _, err := vector.ExecContext(ctx, id, c.vector, author, c.field); err != nil {
			return err
		}
	}
	return nil
}

func (m *material) writeImages(ctx context.Context, tx *sql.Tx, file, author int64) error {
	for _, im := range m.images {
		if im.reuse {
			continue
		}
		// Explicit deletion fires the vector cleanup trigger for every model.
		if _, err := tx.ExecContext(ctx, "DELETE FROM image_sources WHERE file_id=? AND at_ms=?", file, im.atMS); err != nil {
			return err
		}
		var pk int64
		if err := tx.QueryRowContext(ctx, "INSERT INTO image_sources(file_id,at_ms,thumbnail) VALUES(?,?,?) RETURNING pk", file, im.atMS, im.thumbnail).Scan(&pk); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO vec_"+m.spec.ID+"(rowid,vector,author_id,field) VALUES(?,?,?,0)", pk, im.vector, author); err != nil {
			return err
		}
	}
	return nil
}
