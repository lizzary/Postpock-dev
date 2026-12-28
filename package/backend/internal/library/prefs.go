package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"postpock/internal/events"
)

func checkScope(ctx context.Context, tx *sql.Tx, scope string) error {
	switch scope {
	case "home", "media", "favorites", "export:home":
		return nil
	}
	kind, id, ok := strings.Cut(scope, ":")
	if !ok {
		return invalid("scope")
	}
	if kind == "media" || kind == "export" {
		sub, rest, ok := strings.Cut(id, ":")
		if !ok || kind == "export" && sub != "author" {
			return invalid("scope")
		}
		kind, id = sub, rest
	} else if kind != "author" {
		return invalid("scope")
	}
	if id == "" {
		return invalid("scope")
	}
	query := "SELECT 1 FROM authors WHERE id=?"
	if kind == "platform" {
		query = "SELECT 1 FROM platforms WHERE id=?"
	} else if kind != "author" {
		return invalid("scope")
	}
	var exists int
	err := tx.QueryRowContext(ctx, query, id).Scan(&exists)
	if err == sql.ErrNoRows {
		return ErrNotFound
	}
	return err
}

func view(ctx context.Context, tx *sql.Tx, scope string) (json.RawMessage, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT value FROM view_prefs WHERE scope=?", scope).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return raw, err
}

func (s *Service) View(ctx context.Context, scope string) (json.RawMessage, error) {
	var value json.RawMessage
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		if err := checkScope(ctx, tx, scope); err != nil {
			return err
		}
		var err error
		value, err = view(ctx, tx, scope)
		return err
	})
	return value, err
}

var authorLists = [...]string{"authorIds", "authorOrder"}

// Display options are owned by the page. Only references into the catalog
// require validation or cleanup when authors disappear.
func (s *Service) SaveView(ctx context.Context, scope string, value json.RawMessage) error {
	var obj map[string]json.RawMessage
	if json.Unmarshal(value, &obj) != nil || obj == nil {
		return invalid("value")
	}
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := checkScope(ctx, tx, scope); err != nil {
			return err
		}
		for _, key := range authorLists {
			raw, ok := obj[key]
			if !ok {
				continue
			}
			var ids []string
			if json.Unmarshal(raw, &ids) != nil || ids == nil {
				return invalid(key)
			}
			var n int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM authors WHERE id IN (SELECT value FROM json_each(?))", string(raw)).Scan(&n); err != nil {
				return err
			}
			if n != len(ids) {
				return invalid(key)
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO view_prefs(scope,value) VALUES(?,?)
            ON CONFLICT(scope) DO UPDATE SET value=excluded.value`, scope, string(value))
		return err
	})
	if err == nil {
		s.bus.Publish(events.Change{Topic: events.Snapshots})
	}
	return err
}

func removeAuthorPrefs(ctx context.Context, tx *sql.Tx, ids []string) error {
	if len(ids) == 0 {
		return nil
	}

	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	removed := string(data)
	if _, err := tx.ExecContext(ctx, `WITH removed(id) AS (SELECT value FROM json_each(?))
        DELETE FROM view_prefs WHERE scope IN (
            SELECT 'author:'||id FROM removed
            UNION ALL SELECT 'media:author:'||id FROM removed
            UNION ALL SELECT 'export:author:'||id FROM removed
        )`, removed); err != nil {
		return err
	}
	for _, key := range authorLists {
		_, err := tx.ExecContext(ctx, `WITH removed(id) AS (SELECT value FROM json_each(?1))
            UPDATE view_prefs AS v SET value=json_set(v.value,?2,json((
                SELECT json_group_array(ref.value ORDER BY ref.key)
                FROM json_each(v.value,?2) ref WHERE ref.value NOT IN removed
            ))) WHERE EXISTS(
                SELECT 1 FROM json_each(v.value,?2) ref WHERE ref.value IN removed
            )`, removed, "$."+key)
		if err != nil {
			return err
		}
	}
	return nil
}
