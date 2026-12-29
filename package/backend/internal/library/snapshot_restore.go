package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"postpock/internal/content"
	"postpock/internal/filestore"
)

// RestoreSnapshot publishes the prepared manifests in the caller's transaction,
// alongside the baseline and the removal of the interrupted-load marker.
func RestoreSnapshot(ctx context.Context, tx *sql.Tx, records []SnapshotRecord) error {
	var catalog savedCatalog
	authors := map[string]savedAuthor{}
	unchangedAuthors := map[string]bool{}
	// json_each('null') yields a single NULL, which would suppress every
	// deletion in a NOT IN clause when all articles have changed.
	unchangedPosts := []string{}
	for _, r := range records {
		switch r.Kind {
		case "library":
			if err := json.Unmarshal(r.Data, &catalog); err != nil {
				return err
			}
		case "author":
			var a savedAuthor
			if err := json.Unmarshal(r.Data, &a); err != nil {
				return err
			}
			authors[r.ID] = a
			unchangedAuthors[r.ID] = r.unchanged
		case "post":
			if r.unchanged || r.favoritesOnly {
				unchangedPosts = append(unchangedPosts, r.ID)
			}
		}
	}
	if catalog.Kind != "library" || len(catalog.Order) != len(authors) {
		return invalid("catalog")
	}

	// Retain the rowids of live authors and identical articles, including their
	// FTS and vector rows. Deletion triggers dispose of the other virtual rows.
	keepPosts, _ := json.Marshal(unchangedPosts)
	keepAuthors, _ := json.Marshal(catalog.Order)
	if _, err := tx.ExecContext(ctx, `DELETE FROM deleted_posts; DELETE FROM checklists; DELETE FROM favorites WHERE removed_at IS NOT NULL`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM posts WHERE id NOT IN (SELECT value FROM json_each(?))", string(keepPosts)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM authors WHERE id NOT IN (SELECT value FROM json_each(?))", string(keepAuthors)); err != nil {
		return err
	}

	// An old remote ID may now be in use by a different author. Release all
	// changed bindings and profile file IDs before restoring any of them.
	changed := []string{}
	for _, id := range catalog.Order {
		if !unchangedAuthors[id] {
			changed = append(changed, id)
		}
	}
	if len(changed) > 0 {
		ids, _ := json.Marshal(changed)
		if _, err := tx.ExecContext(ctx, "UPDATE authors SET remote_id=NULL WHERE id IN (SELECT value FROM json_each(?))", string(ids)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE post_id IS NULL AND author_id IN
			(SELECT pk FROM authors WHERE id IN (SELECT value FROM json_each(?)))`, string(ids)); err != nil {
			return err
		}
	}

	platforms := make([]string, 0, len(catalog.Platforms))
	for _, p := range catalog.Platforms {
		platforms = append(platforms, p.ID)
		_, err := tx.ExecContext(ctx, `INSERT INTO platforms(id,name,color,icon,url,author_url,position,builtin,revision)
			VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,color=excluded.color,
			icon=excluded.icon,url=excluded.url,author_url=excluded.author_url,position=excluded.position,
			revision=excluded.revision WHERE platforms.revision<>excluded.revision OR platforms.name<>excluded.name
			OR platforms.color<>excluded.color OR platforms.icon<>excluded.icon OR platforms.url<>excluded.url
			OR platforms.author_url<>excluded.author_url OR platforms.position<>excluded.position`,
			p.ID, p.Name, p.Color, p.Icon, p.URL, p.AuthorURL, p.Position, p.Builtin, p.Revision)
		if err != nil {
			return err
		}
	}
	views := savedViews{}
	maps.Copy(views, catalog.Views)
	for i, id := range catalog.Order {
		a := authors[id]
		if unchangedAuthors[id] {
			if _, err := tx.ExecContext(ctx, `UPDATE authors SET position=?1 WHERE id=?2 AND coalesce(position,pk)<>?1`, i+1, id); err != nil {
				return err
			}
		} else if err := a.restore(ctx, tx, i+1); err != nil {
			return fmt.Errorf("restore author %s: %w", id, err)
		}
		maps.Copy(views, a.Views)
	}
	if err := views.restore(ctx, tx); err != nil {
		return err
	}
	keepPlatforms, _ := json.Marshal(platforms)
	if _, err := tx.ExecContext(ctx, "DELETE FROM platforms WHERE id NOT IN (SELECT value FROM json_each(?))", string(keepPlatforms)); err != nil {
		return err
	}
	for _, r := range records {
		if r.Kind != "post" || r.unchanged {
			continue
		}
		var p savedPost
		if err := json.Unmarshal(r.Data, &p); err != nil {
			return err
		}
		if r.favoritesOnly {
			var pk int64
			if err := tx.QueryRowContext(ctx, "SELECT pk FROM posts WHERE id=?", r.ID).Scan(&pk); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM favorites WHERE post_id=?", pk); err != nil {
				return err
			}
			if err := p.restoreFavorites(ctx, tx, pk); err != nil {
				return err
			}
			continue
		}
		if err := p.restore(ctx, tx, r); err != nil {
			return fmt.Errorf("restore post %s: %w", r.ID, err)
		}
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

func (v savedViews) restore(ctx context.Context, tx *sql.Tx) error {
	scopes, _ := json.Marshal(slices.AppendSeq([]string{}, maps.Keys(v)))
	if _, err := tx.ExecContext(ctx, `DELETE FROM view_prefs WHERE scope NOT IN (SELECT value FROM json_each(?))`, string(scopes)); err != nil {
		return err
	}
	for scope, value := range v {
		// Remove manifest indentation before storing application JSON.
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO view_prefs(scope,value) VALUES(?,?)
			ON CONFLICT(scope) DO UPDATE SET value=excluded.value WHERE value<>excluded.value`, scope, string(raw)); err != nil {
			return err
		}
	}
	return nil
}

