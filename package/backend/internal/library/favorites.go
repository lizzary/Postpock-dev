package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"postpock/internal/events"
)

const favoriteUndo = 10 * time.Minute

func favoriteFile(role string) bool {
	switch role {
	case "attachment", "image", "video", "audio":
		return true
	default:
		return false
	}
}

// A body image can remain in files after it stops being a standalone
// item. Keep a previously starred post's date when merging its cover.
func changeFavoriteRole(ctx context.Context, tx *sql.Tx, f File, post string) error {
	if f.Role == "cover" {
		_, err := tx.ExecContext(ctx, `INSERT INTO favorites(id,post_id,added_at,batch_order,position)
			SELECT ?,post_id,added_at,batch_order,position FROM favorites WHERE id=? AND removed_at IS NULL
			ON CONFLICT(id) DO UPDATE SET added_at=excluded.added_at,batch_order=excluded.batch_order,
			position=excluded.position,removed_at=NULL WHERE removed_at IS NOT NULL`, post, f.ID)
		if err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM favorites WHERE id=?", f.ID)
	return err
}

type FavoriteChange struct {
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
}

type FavoriteList struct {
	IDs  []string        `json:"ids"`
	View json.RawMessage `json:"view"`
}

type Favorite struct {
	ID         string      `json:"id"`
	DatabaseID string      `json:"databaseId,omitempty"`
	AddedAt    time.Time   `json:"addedAt"`
	Post       PostSummary `json:"post"`
	Author     MediaOwner  `json:"author"`
	Platform   MediaOwner  `json:"platform"`
	File       *File       `json:"file,omitempty"`
	Notes      []Note      `json:"notes,omitempty"`
	FileCount  int         `json:"fileCount"`
	Bytes      int64       `json:"bytes"`
}

func (s *Service) ChangeFavorites(ctx context.Context, in FavoriteChange) error {
	return s.changeFavorites(ctx, in, s.now().UnixMilli(), nil)
}

func (s *Service) changeFavorites(ctx context.Context, in FavoriteChange, now int64, positions []int) error {
	n := len(in.Add) + len(in.Remove)
	if n == 0 || n > 500 {
		return invalid("ids")
	}
	var changed bool
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		lookup, err := tx.PrepareContext(ctx, favoriteLookup)
		if err != nil {
			return err
		}
		defer lookup.Close()
		seen := make(map[string]bool, n)
		for i, given := range slices.Concat(in.Add, in.Remove) {
			if given == "" {
				return invalid("ids")
			}
			var id string
			var post int64
			var file *int64
			err := lookup.QueryRowContext(ctx, given).Scan(&id, &post, &file)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			add := i < len(in.Add)
			if before, ok := seen[id]; ok {
				if before != add {
					return invalid("ids")
				}
				continue
			}
			seen[id] = add
			var result sql.Result
			if add {
				order := i
				if positions != nil {
					order = positions[i]
				}
				// An expired tombstone is a new addition, even if the periodic
				// cleanup has not run yet. Repeated additions never move an item.
				result, err = tx.ExecContext(ctx, `INSERT INTO favorites(id,post_id,file_id,added_at,batch_order)
					VALUES(?1,?2,?3,?4,?5) ON CONFLICT(id) DO UPDATE SET
					added_at=iif(removed_at>?6,added_at,excluded.added_at),
					batch_order=iif(removed_at>?6,batch_order,excluded.batch_order),
					position=iif(removed_at>?6,position,NULL),removed_at=NULL
					WHERE removed_at IS NOT NULL`, id, post, file, now, order, now-favoriteUndo.Milliseconds())
			} else {
				result, err = tx.ExecContext(ctx, "UPDATE favorites SET removed_at=? WHERE id=? AND removed_at IS NULL", now, id)
			}
			if err != nil {
				return err
			}
			count, err := result.RowsAffected()
			if err != nil {
				return err
			}
			changed = changed || count != 0
		}
		return nil
	})
	if err == nil && changed {
		s.bus.Publish(events.Change{Topic: events.Favorites})
	}
	return err
}

