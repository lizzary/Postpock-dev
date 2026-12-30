package access

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"postpock/internal/library"
	"postpock/internal/store"
)

// WithAttachments is a request-local view. No open database can escape the
// caller's lease, and only the primary key store is ever modified.
func (s Keys) WithAttachments(attached []*store.DB) *Keys {
	s.attached = attached
	return &s
}

func (k Key) AllowsIn(databaseID, authorID string) bool {
	if k.scopes == nil {
		return k.Allows(authorID)
	}
	_, ok := slices.BinarySearch(k.scopes[databaseID], authorID)
	return ok
}

// Filter returns a trusted query parameter, never supplied by MCP clients.
func (k Key) Filter(databaseID string) string {
	if k.scopes == nil {
		return k.ID
	}
	ids := k.scopes[databaseID]
	if len(ids) == 0 {
		return "[]"
	}
	raw, _ := json.Marshal(ids)
	return string(raw)
}

func matchingAuthors(ctx context.Context, db *store.DB, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	var found []string
	err = db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT id FROM authors WHERE id IN (SELECT value FROM json_each(?)) ORDER BY id", string(data))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			found = append(found, id)
		}
		return rows.Err()
	})
	return found, err
}

// Collect candidates in the same snapshot as the key. Reader leases
// must be released before looking up authors in another library.
func (s *Keys) readGrants(ctx context.Context, tx *sql.Tx, k *Key) error {
	if len(s.attached) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT database_id,object_id FROM library_refs WHERE kind='mcp' AND scope=?", k.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	k.scopes = map[string][]string{}
	for rows.Next() {
		var db, id string
		if err := rows.Scan(&db, &id); err != nil {
			return err
		}
		k.scopes[db] = append(k.scopes[db], id)
	}
	return rows.Err()
}

// Only grants from online libraries with a still-existing author count.
func (s *Keys) resolve(ctx context.Context, k *Key) error {
	if len(s.attached) == 0 {
		return nil
	}
	pending := k.scopes
	k.scopes = map[string][]string{s.db.ID: slices.Clone(k.AuthorIDs)}
	for _, db := range s.attached {
		ids, err := matchingAuthors(ctx, db, pending[db.ID])
		if err != nil {
			return err
		}
		k.scopes[db.ID] = ids
		k.AuthorIDs = append(k.AuthorIDs, ids...)
	}
	slices.Sort(k.AuthorIDs)
	k.AuthorIDs = slices.Compact(k.AuthorIDs)
	return nil
}

// A replacement also clears offline references. Ambiguous IDs must not
// silently expand the same grant into a second copy of an author.
func (s *Keys) replaceGrants(ctx context.Context, tx *sql.Tx, keyID string, ids []string) ([]string, error) {
	if _, err := tx.ExecContext(ctx, "DELETE FROM library_refs WHERE kind='mcp' AND scope=?", keyID); err != nil {
		return nil, err
	}
	if len(s.attached) == 0 || len(ids) == 0 {
		return ids, nil
	}
	owners := make(map[string]bool, len(ids))
	for _, db := range s.attached {
		found, err := matchingAuthors(ctx, db, ids)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			continue
		}
		for _, id := range found {
			if owners[id] {
				return nil, library.InvalidField("authorIds")
			}
			owners[id] = true
		}
		data, err := json.Marshal(found)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO library_refs(kind,scope,database_id,object_id)
      SELECT 'mcp',?,?,value FROM json_each(?)`, keyID, db.ID, string(data)); err != nil {
			return nil, err
		}
	}
	var local []string
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return nil, library.InvalidField("authorIds")
		}
		seen[id] = true
		if !owners[id] {
			local = append(local, id)
		}
	}
	var conflict bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM library_refs r JOIN authors a ON a.id=r.object_id
    WHERE r.kind='mcp' AND r.scope=?)`, keyID).Scan(&conflict); err != nil {
		return nil, err
	}
	if conflict {
		return nil, library.InvalidField("authorIds")
	}
	return local, nil
}
