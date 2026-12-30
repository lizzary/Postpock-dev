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

const (
	ModeFiles = "files"
	ModePosts = "posts"
)

// ResolveMode applies the same default before selecting content, checking
// permissions and recording the task's download requirements.
func ResolveMode(mode string) string {
	if mode == "" {
		return ModePosts
	}
	return mode
}

func validMode(mode string) bool {
	return mode == ModeFiles || ResolveMode(mode) == ModePosts
}

type Request struct {
	keyID      string     // Server-owned. Never bind this field from a client's JSON.
	preview    bool       // A preview needs the rendered size, but needn't retain the text.
	Mode       string     `json:"mode,omitempty"`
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

func (r Request) prepare(ctx context.Context, lib *library.Service, tx *sql.Tx, lang string, values bool) (catalog, error) {
	// The job may have waited in the export queue while its key was
	// revoked or restricted. Check grants in the same snapshot as the plan.
	if r.keyID != "" {
		permissions := []string{"export"}
		if ResolveMode(r.Mode) == ModePosts {
			permissions = append(permissions, "post.read")
		}
		if err := lib.CheckMCP(ctx, tx, r.keyID, r.AuthorIDs, permissions...); err != nil {
			return catalog{}, err
		}
	}
	if r.Limit < 0 {
		return catalog{}, library.InvalidField("limit")
	}
	if r.From != "" && !validDate(r.From) {
		return catalog{}, library.InvalidField("from")
	}
	if r.To != "" && (!validDate(r.To) || r.To < r.From) {
		return catalog{}, library.InvalidField("to")
	}
	if r.Time != nil && (r.Time.Local().Year() < 1 || r.Time.Local().Year() > 9999) {
		return catalog{}, library.InvalidField("time")
	}
	if r.PostIDs != nil {
		if r.From == "" || r.From != r.To {
			return catalog{}, library.InvalidField("postIds")
		}
		var count int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM posts p JOIN authors a ON p.author_id=a.pk
            WHERE p.id IN (SELECT value FROM json_each(?)) AND local_date(p.published_at)=? AND `+selectedAuthors,
			jsonList(r.PostIDs), r.From, jsonList(r.AuthorIDs)).Scan(&count)
		if err != nil {
			return catalog{}, err
		}
		if count != len(r.PostIDs) {
			return catalog{}, library.InvalidField("postIds")
		}
	}
	custom := false
	for _, p := range r.Template {
		if strings.HasPrefix(p.Key, customPrefix) {
			custom = true
			break
		}
	}
	return r.readKeys(ctx, tx, lang, custom, values)
}

const source = `SELECT f.id,f.name,f.extension,f.kind,f.role,f.size,f.crc32,
    coalesce(f.width,0),coalesce(f.height,0),coalesce(f.position,0),coalesce(f.image_position,0),
    p.pk,coalesce(p.remote_id,p.id),p.title,p.published_at,p.archived_at,a.name,coalesce(nullif(a.handle,''),a.id)
    FROM files f JOIN posts p ON p.pk=f.post_id JOIN authors a ON a.pk=p.author_id `

const postOrder = " ORDER BY coalesce(a.position,a.pk),p.published_at,p.id"

func Plan(ctx context.Context, lib *library.Service, req Request, lang string, now time.Time) ([]zipstream.Entry, error) {
	sel, err := single(lib).selectAuthors(ctx, req)
	if err != nil {
		return nil, err
	}
	entries, _, err := sel.plan(ctx, lang, now)
	return entries, err
}

func (req Request) filter() (string, []any) {
	filter := " WHERE " + selectedAuthors
	args := []any{jsonList(req.AuthorIDs)}
	if req.PostIDs != nil {
		filter += " AND p.id IN (SELECT value FROM json_each(?))"
		args = append(args, jsonList(req.PostIDs))
	} else {
		if req.From != "" {
			filter += " AND local_date(p.published_at)>=?"
			args = append(args, req.From)
		}
		if req.To != "" {
			filter += " AND local_date(p.published_at)<=?"
			args = append(args, req.To)
		}
	}
	if req.Extensions != nil {
		extension := "lower(f.extension)"
		if req.Mode == ModePosts {
			extension = "'md'"
		}
		filter += " AND " + extension + " IN (SELECT lower(value) FROM json_each(?))"
		args = append(args, jsonList(req.Extensions))
	}
	return filter, args
}

func (sel selection) plan(ctx context.Context, lang string, now time.Time) ([]zipstream.Entry, owners, error) {
	var entries []zipstream.Entry
	files := owners{}
	err := sel.read(ctx, lang, true, func(t template) error {
		req := sel[0].req
		now := req.timestamp(now)
		if req.Mode == ModePosts {
			var err error
			entries, err = sel.planPosts(ctx, t, lang, now, files)
			return err
		}
		root := &directory{}
		for _, part := range sel {
			filter, args := part.req.filter()
			query := source + filter + " AND " + library.ArticleFileSQL + postOrder + ",f.position,f.pk"
			rows, err := part.tx.QueryContext(ctx, query, args...)
			if err != nil {
				return err
			}
			chunk, err := expand(ctx, rows, t, part.keys, lang, now, root, len(entries))
			rows.Close()
			if err != nil {
				return err
			}
			if err := files.record(part.service, chunk); err != nil {
				return err
			}
			entries = append(entries, chunk...)
		}
		return nil
	})
	return entries, files, err
}

func Download(ctx context.Context, lib *library.Service, ids []string) ([]zipstream.Entry, error) {
	entries, _, err := single(lib).download(ctx, ids)
	return entries, err
}

func (c Collection) download(ctx context.Context, ids []string) ([]zipstream.Entry, owners, error) {
	if len(ids) == 0 {
		return nil, nil, library.InvalidField("fileIds")
	}
	groups, err := c.partition(ctx, ids, "file", "fileIds")
	if err != nil {
		return nil, nil, err
	}
	files := owners{}
	entries := make([]zipstream.Entry, len(ids))
	position := make(map[string]int, len(ids))
	for n, id := range ids {
		position[id] = n
	}
	root := &directory{}
	for i, group := range groups {
		if len(group) == 0 {
			continue
		}
		err := c[i].lib.Read(ctx, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, source+`JOIN json_each(?) requested ON f.id=requested.value
            WHERE `+library.ArticleFileSQL+" ORDER BY requested.key", jsonList(group))
			if err != nil {
				return err
			}
			defer rows.Close()
			t := template{{{Key: "authorName"}}, {{Key: "postTitle"}}, {{Key: "name"}}}
			chunk, err := expand(ctx, rows, t, catalog{}, "", time.Time{}, root, 0)
			if err != nil {
				return err
			}
			if len(chunk) != len(group) {
				return library.ErrNotFound
			}
			for _, entry := range chunk {
				entries[position[entry.FileID]] = entry
			}
			return files.record(c[i], chunk)
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return entries, files, nil
}

func expand(ctx context.Context, rows *sql.Rows, t template, keys catalog, lang string, now time.Time, root *directory, offset int) ([]zipstream.Entry, error) {
	entries := []zipstream.Entry{}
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
		f.exportPosition, f.custom = offset+len(entries)+1, keys.values[pk]
		entry.Size, entry.Modified = f.size, f.archived
		entry.Name = t.path(root, &f, lang)
		if len(entry.Name) > math.MaxUint16 {
			return nil, Problems{{len(t) - 1, "tooLong"}}
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
