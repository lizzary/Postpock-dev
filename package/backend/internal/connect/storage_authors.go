package connect

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/oklog/ulid/v2"

	"postpock/internal/connector"
	"postpock/internal/events"
)

var ErrInvalidIDs = errors.New("select authors from this account's list")

type ListedAuthor struct {
	connector.Author
	InLibrary bool    `json:"inLibrary"`
	AuthorID  *string `json:"authorId"`
}

func (s *storage) authors(ctx context.Context, platform string) ([]ListedAuthor, error) {
	var list []ListedAuthor
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		list, err = listedAuthors(ctx, tx, platform, nil)
		return err
	})
	return list, err
}

// Resolve membership in the same snapshot used for display or insertion.
// A manual author may only have a handle. Once a stable ID is known on both
// sides, a recycled handle must never identify the old account.
func listedAuthors(ctx context.Context, tx *sql.Tx, platform string, ids []string) ([]ListedAuthor, error) {
	var pk int64
	err := tx.QueryRowContext(ctx, `SELECT platform_id FROM connections c
        JOIN platforms p ON p.pk=c.platform_id WHERE p.id=?`, platform).Scan(&pk)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotConnected
	}
	if err != nil {
		return nil, err
	}
	byID, byHandle, manual := map[string]string{}, map[string]string{}, map[string]string{}
	rows, err := tx.QueryContext(ctx, "SELECT id,lower(handle),coalesce(remote_id,'') FROM authors WHERE platform_id=? ORDER BY pk", pk)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, handle, remote string
		if err := rows.Scan(&id, &handle, &remote); err != nil {
			return nil, err
		}
		byHandle[handle] = id
		if remote != "" {
			byID[remote] = id
		} else {
			manual[handle] = id
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	query := "SELECT remote_id,handle,name,profile FROM account_authors WHERE platform_id=?"
	args := []any{pk}
	if ids != nil {
		data, err := json.Marshal(ids)
		if err != nil {
			return nil, err
		}
		query += " AND remote_id IN (SELECT value FROM json_each(?))"
		args = append(args, string(data))
	}
	rows, err = tx.QueryContext(ctx, query+" ORDER BY rowid", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ListedAuthor{}
	for rows.Next() {
		var a ListedAuthor
		var profile []byte
		if err := rows.Scan(&a.ID, &a.Handle, &a.Name, &profile); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(profile, &a.Author); err != nil {
			return nil, err
		}
		key := strings.ToLower(a.Handle)
		id := byID[a.ID]
		if a.StableID() == "" {
			id = byHandle[key]
		} else if id == "" {
			id = manual[key]
		}
		if id != "" {
			a.AuthorID, a.InLibrary = &id, true
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

func (s *storage) add(ctx context.Context, platform string, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, ErrInvalidIDs
	}
	var local, added []string
	var granted bool
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		list, err := listedAuthors(ctx, tx, platform, ids)
		if err != nil {
			return err
		}
		selected := make(map[string]ListedAuthor, len(list))
		for _, a := range list {
			selected[a.ID] = a
		}
		insert, err := tx.PrepareContext(ctx, `INSERT INTO authors(id,platform_id,remote_id,handle,name)
            VALUES(?,(SELECT pk FROM platforms WHERE id=?),NULLIF(?,''),?,?)`)
		if err != nil {
			return err
		}
		defer insert.Close()
		for _, key := range ids {
			a, ok := selected[key]
			if !ok {
				return ErrInvalidIDs
			}
			delete(selected, key)
			if a.InLibrary {
				local = append(local, *a.AuthorID)
				continue
			}
			id := "author_" + ulid.Make().String()
			if _, err := insert.ExecContext(ctx, id, platform, a.StableID(), a.Handle, a.Name); err != nil {
				return err
			}
			local, added = append(local, id), append(added, id)
		}
		if len(added) > 0 {
			return tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM mcp_keys WHERE all_authors=1)").Scan(&granted)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(added) != 0 {
		s.bus.Publish(events.Change{Topic: events.Library, AuthorIDs: added})
		if granted {
			s.bus.Publish(events.Change{Topic: events.MCPKeys, AuthorIDs: added})
		}
		s.bus.Publish(events.Change{Topic: events.Stats, AuthorIDs: added})
	}
	return local, nil
}
