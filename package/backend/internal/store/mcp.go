package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// An attached library must stay independently usable. Its persistent trigger
// grants new authors to its own keys. Suppress it just for this transaction,
// without changing its schema or leaving a marker on a removable disk.
func (db *DB) authorChanges(ctx context.Context, tx *sql.Tx, fn func(*sql.Tx) error) error {
	if db.Primary.Load() == nil {
		return fn(tx)
	}
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TRIGGER skip_local_grant BEFORE INSERT ON main.mcp_key_authors
     BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DROP TRIGGER temp.skip_local_grant")
	return err
}

// ErrAuthorGrant means the local transaction committed. Callers must
// retain the installed media even though the primary rejected the grant.
var ErrAuthorGrant = errors.New("author saved but primary MCP grants failed")

// WriteAuthors is only called for real additions, never on mount. After the
// local commit, a primary failure leaves the author saved and inaccessible
// to MCP. Never grant access based on an author's age or a later rescan.
func (db *DB) WriteAuthors(ctx context.Context, added *[]string, keyID string, fn func(*sql.Tx) error) (bool, error) {
	if added == nil {
		return false, db.Write(ctx, fn)
	}
	primary := db.Primary.Load()
	var granted bool
	err := db.Write(ctx, func(tx *sql.Tx) error {
		if err := db.authorChanges(ctx, tx, fn); err != nil {
			return err
		}
		if len(*added) == 0 || primary != nil {
			return nil
		}
		if keyID != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO mcp_key_authors(key_id,author_id)
       VALUES((SELECT pk FROM mcp_keys WHERE id=?),(SELECT pk FROM authors WHERE id=?))
       ON CONFLICT DO NOTHING`, keyID, (*added)[0]); err != nil {
				return err
			}
			granted = true
			return nil
		}
		return tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM mcp_keys WHERE all_authors=1)").Scan(&granted)
	})
	if err != nil || primary == nil || len(*added) == 0 {
		return granted, err
	}
	ids, err := json.Marshal(*added)
	if err != nil {
		return false, errors.Join(ErrAuthorGrant, err)
	}
	ctx = context.WithoutCancel(ctx)
	err = primary.Write(ctx, func(tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO library_refs(kind,scope,database_id,object_id)
    SELECT 'mcp',k.id,?,j.value FROM mcp_keys k CROSS JOIN json_each(?) j WHERE k.all_authors=1 OR k.id=?`, db.ID, string(ids), keyID)
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		granted = n > 0
		return err
	})
	if err != nil {
		return false, errors.Join(ErrAuthorGrant, err)
	}
	return granted, nil
}

// CheckMCP repeats the authorization check at execution time. The attached
// database's local keys never authorize work for another primary.
func (db *DB) CheckMCP(ctx context.Context, tx *sql.Tx, keyID string, authors []string, permissions ...string) error {
	ids, err := json.Marshal(authors)
	if err != nil {
		return err
	}
	rights, err := json.Marshal(permissions)
	if err != nil {
		return err
	}
	check := func(auth *sql.Tx, grants string, args ...any) error {
		var ok bool
		err := auth.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mcp_keys k WHERE k.id=?
      AND NOT EXISTS(SELECT value FROM json_each(?) EXCEPT SELECT value FROM json_each(k.permissions))
      AND (? = (`+grants+`)))`, append([]any{keyID, string(rights), len(authors)}, args...)...).Scan(&ok)
		if err == nil && !ok {
			return sql.ErrNoRows
		}
		return err
	}
	if primary := db.Primary.Load(); primary != nil {
		return primary.Read(ctx, func(primaryTx *sql.Tx) error {
			return check(primaryTx, `SELECT count(*) FROM library_refs WHERE kind='mcp' AND scope=k.id AND database_id=?
      AND object_id IN (SELECT value FROM json_each(?))`, db.ID, string(ids))
		})
	}
	return check(tx, `SELECT count(*) FROM mcp_key_authors m JOIN authors a ON a.pk=m.author_id
   WHERE m.key_id=k.pk AND a.id IN (SELECT value FROM json_each(?))`, string(ids))
}
