package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"postpock/internal/events"
	"postpock/internal/store"
)

// Both directions use the same explicit columns. The article is separate from
// the derived indexes, which don't belong in a snapshot. Integer keys remain
// reserved while deleted, so every file, chunk and virtual row keeps its ID.
type savedTable struct {
	name, columns, filter string
}

var articleTables = []savedTable{
	{"posts", "pk,id,author_id,remote_id,source_url,title,subtitle,title_key,published_at,archived_at,cover_id,body,language,source_hash,fingerprint,source_updated_at,parser_version,local_modified,edited_at,revision,text_revision,last_viewed_at", "pk=p.pk"},
	{"post_keys", "post_id,kind,key,value,labels", "post_id=p.pk ORDER BY key"},
	{"files", "pk,id,author_id,post_id,role,kind,mime,name,extension,size,width,height,duration_ms,sample_hash,crc32,source_id,position,image_position,alt", "post_id=p.pk ORDER BY position,id"},
	{"notes", "pk,file_id,position,data", "file_id IN (SELECT pk FROM files WHERE post_id=p.pk) ORDER BY (SELECT id FROM files WHERE pk=file_id),position"},
	{"favorites", "id,post_id,file_id,added_at,batch_order,position", "post_id=p.pk AND removed_at IS NULL ORDER BY id"},
}

var indexTables = func() []savedTable {
	tables := []savedTable{
		{"file_texts", "file_id,text,status,reason", "file_id IN (SELECT pk FROM files WHERE post_id=p.pk)"},
		{"index_entries", "pk,post_id,file_id,model,text_revision,status,reason,updated_at", "post_id=p.pk"},
		{"text_chunks", "pk,post_id,file_id,field,position,text,hash", "post_id=p.pk"},
		{"fts_posts", "rowid,title,body,notes", "rowid=p.pk"},
		{"fts_files", "rowid,name,text", "rowid IN (SELECT pk FROM files WHERE post_id=p.pk)"},
	}
	for _, name := range store.TextVectorTables {
		tables = append(tables, savedTable{name, "rowid,vector,author_id,field", "rowid IN (SELECT pk FROM text_chunks WHERE post_id=p.pk)"})
	}
	for _, name := range store.ImageVectorTables {
		tables = append(tables, savedTable{name, "rowid,vector,author_id,field", "rowid IN (SELECT pk FROM files WHERE post_id=p.pk)"})
	}
	return tables
}()

// Only undo needs the local integer keys. A snapshot can travel to another
// database, so the only cross-row reference it needs is the public file ID.
func packTables(tables []savedTable, portable bool) string {
	var entries []string
	for _, t := range tables {
		var fields []string
		for col := range strings.SplitSeq(t.columns, ",") {
			value := col
			if portable {
				switch col {
				case "pk", "post_id", "author_id", "title_key", "last_viewed_at":
					continue
				case "file_id":
					value = "(SELECT id FROM files WHERE pk=file_id)"
				case "data", "labels":
					value = "json(" + col + ")"
				case "sample_hash":
					col = "sampleHash"
				case "duration_ms":
					col = "durationMs"
				}
			}
			switch col {
			case "vector":
				value = "hex(vector)"
			case "body":
				if t.name == "posts" {
					value = "json(body)"
				}
			}
			fields = append(fields, "'"+col+"',"+value)
		}
		// Ordering before aggregation keeps the article representation stable.
		entries = append(entries, fmt.Sprintf("'%s',json((SELECT json_group_array(json(row_data)) FROM (SELECT json_object(%s) AS row_data FROM %s WHERE %s)))",
			t.name, strings.Join(fields, ","), t.name, t.filter))
	}
	return "json_object(" + strings.Join(entries, ",") + ")"
}

var archivePostsSQL = `INSERT INTO deleted_posts(token,post_id,author_id,expires_at,data)
    SELECT ?1,p.id,p.author_id,?2,json_object(
        'article',` + packTables(articleTables, false) + `,
        'indexes',` + packTables(indexTables, false) + `,
        'authorName',a.name,'status',c.status,'reason',c.reason)
    FROM posts p JOIN authors a ON a.pk=p.author_id
    LEFT JOIN checklist_items c ON c.author_id=p.author_id AND c.remote_id=p.remote_id
    WHERE p.id IN (SELECT value FROM json_each(?3))`

func restoreTables(ctx context.Context, tx *sql.Tx, token, ids, group string, tables []savedTable) error {
	for _, t := range tables {
		var fields []string
		for col := range strings.SplitSeq(t.columns, ",") {
			value := "json_extract(r.value,'$." + col + "')"
			switch col {
			case "vector":
				value = "unhex(" + value + ")"
			case "text_revision":
				if t.name == "posts" {
					value += ` + (json_extract(d.data,'$.authorName') != (SELECT name FROM authors WHERE pk=d.author_id))`
				}
			}
			fields = append(fields, value)
		}
		query := fmt.Sprintf(`INSERT INTO %s(%s) SELECT %s
            FROM deleted_posts d,json_each(d.data,'$.%s.%s') r
            WHERE d.token=? AND d.post_id IN (SELECT value FROM json_each(?))`,
			t.name, t.columns, strings.Join(fields, ","), group, t.name)
		if _, err := tx.ExecContext(ctx, query, token, ids); err != nil {
			return fmt.Errorf("restore %s: %w", t.name, err)
		}
	}
	return nil
}

