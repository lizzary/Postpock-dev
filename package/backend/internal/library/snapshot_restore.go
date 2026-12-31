package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"

	"postpock/internal/content"
	"postpock/internal/filestore"
)

// RestoreSnapshot runs with the validated snapshot attached read-only as snap.
// Keep live rowids for existing authors and unchanged posts. Only the changed
// rows need local sort keys, document extraction and new full-text indexes.
func RestoreSnapshot(ctx context.Context, tx *sql.Tx, records []SnapshotRecord) error {
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE restoring (
		id TEXT PRIMARY KEY, title_key TEXT, last_viewed_at INTEGER
	) WITHOUT ROWID`); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO temp.restoring(id,title_key,last_viewed_at) VALUES(?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	docs := map[string]*filestore.Document{}
	for _, r := range records {
		if r.unchanged || r.Kind != "post" && r.Kind != "author" {
			continue
		}
		var key string
		if r.Kind == "post" {
			key = content.TitleKey(r.Name)
		}
		if _, err := stmt.ExecContext(ctx, r.ID, key, r.lastViewedAt); err != nil {
			return err
		}
		maps.Copy(docs, r.documents)
	}
	if _, err := tx.ExecContext(ctx, restoreLibrarySQL); err != nil {
		return fmt.Errorf("copy snapshot tables: %w", err)
	}
	if err := restorePostIndex(ctx, tx); err != nil {
		return fmt.Errorf("index restored posts: %w", err)
	}
	if err := restoreFileIndex(ctx, tx, docs); err != nil {
		return fmt.Errorf("index restored files: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DROP TABLE temp.restoring"); err != nil {
		return err
	}
	if err := pruneSyncState(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_state WHERE key GLOB 'removed:*' OR key IN
		(SELECT `+IgnoredPostKeySQL+` FROM posts i WHERE i.remote_id IS NOT NULL)`); err != nil {
		return err
	}
	return forgetMissingLastPost(ctx, tx)
}

const restoreLibrarySQL = `
DELETE FROM deleted_posts;
DELETE FROM checklists;
DELETE FROM favorites;
DELETE FROM posts WHERE id NOT IN (SELECT id FROM snap.posts) OR id IN (SELECT id FROM temp.restoring);
DELETE FROM authors WHERE id NOT IN (SELECT id FROM snap.authors);

-- Release changed remote bindings and profile IDs before reassigning them.
UPDATE authors SET remote_id=NULL WHERE id IN (SELECT id FROM temp.restoring);
DELETE FROM files WHERE post_id IS NULL AND author_id IN (
    SELECT pk FROM authors WHERE id IN (SELECT id FROM temp.restoring)
);

-- A rename alters vector input even if the same revision was used in both histories.
UPDATE index_entries SET text_revision=0 WHERE file_id IS NULL AND post_id IN (
    SELECT p.pk FROM posts p JOIN authors a ON a.pk=p.author_id
    JOIN snap.authors s ON s.id=a.id WHERE a.name<>s.name
);

INSERT INTO platforms(id,name,color,icon,url,author_url,position,builtin,revision)
    SELECT id,name,color,icon,url,author_url,position,builtin,revision FROM snap.platforms WHERE true
    ON CONFLICT(id) DO UPDATE SET name=excluded.name,color=excluded.color,icon=excluded.icon,
        url=excluded.url,author_url=excluded.author_url,position=excluded.position,
        builtin=excluded.builtin,revision=excluded.revision;

INSERT INTO authors(id,platform_id,position,handle,remote_id,name,bio,url,avatar,header,cover,crop,edited,revision)
    SELECT s.id,p.pk,s.position,s.handle,s.remote_id,s.name,s.bio,s.url,s.avatar,s.header,s.cover,s.crop,s.edited,s.revision
    FROM snap.authors s JOIN platforms p ON p.id=s.platform_id WHERE true
    ON CONFLICT(id) DO UPDATE SET platform_id=excluded.platform_id,position=excluded.position,
        handle=excluded.handle,remote_id=excluded.remote_id,name=excluded.name,bio=excluded.bio,
        url=excluded.url,avatar=excluded.avatar,header=excluded.header,cover=excluded.cover,
        crop=excluded.crop,edited=excluded.edited,revision=excluded.revision;
DELETE FROM platforms WHERE id NOT IN (SELECT id FROM snap.platforms);

INSERT INTO posts(id,author_id,remote_id,source_url,title,subtitle,title_key,published_at,archived_at,
        cover_id,body,language,source_hash,fingerprint,source_updated_at,parser_version,local_modified,
        edited_at,revision,text_revision,last_viewed_at)
    SELECT s.id,a.pk,s.remote_id,s.source_url,s.title,s.subtitle,r.title_key,s.published_at,s.archived_at,
        s.cover_id,s.body,s.language,s.source_hash,s.fingerprint,s.source_updated_at,s.parser_version,
        s.local_modified,s.edited_at,s.revision,s.text_revision,r.last_viewed_at
    FROM snap.posts s JOIN temp.restoring r ON r.id=s.id JOIN authors a ON a.id=s.author_id;

INSERT INTO post_keys(post_id,kind,key,value,labels)
    SELECT p.pk,k.kind,k.key,k.value,k.labels FROM snap.post_keys k
    JOIN posts p ON p.id=k.post_id JOIN temp.restoring r ON r.id=k.post_id;

INSERT INTO files(id,author_id,post_id,role,kind,mime,name,extension,size,width,height,duration_ms,
        sample_hash,crc32,source_id,position,image_position,note_revision,alt)
    SELECT f.id,a.pk,p.pk,f.role,f.kind,f.mime,f.name,f.extension,f.size,f.width,f.height,f.duration_ms,
        f.sample_hash,f.crc32,f.source_id,f.position,f.image_position,f.note_revision,f.alt
    FROM snap.files f JOIN authors a ON a.id=f.author_id LEFT JOIN posts p ON p.id=f.post_id
    JOIN temp.restoring r ON r.id=coalesce(f.post_id,f.author_id);

INSERT INTO notes(file_id,position,data)
    SELECT f.pk,n.position,n.data FROM snap.notes n JOIN files f ON f.id=n.file_id
    JOIN posts p ON p.pk=f.post_id JOIN temp.restoring r ON r.id=p.id;

INSERT INTO favorites(id,post_id,file_id,added_at,batch_order,position)
    SELECT v.id,p.pk,f.pk,v.added_at,v.batch_order,v.position FROM snap.favorites v
    JOIN posts p ON p.id=v.post_id LEFT JOIN files f ON f.id=v.file_id;
DELETE FROM view_prefs;
INSERT INTO view_prefs(scope,value) SELECT scope,value FROM snap.view_prefs;
`

