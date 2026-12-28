package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// MediaFileSQL is shared by the browser, detail reads and note writes.
// A playable attachment is included, a standalone cover or a card image isn't.
const MediaFileSQL = `f.post_id IS NOT NULL AND f.role IN ('image','video','audio','attachment')
    AND f.kind IN ('image','video','audio')`

type MediaItem struct {
	File
	URL          string  `json:"url"`
	ThumbnailURL *string `json:"thumbnailUrl"`
	IndexStatus  string  `json:"indexStatus"`
	IndexModel   string  `json:"-"`
	Notes        []Note  `json:"notes"`
	Post         struct {
		ID          string    `json:"id"`
		Title       string    `json:"title"`
		PublishedAt time.Time `json:"publishedAt"`
		ArchivedAt  time.Time `json:"archivedAt"`
	} `json:"post"`
	Author   MediaOwner `json:"author"`
	Platform MediaOwner `json:"platform"`
}

type MediaOwner struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Service) MediaItems(ctx context.Context, ids []string) ([]MediaItem, error) {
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
	items := make([]MediaItem, 0, len(ids))
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT "+fileColumns+`,
            p.id,p.title,p.published_at,p.archived_at,a.id,a.name,l.id,l.name,coalesce(e.status,'none'),coalesce(e.model,''),
            (SELECT json_group_array(json(data) ORDER BY position) FROM notes WHERE file_id=f.pk)
            FROM json_each(?) list JOIN files f ON f.id=list.value
            JOIN posts p ON p.pk=f.post_id JOIN authors a ON a.pk=p.author_id
            JOIN platforms l ON l.pk=a.platform_id LEFT JOIN file_texts t ON t.file_id=f.pk
            LEFT JOIN index_entries e ON e.file_id=f.pk
            WHERE `+MediaFileSQL+" ORDER BY list.key", string(data))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item MediaItem
			var published, archived int64
			var notes []byte
			if err := rows.Scan(append(item.columns(), &item.Post.ID, &item.Post.Title, &published, &archived,
				&item.Author.ID, &item.Author.Name, &item.Platform.ID, &item.Platform.Name, &item.IndexStatus, &item.IndexModel, &notes)...); err != nil {
				return err
			}
			if err := json.Unmarshal(notes, &item.Notes); err != nil {
				return err
			}
			item.Post.PublishedAt = time.UnixMilli(published)
			item.Post.ArchivedAt = time.UnixMilli(archived)
			item.URL = "/media/" + item.ID
			if item.Kind != "audio" {
				item.ThumbnailURL = new(item.URL + "/medium")
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}
