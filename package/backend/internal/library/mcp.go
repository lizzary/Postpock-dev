package library

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// Evaluate the parent relationship in the same snapshot as the content.
// The single parameter is the selected platforms and authors for this DB.
const ScopeAuthorsSQL = `WITH scope(data) AS (VALUES (?))
	SELECT a.pk FROM authors a JOIN platforms p ON p.pk=a.platform_id
	WHERE a.id IN (SELECT j.value FROM scope,json_each(data,'$.authorIds') j)
	AND p.id IN (SELECT j.value FROM scope,json_each(data,'$.platformIds') j)`

// Jobs may run long after submission. Load the current primary's permissions
// and check the authors in the transaction used for the import or export.
func (s *Service) CheckMCP(ctx context.Context, tx *sql.Tx, keyID string, authors []string, permissions ...string) error {
	rights, err := json.Marshal(permissions)
	if err != nil {
		return err
	}
	var scope string
	read := func(auth *sql.Tx) error {
		return auth.QueryRowContext(ctx, `SELECT db.value FROM mcp_keys k,json_each(k.scope) db
			WHERE k.id=? AND db.key=? AND NOT EXISTS (
			SELECT value FROM json_each(?) EXCEPT SELECT value FROM json_each(k.permissions))`,
			keyID, s.DatabaseID(), string(rights)).Scan(&scope)
	}
	if primary := s.db.Primary.Load(); primary != nil {
		err = primary.Read(ctx, read)
	} else {
		err = read(tx)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	ids, err := json.Marshal(authors)
	if err != nil {
		return err
	}
	var count int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM authors WHERE id IN (SELECT value FROM json_each(?))
		AND pk IN (`+ScopeAuthorsSQL+`)`, string(ids), scope).Scan(&count)
	if err == nil && count != len(authors) {
		return ErrNotFound
	}
	return err
}

// PostsForKey orders only compact keys across libraries. File counts, covers
// and other summary fields are fetched for the selected page alone.
func (c Collection) PostsForKey(ctx context.Context, filter func(string) string, q PostQuery) (PostPage, error) {
	if len(c) == 1 {
		return c[0].PostsForKey(ctx, filter(c[0].DatabaseID()), q)
	}
	if q.Page == 0 {
		q.Page = 1
	}
	if q.PageSize == 0 {
		q.PageSize = 50
	}
	if q.Page < 1 {
		return PostPage{}, invalid("page")
	}
	if q.PageSize < 1 || q.PageSize > 200 {
		return PostPage{}, invalid("pageSize")
	}
	if _, err := q.orderBy(); err != nil {
		return PostPage{}, err
	}
	type item struct {
		lib                 *Service
		id, title           string
		published, archived int64
	}
	var items []item
	for _, s := range c {
		scope := filter(s.DatabaseID())
		err := s.db.Read(ctx, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, `SELECT id,title_key,published_at,archived_at FROM posts
         WHERE author_id IN (`+ScopeAuthorsSQL+")", scope)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				v := item{lib: s}
				if err := rows.Scan(&v.id, &v.title, &v.published, &v.archived); err != nil {
					return err
				}
				items = append(items, v)
			}
			return rows.Err()
		})
		if err != nil {
			return PostPage{}, err
		}
	}
	result := PostPage{Total: len(items), Posts: []PostSummary{}}
	if q.Page-1 > len(items)/q.PageSize {
		return result, nil
	}
	slices.SortFunc(items, func(a, b item) int {
		var n int
		switch q.Sort {
		case "title":
			n = cmp.Compare(a.title, b.title)
		case "archivedAt":
			n = cmp.Compare(a.archived, b.archived)
		default:
			n = cmp.Compare(a.published, b.published)
		}
		n = cmp.Or(n, cmp.Compare(a.id, b.id), cmp.Compare(a.lib.DatabaseID(), b.lib.DatabaseID()))
		if q.Order == "asc" {
			return n
		}
		return -n
	})
	start := (q.Page - 1) * q.PageSize
	page := items[start:min(start+q.PageSize, len(items))]
	for _, s := range c {
		var ids []string
		for _, v := range page {
			if v.lib == s {
				ids = append(ids, v.id)
			}
		}
		if len(ids) == 0 {
			continue
		}
		raw, err := json.Marshal(ids)
		if err != nil {
			return PostPage{}, err
		}
		scope := filter(s.DatabaseID())
		err = s.db.Read(ctx, func(tx *sql.Tx) error {
			posts, err := postSummaries(ctx, tx, `WHERE p.id IN (SELECT value FROM json_each(?)) AND p.author_id IN (`+ScopeAuthorsSQL+")", string(raw), scope)
			if err != nil {
				return err
			}
			for i := range posts {
				posts[i].DatabaseID = s.DatabaseID()
			}
			result.Posts = append(result.Posts, posts...)
			return nil
		})
		if err != nil {
			return PostPage{}, err
		}
	}
	ranks := make(map[[2]string]int, len(page))
	for i, v := range page {
		ranks[[2]string{v.lib.DatabaseID(), v.id}] = i
	}
	slices.SortFunc(result.Posts, func(a, b PostSummary) int {
		return cmp.Compare(ranks[[2]string{a.DatabaseID, a.ID}], ranks[[2]string{b.DatabaseID, b.ID}])
	})
	return result, nil
}
