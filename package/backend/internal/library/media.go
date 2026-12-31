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
	URL           string  `json:"url"`
	ThumbnailURL  *string `json:"thumbnailUrl"`
	IndexStatus   string  `json:"indexStatus"`
	IndexModel    string  `json:"-"`
	Notes         []Note  `json:"notes"`
	NotesIndex    string  `json:"notesIndex,omitempty"`
	NotesModel    string  `json:"-"`
	NoteRevision  int64   `json:"-"`
	NotesRevision int64   `json:"-"`
	ImageRevision int64   `json:"-"`
	Post          struct {
		ID          string    `json:"id"`
		Title       string    `json:"title"`
		PublishedAt time.Time `json:"publishedAt"`
		ArchivedAt  time.Time `json:"archivedAt"`
	} `json:"post"`
	Author     MediaOwner `json:"author"`
	Platform   MediaOwner `json:"platform"`
	DatabaseID string     `json:"databaseId,omitempty"`
}

type MediaOwner struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (m *PlatformMap) PresentMedia(platform *MediaOwner) {
	id := m.DisplayID(platform.ID)
	for _, p := range m.Platforms {
		if p.ID == id {
			platform.ID, platform.Name = p.ID, p.Name
			return
		}
	}
}

// Fetch one batch per database and restore request order. Deleted media
// stays absent. A file ID present in two restored copies requires a source.
func (c Collection) MediaItems(ctx context.Context, ids []string) ([]MediaItem, error) {
	if len(c) == 1 {
		return c[0].MediaItems(ctx, ids)
	}
	platforms, err := c.VisiblePlatforms(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]MediaItem)
	for _, lib := range c {
		items, err := lib.MediaItems(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if _, ok := byID[item.ID]; ok {
				return nil, ErrConflict
			}
			item.DatabaseID = lib.DatabaseID()
			platforms.PresentMedia(&item.Platform)
			byID[item.ID] = item
		}
	}
	items := make([]MediaItem, 0, len(byID))
	for _, id := range ids {
		if item, ok := byID[id]; ok {
			items = append(items, item)
		}
	}
	return items, nil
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
            (SELECT json_group_array(json(data) ORDER BY position) FROM notes WHERE file_id=f.pk),
            coalesce(n.status,'none'),coalesce(n.model,''),f.note_revision,coalesce(n.text_revision,0),coalesce(e.text_revision,0)
            FROM json_each(?) list JOIN files f ON f.id=list.value
            JOIN posts p ON p.pk=f.post_id JOIN authors a ON a.pk=p.author_id
            JOIN platforms l ON l.pk=a.platform_id LEFT JOIN file_texts t ON t.file_id=f.pk
            LEFT JOIN index_entries e ON e.file_id=f.pk AND e.kind='image'
            LEFT JOIN index_entries n ON n.file_id=f.pk AND n.kind='text'
            WHERE `+MediaFileSQL+" ORDER BY list.key", string(data))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item MediaItem
			var published, archived int64
			var notes []byte
			var textStatus string
			if err := rows.Scan(append(item.columns(), &item.Post.ID, &item.Post.Title, &published, &archived,
				&item.Author.ID, &item.Author.Name, &item.Platform.ID, &item.Platform.Name, &item.IndexStatus, &item.IndexModel,
				&notes, &textStatus, &item.NotesModel, &item.NoteRevision, &item.NotesRevision, &item.ImageRevision)...); err != nil {
				return err
			}
			if err := json.Unmarshal(notes, &item.Notes); err != nil {
				return err
			}
			for _, note := range item.Notes {
				if note.Title != "" || note.Text != "" {
					item.NotesIndex = textStatus
					if textStatus == "indexed" && item.NotesRevision != item.NoteRevision {
						item.NotesIndex = "stale"
					}
					break
				}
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

// FrameThumbnail reads only a committed note frame. A missing preview never
// starts a decoder on the HTTP request path.
func (s *Service) FrameThumbnail(ctx context.Context, id string, atMS int64) ([]byte, error) {
	var data []byte
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT i.thumbnail FROM image_sources i JOIN files f ON f.pk=i.file_id
		WHERE f.id=? AND f.kind='video' AND i.at_ms=? AND i.at_ms>=0`, id, atMS).Scan(&data)
	})
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return data, err
}
