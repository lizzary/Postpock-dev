package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// Only public identifiers travel outside a library. The SQL integer primary
// keys, including FTS/vector rowids, always stay in their own database.
var objectQueries = map[string]string{
	"author":   "SELECT id FROM authors WHERE id IN requested",
	"post":     "SELECT id FROM posts WHERE id IN requested",
	"file":     "SELECT id FROM files WHERE id IN requested UNION SELECT f.value->>'id'" + waitingFiles + "WHERE f.value->>'id' IN requested",
	"platform": "SELECT id FROM platforms WHERE id IN requested AND (builtin=0 OR ?2=1)",
	"favorite": "SELECT id FROM favorites WHERE id IN requested",
	"snapshot": "SELECT id FROM snapshots WHERE id IN requested",
	"snapshotAuthor": `SELECT id FROM authors WHERE id IN requested
    UNION SELECT id FROM snapshot_baseline WHERE kind='author' AND id IN requested`,
	"undo": "SELECT DISTINCT token FROM deleted_posts WHERE token IN requested",
}

// Builtin platforms have the same ID everywhere and use the first member.
// Owners uses one indexed lookup per member for the entire selection. Reject
// ambiguous restored copies before the caller submits any task or writes.
func (c Collection) Owners(ctx context.Context, kind string, ids []string) (map[string]int, error) {
	query, ok := objectQueries[kind]
	if !ok {
		return nil, invalid("kind")
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	owners := make(map[string]int, len(ids))
	for i, s := range c {
		err := s.Read(ctx, func(tx *sql.Tx) error {
			args := []any{string(raw)}
			if kind == "platform" {
				args = append(args, i == 0)
			}
			rows, err := tx.QueryContext(ctx, "WITH requested(id) AS (SELECT value FROM json_each(?1)) "+query, args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					return err
				}
				if _, exists := owners[id]; exists {
					return ErrConflict
				}
				owners[id] = i
			}
			return rows.Err()
		})
		if err != nil {
			return nil, err
		}
	}
	for _, id := range ids {
		if _, ok := owners[id]; !ok {
			return nil, ErrNotFound
		}
	}
	return owners, nil
}

// Keep input order within each database, and retain the primary-first order
// of the collection for submitting independent jobs.
func (c Collection) Partition(ctx context.Context, kind, field string, ids []string) ([][]string, error) {
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			return nil, invalid(field)
		}
		seen[id] = true
	}
	if len(ids) == 0 {
		return make([][]string, len(c)), nil
	}
	if len(c) == 1 {
		return [][]string{ids}, nil
	}
	owners, err := c.Owners(ctx, kind, ids)
	if err != nil {
		return nil, err
	}
	groups := make([][]string, len(c))
	for _, id := range ids {
		i := owners[id]
		groups[i] = append(groups[i], id)
	}
	return groups, nil
}

// SameAuthors names authors that two libraries have in common. Loading a
// snapshot of one library into another gives them the same IDs, and then no
// request could tell the two apart.
type SameAuthors struct {
	DatabaseID string   `json:"databaseId"`
	Names      []string `json:"names"` // the first few
	Count      int      `json:"count"`
}

func (e *SameAuthors) Error() string {
	return fmt.Sprintf("%d authors are in library %s as well", e.Count, e.DatabaseID)
}

func (s *Service) AuthorIDs(ctx context.Context) (ids []string, err error) {
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, "SELECT json_group_array(id) FROM authors").Scan(&raw); err != nil {
			return err
		}
		return json.Unmarshal(raw, &ids)
	})
	return ids, err
}

// Apart fails with SameAuthors if an author of another library is in this one.
func (s *Service) Apart(ctx context.Context, ids []string) error {
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	same := &SameAuthors{DatabaseID: s.db.ID}
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT name FROM authors WHERE id IN (SELECT value FROM json_each(?)) ORDER BY coalesce(position,pk)", string(raw))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			same.Count++
			if len(same.Names) < 3 {
				same.Names = append(same.Names, name)
			}
		}
		return rows.Err()
	})
	if err == nil && same.Count > 0 {
		return same
	}
	return err
}