func restorePostIndex(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT p.pk,p.title,p.subtitle,p.body
		FROM temp.restoring r JOIN posts p ON p.id=r.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO fts_posts(rowid,title,body) VALUES(?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for rows.Next() {
		var pk int64
		var title, subtitle string
		var raw []byte
		if err := rows.Scan(&pk, &title, &subtitle, &raw); err != nil {
			return err
		}
		var body content.Body
		if err := json.Unmarshal(raw, &body); err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx, pk, content.Normalize(title+" "+subtitle), content.Normalize(body.Text())); err != nil {
			return err
		}
	}
	return rows.Err()
}

func restoreFileIndex(ctx context.Context, tx *sql.Tx, docs map[string]*filestore.Document) error {
	rows, err := tx.QueryContext(ctx, `SELECT f.pk,f.id,f.name,f.extension,f.alt,
		(SELECT coalesce(group_concat(coalesce(json_extract(n.data,'$.title'),'') || ' ' ||
			json_extract(n.data,'$.text'),' ' ORDER BY n.position),'') FROM notes n WHERE n.file_id=f.pk)
		FROM temp.restoring r JOIN posts p ON p.id=r.id JOIN files f ON f.post_id=p.pk`)
	if err != nil {
		return err
	}
	defer rows.Close()
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO fts_files(rowid,name,text,notes) VALUES(?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for rows.Next() {
		var pk int64
		var f File
		var notes string
		if err := rows.Scan(&pk, &f.ID, &f.Name, &f.Extension, &f.Alt, &notes); err != nil {
			return err
		}
		var text string
		if doc := docs[f.ID]; doc != nil {
			if _, err := tx.ExecContext(ctx, `INSERT INTO file_texts(file_id,text,status,reason)
				VALUES(?,?,iif(?3='','ready','failed'),nullif(?3,''))`, pk, doc.Text, doc.Reason); err != nil {
				return err
			}
			text = doc.Indexed
		}
		if _, err := stmt.ExecContext(ctx, pk, f.indexName(), text, content.Normalize(notes)); err != nil {
			return err
		}
	}
	return rows.Err()
}
