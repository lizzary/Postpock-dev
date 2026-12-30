package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"postpock/internal/events"
)

// Author-specific pages are always read and written through their own
// Service. These are the only pages with a joint layout or selection.
func (c Collection) viewOwner(ctx context.Context, scope string) (*Service, error) {
	switch scope {
	case "home", "favorites", "media", "export:home":
		return c[0], nil
	}
	id, ok := strings.CutPrefix(scope, "media:platform:")
	if !ok || id == "" {
		return nil, invalid("scope")
	}
	for _, s := range c {
		err := s.db.Read(ctx, func(tx *sql.Tx) error { return checkScope(ctx, tx, scope) })
		if !errors.Is(err, ErrNotFound) {
			return s, err
		}
	}
	return nil, ErrNotFound
}

// Keep an empty array in the layout so [] survives removing the last
// reference. Store each foreign ID and its original position separately.
type viewRef struct {
	field, db, id string
	position      int
}

// In addition to author references, the last export may remember individual
// posts. Restrict every lookup to the referenced IDs, even on very large drives.
var viewTables = map[string]string{
	"authorIds": "authors", "authorOrder": "authors", "postIds": "posts", "fileIds": "files",
	"platformIds": "platforms", "platformOrder": "platforms", "favoriteOrder": "favorites",
}

func (c Collection) viewOwners(ctx context.Context, field string, ids []string) (map[string]string, error) {
	table, ok := viewTables[field]
	if !ok {
		return nil, invalid("scope")
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	owners := map[string]string{}
	if len(ids) == 0 {
		return owners, nil
	}
	for _, s := range c {
		err := s.db.Read(ctx, func(tx *sql.Tx) error {
			query := "SELECT id FROM " + table + " WHERE id IN (SELECT value FROM json_each(?))"
			if table == "favorites" {
				query += " AND removed_at IS NULL"
			}
			rows, err := tx.QueryContext(ctx, query, string(data))
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					return err
				}
				if _, found := owners[id]; !found {
					owners[id] = s.DatabaseID()
				} else if table != "platforms" {
					// Builtins are shared. Other duplicate IDs are ambiguous.
					owners[id] = ""
				}
			}
			return rows.Err()
		})
		if err != nil {
			return nil, err
		}
	}
	return owners, nil
}

func (c Collection) SaveView(ctx context.Context, scope string, value json.RawMessage) error {
	if len(c) == 1 {
		return c[0].SaveView(ctx, scope, value)
	}
	owner, err := c.viewOwner(ctx, scope)
	if err != nil {
		return err
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(value, &obj) != nil || obj == nil {
		return invalid("value")
	}
	var refs []viewRef
	for field := range viewTables {
		raw, ok := obj[field]
		if !ok {
			continue
		}
		var ids []string
		if string(raw) == "null" && field != "authorIds" && field != "authorOrder" {
			continue
		}
		if json.Unmarshal(raw, &ids) != nil || ids == nil {
			return invalid(field)
		}
		owners, err := c.viewOwners(ctx, field, ids)
		if err != nil {
			return err
		}
		seen := make(map[string]bool, len(ids))
		for pos, id := range ids {
			if seen[id] || owners[id] == "" {
				return invalid(field)
			}
			seen[id] = true
			refs = append(refs, viewRef{field, owners[id], id, pos})
		}
		obj[field] = json.RawMessage("[]")
	}
	layout, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	err = c[0].db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM library_refs WHERE scope=? AND (kind='view' OR kind GLOB 'view.*')`, scope); err != nil {
			return err
		}
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO library_refs(kind,scope,database_id,object_id,value,position) VALUES(?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		if _, err := stmt.ExecContext(ctx, "view", scope, owner.DatabaseID(), "", string(layout), 0); err != nil {
			return err
		}
		for _, r := range refs {
			if _, err := stmt.ExecContext(ctx, "view."+r.field, scope, r.db, r.id, "", r.position); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		c[0].bus.Publish(events.Change{Topic: events.Settings})
	}
	return err
}

func (c Collection) View(ctx context.Context, scope string) (json.RawMessage, error) {
	if len(c) == 1 {
		return c[0].View(ctx, scope)
	}
	owner, err := c.viewOwner(ctx, scope)
	if err != nil {
		return nil, err
	}
	var layout json.RawMessage
	refs := map[string][]viewRef{}
	err = c[0].db.Read(ctx, func(tx *sql.Tx) error {
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT value FROM library_refs WHERE kind='view' AND scope=? AND database_id=? AND object_id=''`, scope, owner.DatabaseID()).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			// Start from the primary's single-library defaults, never from a
			// secondary's old configuration.
			if owner == c[0] {
				layout, err = view(ctx, tx, scope)
				return err
			}
			return nil
		}
		if err != nil {
			return err
		}
		layout = raw
		rows, err := tx.QueryContext(ctx, `SELECT substr(kind,6),database_id,object_id FROM library_refs
			WHERE kind GLOB 'view.*' AND scope=? ORDER BY position`, scope)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r viewRef
			if err := rows.Scan(&r.field, &r.db, &r.id); err != nil {
				return err
			}
			if _, ok := viewTables[r.field]; ok {
				refs[r.field] = append(refs[r.field], r)
			}
		}
		return rows.Err()
	})
	if err != nil || len(refs) == 0 {
		return layout, err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(layout, &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, invalid("value")
	}
	for field, rows := range refs {
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.id
		}
		owners, err := c.viewOwners(ctx, field, ids)
		if err != nil {
			return nil, err
		}
		ids = ids[:0]
		for _, r := range rows {
			if owners[r.id] == r.db && r.db != "" {
				ids = append(ids, r.id)
			}
		}
		obj[field], err = json.Marshal(ids)
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(obj)
}