func (s *Service) OrderFavorites(ctx context.Context, ids []string) error {
	if ids == nil {
		return invalid("ids")
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM favorites WHERE removed_at IS NULL").Scan(&count); err != nil {
			return err
		}
		if count != len(ids) {
			return ErrConflict
		}
		result, err := tx.ExecContext(ctx, `UPDATE favorites SET position=list.key FROM json_each(?) list
			WHERE favorites.id=list.value AND favorites.removed_at IS NULL`, string(data))
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != int64(count) {
			return invalid("ids")
		}
		return nil
	})
	if err == nil {
		s.bus.Publish(events.Change{Topic: events.Favorites})
	}
	return err
}

func (s *Service) Favorites(ctx context.Context, sort, kind string) (FavoriteList, error) {
	const newest = "v.added_at DESC,v.batch_order,v.id"
	order := map[string]string{
		"": newest, "added-desc": newest, "added-asc": "v.added_at,v.batch_order,v.id",
		"custom": "v.position NULLS LAST," + newest, "published-desc": "p.published_at DESC," + newest,
		"author": "a.name COLLATE NOCASE,p.published_at DESC," + newest,
		"name":   "iif(f.kind='attachment',f.name,p.title_key) COLLATE NOCASE," + newest,
	}[sort]
	if order == "" {
		return FavoriteList{}, invalid("sort")
	}
	query := "SELECT v.id FROM favorites v "
	if kind != "" || sort == "name" || sort == "author" || sort == "published-desc" {
		query += "JOIN posts p ON p.pk=v.post_id JOIN authors a ON a.pk=p.author_id LEFT JOIN files f ON f.pk=v.file_id "
	}
	query += "WHERE v.removed_at IS NULL "
	var args []any
	switch kind {
	case "":
	case "post":
		query += "AND v.file_id IS NULL "
	case "image", "video", "audio", "attachment":
		query += "AND f.kind=? "
		args = append(args, kind)
	default:
		return FavoriteList{}, invalid("kind")
	}
	result := FavoriteList{IDs: []string{}}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		result.View, err = view(ctx, tx, "favorites")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, query+"ORDER BY "+order, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			result.IDs = append(result.IDs, id)
		}
		return rows.Err()
	})
	return result, err
}

func (s *Service) FavoriteItems(ctx context.Context, ids []string) ([]Favorite, error) {
	if len(ids) == 0 || len(ids) > 500 {
		return nil, invalid("ids")
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			return nil, invalid("ids")
		}
		seen[id] = true
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	items := make([]Favorite, 0, len(ids))
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT `+summaryColumns+`,v.id,v.added_at,a.name,l.id,l.name,v.file_id,
			iif(v.file_id IS NULL,(SELECT count(*) FROM files f WHERE f.post_id=p.pk AND `+ArticleFileSQL+`),1),
			iif(v.file_id IS NULL,(SELECT coalesce(sum(size),0) FROM files f WHERE f.post_id=p.pk AND `+ArticleFileSQL+`),f.size)
			FROM json_each(?) list JOIN favorites v ON v.id=list.value
			JOIN posts p ON p.pk=v.post_id JOIN authors a ON a.pk=p.author_id
			JOIN platforms l ON l.pk=a.platform_id LEFT JOIN files f ON f.pk=v.file_id
			WHERE v.removed_at IS NULL ORDER BY list.key`, string(data))
		if err != nil {
			return err
		}
		defer rows.Close()
		detail, err := tx.PrepareContext(ctx, "SELECT "+fileColumns+`,
			(SELECT json_group_array(json(data) ORDER BY position) FROM notes WHERE file_id=f.pk)
			FROM files f LEFT JOIN file_texts t ON t.file_id=f.pk WHERE f.pk=?`)
		if err != nil {
			return err
		}
		defer detail.Close()
		for rows.Next() {
			var item Favorite
			var added int64
			var file *int64
			if err := item.Post.scan(rows, &item.ID, &added, &item.Author.Name, &item.Platform.ID, &item.Platform.Name, &file, &item.FileCount, &item.Bytes); err != nil {
				return err
			}
			item.Author.ID = item.Post.AuthorID
			item.AddedAt = time.UnixMilli(added)
			if file != nil {
				item.File = new(File)
				var notes []byte
				if err := detail.QueryRowContext(ctx, *file).Scan(append(item.File.columns(), &notes)...); err != nil {
					return err
				}
				if err := json.Unmarshal(notes, &item.Notes); err != nil {
					return err
				}
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}