func (a savedAuthor) restore(ctx context.Context, tx *sql.Tx, position int) error {
	// Divergent histories can have the same text revision and different author
	// names. The author name is part of the article's vector input.
	if _, err := tx.ExecContext(ctx, `UPDATE index_entries SET text_revision=0 WHERE file_id IS NULL
		AND post_id IN (SELECT p.pk FROM posts p JOIN authors a ON a.pk=p.author_id WHERE a.id=? AND a.name<>?)`, a.ID, a.Name); err != nil {
		return err
	}
	edited, _ := json.Marshal(a.Edited)
	_, err := tx.ExecContext(ctx, `INSERT INTO authors(id,platform_id,position,handle,remote_id,name,bio,url,avatar,header,cover,crop,edited,revision)
		VALUES(?,(SELECT pk FROM platforms WHERE id=?),?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET platform_id=excluded.platform_id,position=excluded.position,handle=excluded.handle,
		remote_id=excluded.remote_id,name=excluded.name,bio=excluded.bio,url=excluded.url,avatar=excluded.avatar,
		header=excluded.header,cover=excluded.cover,crop=excluded.crop,edited=excluded.edited,revision=excluded.revision`,
		a.ID, a.PlatformID, position, a.Handle, a.RemoteID, a.Name, a.Bio, a.URL, a.Avatar, a.Header, a.Cover, a.Crop, string(edited), a.Revision)
	if err != nil {
		return err
	}
	for _, file := range a.Files {
		if err := file.restore(ctx, tx, a.ID, 0, nil); err != nil {
			return err
		}
	}
	return nil
}

func (f savedFile) restore(ctx context.Context, tx *sql.Tx, author string, pk int64, doc *filestore.Document) error {
	file := File{File: f.File, Role: f.Role, Position: f.Position, ImagePosition: f.ImagePosition, Alt: f.Alt}
	if err := insertFile(ctx, tx, author, pk, file, doc); err != nil {
		return err
	}
	if f.SourceID != nil {
		_, err := tx.ExecContext(ctx, "UPDATE files SET source_id=? WHERE id=?", *f.SourceID, f.ID)
		return err
	}
	return nil
}

func (p savedPost) restore(ctx context.Context, tx *sql.Tx, record SnapshotRecord) error {
	f := p.Article.Posts[0]
	body, err := json.Marshal(f.Body)
	if err != nil {
		return err
	}
	var pk int64
	err = tx.QueryRowContext(ctx, `INSERT INTO posts(id,author_id,remote_id,source_url,title,subtitle,title_key,published_at,
		archived_at,cover_id,body,language,source_hash,fingerprint,source_updated_at,parser_version,local_modified,
		edited_at,revision,text_revision,last_viewed_at) VALUES(?,(SELECT pk FROM authors WHERE id=?),?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) RETURNING pk`,
		f.ID, p.AuthorID, f.RemoteID, f.SourceURL, f.Title, f.Subtitle, content.TitleKey(f.Title), f.Published, f.Archived, f.Cover,
		string(body), f.Language, f.SourceHash, f.Fingerprint, f.Updated, f.Parser, f.Modified, f.Edited, f.Revision, f.TextRevision, record.lastViewedAt).Scan(&pk)
	if err != nil {
		return err
	}
	for _, key := range p.Article.Keys {
		var labels any
		if key.Labels != nil {
			data, _ := json.Marshal(key.Labels)
			labels = string(data)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO post_keys(post_id,kind,key,value,labels) VALUES(?,?,?,?,?)", pk, key.Kind, key.Key, key.Value, labels); err != nil {
			return err
		}
	}
	for _, file := range p.Article.Files {
		if err := file.restore(ctx, tx, p.AuthorID, pk, record.documents[file.ID]); err != nil {
			return err
		}
	}
	if err := p.restoreFavorites(ctx, tx, pk); err != nil {
		return err
	}
	for _, note := range p.Article.Notes {
		data, err := json.Marshal(note.Data)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO notes(file_id,position,data)
			VALUES((SELECT pk FROM files WHERE id=? AND post_id=?),?,?)`, note.FileID, pk, note.Position, string(data)); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO fts_posts(rowid,title,body,notes) VALUES(?,?,?,'')`, pk,
		content.Normalize(f.Title+" "+f.Subtitle), content.Normalize(f.Body.Text()))
	if err != nil {
		return err
	}
	if len(p.Article.Notes) > 0 {
		_, err = refreshNoteText(ctx, tx, pk)
	}
	return err
}

func (p savedPost) restoreFavorites(ctx context.Context, tx *sql.Tx, pk int64) error {
	for _, fav := range p.Article.Favorites {
		if _, err := tx.ExecContext(ctx, `INSERT INTO favorites(id,post_id,file_id,added_at,batch_order,position)
			VALUES(?,?,(SELECT pk FROM files WHERE id=? AND post_id=?),?,?,?)`,
			fav.ID, pk, fav.FileID, pk, fav.AddedAt, fav.BatchOrder, fav.Position); err != nil {
			return err
		}
	}
	return nil
}
