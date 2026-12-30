package library

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Only public identifiers travel outside a library. The SQL integer primary
// keys, including FTS/vector rowids, always stay in their own database.
var objectQueries = map[string]string{
	"author":   "SELECT id FROM authors WHERE id IN requested",
	"post":     "SELECT id FROM posts WHERE id IN requested",
	"file":     "SELECT id FROM files WHERE id IN requested",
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