type Undo struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (s *Service) DeletePosts(ctx context.Context, ids []string) (Undo, error) {
	if len(ids) == 0 || len(ids) > 200 {
		return Undo{}, invalid("ids")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			return Undo{}, invalid("ids")
		}
		seen[id] = true
	}
	batch, err := json.Marshal(ids)
	if err != nil {
		return Undo{}, err
	}
	undo := Undo{Token: newID("undo")}
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		undo.ExpiresAt = s.now().Add(10 * time.Minute).Truncate(time.Millisecond)
		result, err := tx.ExecContext(ctx, archivePostsSQL, undo.Token, undo.ExpiresAt.UnixMilli(), string(batch))
		if err != nil {
			return fmt.Errorf("archive posts: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != int64(len(ids)) {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `UPDATE checklist_items SET status='unsynced',reason=NULL
            WHERE (author_id,remote_id) IN (SELECT author_id,remote_id FROM posts WHERE id IN
            (SELECT post_id FROM deleted_posts WHERE token=?) AND remote_id IS NOT NULL)`, undo.Token); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM posts WHERE id IN (SELECT post_id FROM deleted_posts WHERE token=?)", undo.Token)
		return err
	})
	if err != nil {
		return Undo{}, err
	}
	s.changed(nil, ids)
	s.bus.Publish(events.Change{Topic: events.Checklists, PostIDs: ids, Deleted: true})
	return undo, nil
}

// Re-synced posts take precedence. Consuming the token also releases their old
// media directories, without touching a live replacement with the same ID.
func (s *Service) RestorePosts(ctx context.Context, token string) ([]string, error) {
	if token == "" {
		return nil, invalid("token")
	}
	var restored, paths []string
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT a.id,d.post_id,d.expires_at>?1,
            EXISTS(SELECT 1 FROM posts WHERE id=d.post_id),
            EXISTS(SELECT 1 FROM posts WHERE author_id=d.author_id AND remote_id=json_extract(d.data,'$.article.posts[0].remote_id'))
            FROM deleted_posts d JOIN authors a ON d.author_id=a.pk WHERE token=?2`, s.now().UnixMilli(), token)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var aid, id string
			var valid, live, synced bool
			if err := rows.Scan(&aid, &id, &valid, &live, &synced); err != nil {
				return err
			}
			if valid && !live && !synced {
				restored = append(restored, id)
			} else if !live {
				paths = append(paths, "media/"+aid+"/"+id)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(restored) > 0 {
			ids, err := json.Marshal(restored)
			if err != nil {
				return err
			}
			if err := restoreTables(ctx, tx, token, string(ids), "article", articleTables); err != nil {
				return err
			}
			if err := restoreTables(ctx, tx, token, string(ids), "indexes", indexTables); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM app_state WHERE key IN
				(SELECT `+IgnoredPostKeySQL+` FROM posts i WHERE i.id IN (SELECT value FROM json_each(?)) AND i.remote_id IS NOT NULL)`, string(ids)); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE checklist_items AS c SET
                status=CASE WHEN c.status='unavailable' THEN 'synced' ELSE coalesce(json_extract(d.data,'$.status'),'synced') END,
                reason=coalesce(c.reason,json_extract(d.data,'$.reason'))
                FROM deleted_posts d JOIN posts p ON p.id=d.post_id
                WHERE d.token=? AND c.author_id=p.author_id AND c.remote_id=p.remote_id AND c.status IN ('unsynced','unavailable')
                AND d.post_id IN (SELECT value FROM json_each(?))`, token, string(ids)); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM deleted_posts WHERE token=?", token); err != nil {
			return err
		}
		return forgetMissingLastPost(ctx, tx)
	})
	if err != nil {
		return nil, err
	}
	s.removeMedia(paths)
	if len(restored) == 0 {
		return nil, ErrConflict
	}
	s.changed(nil, restored)
	s.checklistChanged(nil, restored)
	return restored, nil
}

func (s *Service) PurgeExpired(ctx context.Context) error {
	var paths []string
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		now := s.now().UnixMilli()
		rows, err := tx.QueryContext(ctx, `SELECT a.id,d.post_id FROM deleted_posts d JOIN authors a ON a.pk=d.author_id
            WHERE d.expires_at<=? AND NOT EXISTS(SELECT 1 FROM posts WHERE id=d.post_id)`, now)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var aid, id string
			if err := rows.Scan(&aid, &id); err != nil {
				return err
			}
			paths = append(paths, "media/"+aid+"/"+id)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM deleted_posts WHERE expires_at<=?", now); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM favorites WHERE removed_at<=?", now-favoriteUndo.Milliseconds()); err != nil {
			return err
		}
		return forgetMissingLastPost(ctx, tx)
	})
	if err == nil {
		s.removeMedia(paths)
	}
	return err
}

// A pending undo can bring back the last visited article without displacing
// a newer view. Permanent removal should leave no stale reference.
func forgetMissingLastPost(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM app_state WHERE key='lastPostId'
        AND NOT EXISTS(SELECT 1 FROM posts WHERE id=app_state.value)
        AND NOT EXISTS(SELECT 1 FROM deleted_posts WHERE post_id=app_state.value)`)
	return err
}
