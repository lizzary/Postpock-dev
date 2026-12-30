package exporting

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"postpock/internal/library"
)

type OptionsRequest struct {
	Mode      string   `json:"mode,omitempty"`
	AuthorIDs []string `json:"authorIds"`
	Home      bool     `json:"home"`
}

type Choices struct {
	platform        string
	Authors         []Author    `json:"authors"`
	Extensions      []Extension `json:"extensions"`
	Days            []Day       `json:"days"`
	Keys            []Key       `json:"keys"`
	CustomAvailable bool        `json:"customAvailable"`
	CustomReason    *string     `json:"customReason"`
}

type Author struct {
	DatabaseID string  `json:"databaseId,omitempty"`
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	PlatformID string  `json:"platformId"`
	Handle     *string `json:"handle"`
	Avatar     *string `json:"avatar"`
}

type Extension struct {
	Extension string `json:"extension"`
	Count     int    `json:"count"`
}

type Day struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

type DayRequest struct {
	Mode      string   `json:"mode,omitempty"`
	AuthorIDs []string `json:"authorIds"`
	Day       string   `json:"day"`
}

type Post struct {
	DatabaseID  string    `json:"databaseId,omitempty"`
	ID          string    `json:"id"`
	AuthorID    string    `json:"authorId"`
	Title       string    `json:"title"`
	PublishedAt time.Time `json:"publishedAt"`
	CoverID     *string   `json:"coverId"`
}

// Use one SQLite parameter for the whole set, even for a library-wide export.
func jsonList(ids []string) string {
	data, _ := json.Marshal(ids)
	return string(data)
}

const selectedAuthors = "a.id IN (SELECT value FROM json_each(?))"

func authorPlatform(ctx context.Context, tx *sql.Tx, ids []string) (int64, error) {
	query := "SELECT count(*),count(DISTINCT a.platform_id),coalesce(min(a.platform_id),0) FROM authors a"
	var args []any
	if len(ids) > 0 {
		query += " WHERE " + selectedAuthors
		args = append(args, jsonList(ids))
	}
	var count, platforms int
	var platform int64
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&count, &platforms, &platform); err != nil {
		return 0, err
	}
	if len(ids) > 0 && len(ids) != count {
		return 0, library.InvalidField("authorIds")
	}
	if platforms > 1 {
		return -1, nil
	}
	return platform, nil
}

func (r Request) readKeys(ctx context.Context, tx *sql.Tx, lang string, custom, retainValues bool) (catalog, error) {
	c := catalog{keys: standardKeys(lang, r.Mode)}
	platform, err := authorPlatform(ctx, tx, r.AuthorIDs)
	if err != nil {
		return c, err
	}
	switch {
	case platform == 0:
		c.reason = new("noAuthors")
	case platform == -1:
		c.reason = new("mixedPlatforms")
	default:
		err = tx.QueryRowContext(ctx, "SELECT CASE builtin WHEN 1 THEN 'id:'||id ELSE 'name:'||name END FROM platforms WHERE pk=?", platform).Scan(&c.platform)
		if err != nil || !custom {
			return c, err
		}
		var scope []string
		if r.keyID != "" {
			// An MCP template must not discover other authors' keys or translations.
			scope = r.AuthorIDs
		}
		err = c.load(ctx, tx, platform, lang, retainValues, scope)
	}
	return c, err
}

