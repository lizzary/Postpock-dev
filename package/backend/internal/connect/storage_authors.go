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
	"postpock/internal/store"
)

var ErrInvalidIDs = errors.New("select authors from this account's list")

// RosterID returns a candidate for a manual author, never a permanent binding.
// Check the active primary login in the same read as its roster, even if the
// author belongs to an attached library. Ambiguous handles give no evidence.
func (b *Batch) RosterID(ctx context.Context, handle string) (string, error) {
	ctx, cancel := b.Context(ctx)
	defer cancel()
	if err := context.Cause(b.life); err != nil {
		return "", err
	}
	release, err := b.site.gate.EnterTask(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	var id string
	err = b.site.db.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT CASE WHEN count(a.remote_id)=1 THEN min(a.remote_id) ELSE '' END
			FROM connections c JOIN platforms p ON p.pk=c.platform_id
			LEFT JOIN account_authors a ON a.platform_id=c.platform_id AND a.handle=? COLLATE NOCASE
			WHERE p.id=? AND c.revision=? AND c.invalid=0 GROUP BY c.platform_id`,
			handle, b.site.info.ID, b.revision).Scan(&id)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrConflict
	}
	if err != nil {
		return "", err
	}
	return (connector.Author{ID: id}).StableID(), nil
}

type ListedAuthor struct {
	connector.Author
	InLibrary bool    `json:"inLibrary"`
	AuthorID  *string `json:"authorId"`
	// Every open library that has this author. Only told while several are open.
	DatabaseIDs []string `json:"databaseIds,omitempty"`
}

// AuthorsIn always reads the primary account's roster. InLibrary and AuthorID
// are relative to the library selected as the destination, DatabaseIDs covers
// all of open.
func (s *Service) AuthorsIn(ctx context.Context, platform string, target *store.DB, open ...*store.DB) ([]ListedAuthor, error) {
	var list []ListedAuthor
	var err error
	if target == nil || target == s.db.db {
		list, err = s.Authors(ctx, platform)
	} else if list, err = s.roster(ctx, platform, nil); err == nil {
		err = target.Read(ctx, func(tx *sql.Tx) error { return markMembers(ctx, tx, platform, list) })
	}
	if err != nil {
		return nil, err
	}
	for _, db := range open {
		var ids []string
		err := db.Read(ctx, func(tx *sql.Tx) (err error) {
			ids, err = members(ctx, tx, platform, list)
			return err
		})
		if err != nil {
			return nil, err
		}
		for i, id := range ids {
			if id != "" {
				list[i].DatabaseIDs = append(list[i].DatabaseIDs, db.ID)
			}
		}
	}
	return list, nil
}

// AddTo takes a snapshot of the primary roster before the destination's
// write transaction. The destination's own account is never consulted.
func (s *Service) AddTo(ctx context.Context, platform string, ids []string, target *store.DB, bus *events.Bus) ([]string, error) {
	if target == nil || target == s.db.db {
		return s.Add(ctx, platform, ids)
	}
	if len(ids) == 0 {
		return nil, ErrInvalidIDs
	}
	list, err := s.roster(ctx, platform, ids)
	if err != nil {
		return nil, err
	}
	return newStorage(target, bus).addSelected(ctx, platform, ids, list)
}

func (s *Service) roster(ctx context.Context, platform string, ids []string) (list []ListedAuthor, err error) {
	if s.sites[platform] == nil {
		return nil, ErrPlatform
	}
	err = s.db.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		list, err = accountAuthors(ctx, tx, platform, ids)
		return err
	})
	return list, err
}

func (s *storage) authors(ctx context.Context, platform string) ([]ListedAuthor, error) {
	var list []ListedAuthor
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		list, err = accountAuthors(ctx, tx, platform, nil)
		if err != nil {
			return err
		}
		return markMembers(ctx, tx, platform, list)
	})
	return list, err
}

func accountAuthors(ctx context.Context, tx *sql.Tx, platform string, ids []string) ([]ListedAuthor, error) {
	var pk int64
	err := tx.QueryRowContext(ctx, `SELECT platform_id FROM connections c
        JOIN platforms p ON p.pk=c.platform_id WHERE p.id=?`, platform).Scan(&pk)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotConnected
	}
	if err != nil {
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
	rows, err := tx.QueryContext(ctx, query+" ORDER BY rowid", args...)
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
		list = append(list, a)
	}
	return list, rows.Err()
}

func markMembers(ctx context.Context, tx *sql.Tx, platform string, list []ListedAuthor) error {
	ids, err := members(ctx, tx, platform, list)
	if err != nil {
		return err
	}
	for i, id := range ids {
		if id != "" {
			list[i].AuthorID, list[i].InLibrary = &id, true
		}
	}
	return nil
}

// members finds the local ID of each listed author, "" for those who are not
// there. A manual author may only have a handle. Once a stable ID is known on
// both sides, a recycled handle must never identify the old account.
func members(ctx context.Context, tx *sql.Tx, platform string, list []ListedAuthor) ([]string, error) {
	byID, byHandle, manual := map[string]string{}, map[string]string{}, map[string]string{}
	rows, err := tx.QueryContext(ctx, `SELECT id,lower(handle),coalesce(remote_id,'') FROM authors
    WHERE platform_id=(SELECT pk FROM platforms WHERE id=?) ORDER BY pk`, platform)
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
	ids := make([]string, len(list))
	for i, a := range list {
		key := strings.ToLower(a.Handle)
		ids[i] = byID[a.ID]
		if a.StableID() == "" {
			ids[i] = byHandle[key]
		} else if ids[i] == "" {
			ids[i] = manual[key]
		}
	}
	return ids, nil
}

func (s *storage) add(ctx context.Context, platform string, ids []string) ([]string, error) {
	return s.addSelected(ctx, platform, ids, nil)
}

func (s *storage) addSelected(ctx context.Context, platform string, ids []string, list []ListedAuthor) ([]string, error) {
	if len(ids) == 0 {
		return nil, ErrInvalidIDs
	}
	var local, added []string
	granted, err := s.db.WriteAuthors(ctx, &added, "", func(tx *sql.Tx) error {
		// Same-library calls read the roster and check membership atomically.
		if list == nil {
			var err error
			list, err = accountAuthors(ctx, tx, platform, ids)
			if err != nil {
				return err
			}
		}
		if err := markMembers(ctx, tx, platform, list); err != nil {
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
		return nil
	})
	if err != nil && !errors.Is(err, store.ErrAuthorGrant) {
		return nil, err
	}
	if len(added) != 0 {
		s.bus.Publish(events.Change{Topic: events.Library, AuthorIDs: added})
		if granted {
			s.bus.Publish(events.Change{Topic: events.MCPKeys, AuthorIDs: added})
		}
		s.bus.Publish(events.Change{Topic: events.Stats, AuthorIDs: added})
	}
	return local, err
}
