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
		query := "SELECT pk,name FROM files f WHERE post_id=? AND f.id=?"
		if m.spec.Kind == "image" {
			query += " AND " + isPicture
		}
		if err := tx.QueryRowContext(ctx, query, post, m.file).Scan(&file, &filename); err != nil {
			return err
		}
		if m.spec.Kind == "text" && filename != m.filename {
			return errChanged
		}
	}
	status := indexed
	switch {
	case m.reason != "":
		status = failed
	case m.spec.Kind == "image":
		if err := store.RemoveImageIndex(ctx, tx, file); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO vec_"+m.spec.ID+"(rowid,vector,author_id,field) VALUES(?,?,?,0)", file, m.vector, author); err != nil {
			return err
		}
	default:
		if err := m.writeText(ctx, tx, post, author, file); err != nil {
			return err
		}
	}
	now := time.Now().UnixMilli()
	_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO index_entries(post_id,file_id,model,text_revision,status,reason,updated_at)
   VALUES(?,nullif(?,0),?,?,?,nullif(?,''),?)`, post, file, m.spec.ID, m.revision, status, m.reason, now)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO app_state(key,value) VALUES('lastIndexedAt',?)", now)
	return err
}

func (m *material) writeText(ctx context.Context, tx *sql.Tx, post, author, file int64) error {
	// Notes have a file_id for media filtering, but belong to the article index.
	query := "DELETE FROM text_chunks WHERE post_id=? AND field<>?"
	key := post
	if file != 0 {
		query = "DELETE FROM text_chunks WHERE file_id=? AND field=?"
		key = file
	}
	if _, err := tx.ExecContext(ctx, query, key, store.FieldDocument); err != nil {
		return err
	}
	add, err := tx.PrepareContext(ctx, `INSERT INTO text_chunks(post_id,file_id,field,position,text,hash)
  VALUES(?,(SELECT pk FROM files WHERE id=?),?,?,?,?) RETURNING pk`)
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
		if err := add.QueryRowContext(ctx, post, c.file, c.field, i, c.text, c.hash).Scan(&id); err != nil {
			return err
		}
		if _, err := vector.ExecContext(ctx, id, c.vector, author, c.field); err != nil {
			return err
		}
	}
	return nil
}