func Options(ctx context.Context, lib *library.Service, req OptionsRequest, lang string) (Choices, error) {
	req.Mode = ResolveMode(req.Mode)
	if !validMode(req.Mode) {
		return Choices{}, library.InvalidField("mode")
	}
	out := Choices{Authors: []Author{}, Extensions: []Extension{}, Days: []Day{}}
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		r := Request{Mode: req.Mode, AuthorIDs: req.AuthorIDs}
		keys, err := r.readKeys(ctx, tx, lang, true, false)
		if err != nil {
			return err
		}
		out.platform = keys.platform
		out.Keys, out.CustomAvailable, out.CustomReason = keys.keys, keys.reason == nil, keys.reason
		rows, err := tx.QueryContext(ctx, `SELECT a.id,a.name,p.id,NULLIF(a.handle,''),NULLIF(a.avatar,'') FROM authors a
            JOIN platforms p ON p.pk=a.platform_id ORDER BY p.position,coalesce(a.position,a.pk)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a Author
			if err := rows.Scan(&a.ID, &a.Name, &a.PlatformID, &a.Handle, &a.Avatar); err != nil {
				return err
			}
			out.Authors = append(out.Authors, a)
		}
		if err := rows.Err(); err != nil {
			return err
		}

		filter := ""
		var args []any
		if len(req.AuthorIDs) > 0 {
			filter = " WHERE " + selectedAuthors
			args = append(args, jsonList(req.AuthorIDs))
		}
		rows, err = tx.QueryContext(ctx, `SELECT local_date(p.published_at),count(*) FROM posts p
            JOIN authors a ON p.author_id=a.pk`+filter+" GROUP BY 1 ORDER BY 1 DESC", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d Day
			if err := rows.Scan(&d.Day, &d.Count); err != nil {
				return err
			}
			out.Days = append(out.Days, d)
		}
		if err := rows.Err(); err != nil {
			return err
		}

		if req.Home {
			filter, args = "", nil
		}
		extensions := `SELECT lower(f.extension),count(*) FROM files f
            JOIN authors a ON a.pk=f.author_id AND ` + library.ArticleFileSQL
		if req.Mode == ModePosts {
			extensions = "SELECT 'md',count(*) FROM posts p JOIN authors a ON a.pk=p.author_id"
		}
		rows, err = tx.QueryContext(ctx, extensions+filter+" GROUP BY 1 ORDER BY 1", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e Extension
			if err := rows.Scan(&e.Extension, &e.Count); err != nil {
				return err
			}
			out.Extensions = append(out.Extensions, e)
		}
		return rows.Err()
	})
	return out, err
}

func DayPosts(ctx context.Context, lib *library.Service, req DayRequest) ([]Post, error) {
	if !validMode(req.Mode) {
		return nil, library.InvalidField("mode")
	}
	if !validDate(req.Day) {
		return nil, library.InvalidField("day")
	}
	posts := []Post{}
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		if _, err := authorPlatform(ctx, tx, req.AuthorIDs); err != nil {
			return err
		}
		query := `SELECT p.id,a.id,p.title,p.published_at,` + library.PostCoverSQL + ` FROM posts p JOIN authors a ON p.author_id=a.pk
            WHERE local_date(p.published_at)=?`
		args := []any{req.Day}
		if len(req.AuthorIDs) > 0 {
			query += " AND " + selectedAuthors
			args = append(args, jsonList(req.AuthorIDs))
		}
		rows, err := tx.QueryContext(ctx, query+" ORDER BY p.published_at DESC,p.id DESC", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p Post
			var ms int64
			if err := rows.Scan(&p.ID, &p.AuthorID, &p.Title, &ms, &p.CoverID); err != nil {
				return err
			}
			p.PublishedAt = time.UnixMilli(ms)
			posts = append(posts, p)
		}
		return rows.Err()
	})
	return posts, err
}

func (c Collection) Options(ctx context.Context, in OptionsRequest, lang string) (Choices, error) {
	if len(c) == 1 {
		return Options(ctx, c[0].lib, in, lang)
	}
	groups, err := c.partition(ctx, in.AuthorIDs, "author", "authorIds")
	if err != nil {
		return Choices{}, err
	}
	libs := make(library.Collection, len(c))
	for i, s := range c {
		libs[i] = s.lib
	}
	platforms, err := libs.VisiblePlatforms(ctx)
	if err != nil {
		return Choices{}, err
	}
	out := Choices{Authors: []Author{}, Extensions: []Extension{}, Days: []Day{}}
	days, exts := map[string]int{}, map[string]int{}
	keys := catalog{keys: standardKeys(lang, ResolveMode(in.Mode)), reason: new("noAuthors")}
	for i, s := range c {
		local := in
		local.AuthorIDs = groups[i]
		result, err := Options(ctx, s.lib, local, lang)
		if err != nil {
			return Choices{}, err
		}
		for _, a := range result.Authors {
			a.DatabaseID = s.lib.DatabaseID()
			a.PlatformID = platforms.DisplayID(a.PlatformID)
			out.Authors = append(out.Authors, a)
		}
		selected := len(in.AuthorIDs) == 0 || len(groups[i]) > 0
		if selected {
			keys.merge(catalog{platform: result.platform, keys: result.Keys, reason: result.CustomReason})
			for _, d := range result.Days {
				days[d.Day] += d.Count
			}
		}
		if selected || in.Home {
			for _, e := range result.Extensions {
				exts[e.Extension] += e.Count
			}
		}
	}
	for day, count := range days {
		out.Days = append(out.Days, Day{day, count})
	}
	for ext, count := range exts {
		out.Extensions = append(out.Extensions, Extension{ext, count})
	}
	slices.SortFunc(out.Days, func(a, b Day) int { return cmp.Compare(b.Day, a.Day) })
	slices.SortFunc(out.Extensions, func(a, b Extension) int { return cmp.Compare(a.Extension, b.Extension) })
	out.Keys, out.CustomReason, out.CustomAvailable = keys.keys, keys.reason, keys.reason == nil
	return out, nil
}

func (c Collection) DayPosts(ctx context.Context, in DayRequest) ([]Post, error) {
	if len(c) == 1 {
		return DayPosts(ctx, c[0].lib, in)
	}
	groups, err := c.partition(ctx, in.AuthorIDs, "author", "authorIds")
	if err != nil {
		return nil, err
	}
	out := []Post{}
	for i, s := range c {
		if len(in.AuthorIDs) > 0 && len(groups[i]) == 0 {
			continue
		}
		local := in
		local.AuthorIDs = groups[i]
		posts, err := DayPosts(ctx, s.lib, local)
		if err != nil {
			return nil, err
		}
		for _, p := range posts {
			p.DatabaseID = s.lib.DatabaseID()
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b Post) int { return cmp.Or(b.PublishedAt.Compare(a.PublishedAt), cmp.Compare(b.ID, a.ID)) })
	return out, nil
}
