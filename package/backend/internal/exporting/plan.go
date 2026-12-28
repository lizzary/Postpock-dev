// Package exporting plans ZIP entry names from a consistent library snapshot.
// File contents stay in the media store, including during preview.
package exporting

import (
	"context"
	"database/sql"
	"math"
	"strings"
	"time"

	"postpock/internal/library"
	"postpock/internal/zipstream"
)

type Request struct {
	keyID      string     // Server-owned. Never bind this field from a client's JSON.
	AuthorIDs  []string   `json:"authorIds"`
	From       string     `json:"from,omitempty"`
	To         string     `json:"to,omitempty"`
	PostIDs    []string   `json:"postIds"`
	Extensions []string   `json:"extensions"`
	Template   []Part     `json:"template"`
	Limit      int        `json:"limit,omitempty"`
	Time       *time.Time `json:"time,omitempty"`
}

func validDate(s string) bool {
	day, err := time.Parse(time.DateOnly, s)
	return err == nil && day.Year() > 0
}

func (r Request) timestamp(now time.Time) time.Time {
	if r.Time != nil {
		now = *r.Time
	}
	return now.Local().Truncate(time.Second)
}

func (r Request) prepare(ctx context.Context, tx *sql.Tx, lang string, values bool) (template, catalog, error) {
	if len(r.AuthorIDs) == 0 {
		return nil, catalog{}, library.InvalidField("authorIds")
	}
	// The job may have waited in the export queue while its key was
	// revoked or restricted. Check grants in the same snapshot as the plan.
	if r.keyID != "" {
		var count int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM mcp_keys k
			JOIN mcp_key_authors m ON m.key_id=k.pk JOIN authors a ON a.pk=m.author_id
			WHERE k.id=? AND EXISTS(SELECT 1 FROM json_each(k.permissions) WHERE value='export')
			AND `+selectedAuthors, r.keyID, jsonList(r.AuthorIDs)).Scan(&count)
		if err != nil {
			return nil, catalog{}, err
		}
		if count != len(r.AuthorIDs) {
			return nil, catalog{}, library.ErrNotFound
		}
	}
	if r.Limit < 0 {
		return nil, catalog{}, library.InvalidField("limit")
	}
	if r.From != "" && !validDate(r.From) {
		return nil, catalog{}, library.InvalidField("from")
	}
	if r.To != "" && (!validDate(r.To) || r.To < r.From) {
		return nil, catalog{}, library.InvalidField("to")
	}
	if r.Time != nil && (r.Time.Local().Year() < 1 || r.Time.Local().Year() > 9999) {
		return nil, catalog{}, library.InvalidField("time")
	}
	if r.PostIDs != nil {
		if r.From == "" || r.From != r.To {
			return nil, catalog{}, library.InvalidField("postIds")
		}
		var count int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM posts p JOIN authors a ON p.author_id=a.pk
            WHERE p.id IN (SELECT value FROM json_each(?)) AND local_date(p.published_at)=? AND `+selectedAuthors,
			jsonList(r.PostIDs), r.From, jsonList(r.AuthorIDs)).Scan(&count)
		if err != nil {
			return nil, catalog{}, err
		}
		if count != len(r.PostIDs) {
			return nil, catalog{}, library.InvalidField("postIds")
		}
	}
	custom := false
	for _, p := range r.Template {
		if strings.HasPrefix(p.Key, customPrefix) {
			custom = true
			break
		}
	}
	keys, err := readKeys(ctx, tx, r.AuthorIDs, lang, custom, values)
	if err != nil {
		return nil, catalog{}, err
	}
	t, err := compile(r.Template, keys.keys, keys.reason)
	return t, keys, err
}

const source = `SELECT f.id,f.name,f.extension,f.kind,f.role,f.size,f.crc32,
    coalesce(f.width,0),coalesce(f.height,0),coalesce(f.position,0),coalesce(f.image_position,0),
    p.pk,coalesce(p.remote_id,p.id),p.title,p.published_at,p.archived_at,a.name,coalesce(nullif(a.handle,''),a.id)
    FROM files f JOIN posts p ON p.pk=f.post_id JOIN authors a ON a.pk=p.author_id `

func Plan(ctx context.Context, lib *library.Service, req Request, lang string, now time.Time) ([]zipstream.Entry, error) {
	var entries []zipstream.Entry
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		t, keys, err := req.prepare(ctx, tx, lang, true)
		if err != nil {
			return err
		}
		query := source + "WHERE " + library.ArticleFileSQL + " AND " + selectedAuthors
		args := []any{jsonList(req.AuthorIDs)}
		if req.PostIDs != nil {
			query += " AND p.id IN (SELECT value FROM json_each(?))"
			args = append(args, jsonList(req.PostIDs))
		} else {
			if req.From != "" {
				query += " AND local_date(p.published_at)>=?"
				args = append(args, req.From)
			}
			if req.To != "" {
				query += " AND local_date(p.published_at)<=?"
				args = append(args, req.To)
			}
		}
		if req.Extensions != nil {
			query += " AND lower(f.extension) IN (SELECT lower(value) FROM json_each(?))"
			args = append(args, jsonList(req.Extensions))
		}
		query += " ORDER BY coalesce(a.position,a.pk),p.published_at,p.id,f.position,f.pk"
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		entries, err = expand(ctx, rows, t, keys, lang, req.timestamp(now))
		return err
	})
	return entries, err
}

func Download(ctx context.Context, lib *library.Service, ids []string) ([]zipstream.Entry, error) {
	if len(ids) == 0 {
		return nil, library.InvalidField("fileIds")
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			return nil, library.InvalidField("fileIds")
		}
		seen[id] = true
	}
	var entries []zipstream.Entry
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, source+`JOIN json_each(?) requested ON f.id=requested.value
            WHERE `+library.ArticleFileSQL+" ORDER BY requested.key", jsonList(ids))
		if err != nil {
			return err
		}
		defer rows.Close()
		t := template{{{Key: "authorName"}}, {{Key: "postTitle"}}, {{Key: "name"}}}
		entries, err = expand(ctx, rows, t, catalog{}, "", time.Time{})
		if err == nil && len(entries) != len(ids) {
			return library.ErrNotFound
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

func expand(ctx context.Context, rows *sql.Rows, t template, keys catalog, lang string, now time.Time) ([]zipstream.Entry, error) {
	entries := []zipstream.Entry{}
	root := &directory{}
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var entry zipstream.Entry
		var f file
		var pk, published, archived int64
		err := rows.Scan(&entry.FileID, &f.name, &f.extension, &f.kind, &f.role, &f.size, &entry.CRC32,
			&f.width, &f.height, &f.position, &f.imagePosition, &pk, &f.postID, &f.postTitle, &published,
			&archived, &f.authorName, &f.authorID)
		if err != nil {
			return nil, err
		}
		f.published, f.archived, f.exported = time.UnixMilli(published), time.UnixMilli(archived), now
		f.exportPosition, f.custom = len(entries)+1, keys.values[pk]
		entry.Size, entry.Modified = f.size, f.archived
		entry.Name = t.path(root, &f, lang)
		if len(entry.Name) > math.MaxUint16 {
			return nil, Problems{{len(t) - 1, "tooLong"}}
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
