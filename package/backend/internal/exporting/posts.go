package exporting

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"postpock/internal/content"
	"postpock/internal/zipstream"
)

const postSource = " FROM posts p JOIN authors a ON a.pk=p.author_id "
const assetDir = "access"

type postPlan struct {
	file
	id, path, sourceURL, cover string
	assets                     map[string]asset
}

type asset struct {
	path, original, kind, role string
}

// Plan the whole selection before rendering forward references. Keep only
// names and file metadata between queries, and decode one body at a time.
func (r Request) planPosts(ctx context.Context, tx *sql.Tx, filter string, args []any, t template, keys catalog, lang string, now time.Time) ([]zipstream.Entry, error) {
	rows, err := tx.QueryContext(ctx, `SELECT p.pk,p.id,coalesce(p.remote_id,p.id),p.title,
		coalesce(p.source_url,''),coalesce(p.cover_id,''),p.published_at,p.archived_at,
		a.name,coalesce(nullif(a.handle,''),a.id)`+postSource+filter+postOrder, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	root := &directory{}
	// A user directory called Access must not merge into the flat resource directory.
	root.unique(assetDir, "")
	posts := make(map[string]*postPlan)
	var entries []zipstream.Entry
	// With a size-dependent name, even a self-link would depend on the
	// rendered byte count. Keep those links by identity instead of by path.
	bySize := slices.Contains(r.Template, Part{Key: "size"})
	for rows.Next() {
		p := &postPlan{}
		var pk, published, archived int64
		if err := rows.Scan(&pk, &p.id, &p.postID, &p.postTitle, &p.sourceURL, &p.cover,
			&published, &archived, &p.authorName, &p.authorID); err != nil {
			return nil, err
		}
		p.name, p.extension, p.role = p.postTitle, "md", "post"
		p.position, p.exportPosition, p.custom = 1, len(entries)+1, keys.values[pk]
		p.published, p.archived, p.exported = time.UnixMilli(published), time.UnixMilli(archived), now
		if !bySize {
			p.path = t.path(root, &p.file, lang)
			if len(p.path) > math.MaxUint16 {
				return nil, Problems{{len(t) - 1, "tooLong"}}
			}
		}
		posts[p.id] = p
		entries = append(entries, zipstream.Entry{FileID: p.id, Name: p.path, Modified: p.archived})
	}
	if err := rows.Err(); err != nil || len(entries) == 0 {
		return nil, err
	}

	assets, err := planAssets(ctx, tx, filter, args, posts, now)
	if err != nil {
		return nil, err
	}
	// No ORDER BY here: don't make SQLite sort the library's full bodies.
	rows, err = tx.QueryContext(ctx, "SELECT p.id,p.subtitle,p.body"+postSource+filter, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prefix := strings.Repeat("../", len(t)-1)
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var id, subtitle string
		var raw []byte
		if err := rows.Scan(&id, &subtitle, &raw); err != nil {
			return nil, err
		}
		var body content.Body
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, fmt.Errorf("decode post %s: %w", id, err)
		}
		p := posts[id]
		md := markdown{post: p, posts: posts, subtitle: subtitle, prefix: prefix, restricted: r.keyID != ""}
		data, err := md.render(body)
		if err != nil {
			return nil, fmt.Errorf("export post %s: %w", id, err)
		}
		e := &entries[p.exportPosition-1]
		if r.preview {
			e.Size = int64(len(data))
		} else {
			e.SetData(data)
		}
		p.assets = nil
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if bySize {
		for i := range entries {
			e := &entries[i]
			p := posts[e.FileID]
			p.size = e.Size
			e.Name = t.path(root, &p.file, lang)
			if len(e.Name) > math.MaxUint16 {
				return nil, Problems{{len(t) - 1, "tooLong"}}
			}
		}
	}
	return append(entries, assets...), nil
}

func planAssets(ctx context.Context, tx *sql.Tx, filter string, args []any, posts map[string]*postPlan, now time.Time) ([]zipstream.Entry, error) {
	// Unlike a standalone file export, a full post also owns its card images and video posters.
	rows, err := tx.QueryContext(ctx, `SELECT p.id,f.id,f.name,f.extension,f.kind,f.role,f.size,f.crc32`+
		postSource+" JOIN files f ON f.post_id=p.pk "+filter+postOrder+",f.position,f.pk", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []zipstream.Entry{{Name: assetDir + "/", Modified: now}}
	dir := &directory{}
	for rows.Next() {
		var id, name, ext string
		var e zipstream.Entry
		var a asset
		if err := rows.Scan(&id, &e.FileID, &name, &ext, &a.kind, &a.role, &e.Size, &e.CRC32); err != nil {
			return nil, err
		}
		if ext != "" {
			ext = "." + ext
		}
		a.original = name + ext
		if name = clean(name); name == "" {
			name = "_"
		}
		a.path = assetDir + "/" + dir.unique(name, ext)
		p := posts[id]
		if p.assets == nil {
			p.assets = make(map[string]asset)
		}
		p.assets[e.FileID] = a
		e.Name, e.Modified = a.path, p.archived
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
