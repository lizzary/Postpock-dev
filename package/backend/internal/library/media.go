package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"
)

// MediaFileSQL is shared by the browser, detail reads and note writes.
// A playable attachment is included, a standalone cover or a card image isn't.
const MediaFileSQL = `f.post_id IS NOT NULL AND f.role IN ('image','video','audio','attachment')
    AND f.kind IN ('image','video','audio')`

// IndexEntry is one of the two indexes of a file. MediaItems reads it as it
// was stored. The indexing service resolves it against models and the queue.
type IndexEntry struct {
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
	Model    string `json:"-"`
	Revision int64  `json:"-"`
}

// MediaItem omits the index that a file doesn't have. Frames are the times
// of the notes whose video frame has a stored thumbnail.
type MediaItem struct {
	File
	URL          string      `json:"url"`
	ThumbnailURL *string     `json:"thumbnailUrl"`
	IndexStatus  string      `json:"indexStatus"`
	TextIndex    *IndexEntry `json:"textIndex,omitempty"`
	ImageIndex   *IndexEntry `json:"imageIndex,omitempty"`
	Notes        []Note      `json:"notes"`
	NoteRevision int64       `json:"-"`
	Frames       []int64     `json:"frames,omitempty"`
	Post         struct {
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
            p.id,p.title,p.published_at,p.archived_at,a.id,a.name,l.id,l.name,f.note_revision,
            (SELECT json_group_array(json(data) ORDER BY position) FROM notes WHERE file_id=f.pk),
            (SELECT json_group_array(at_ms ORDER BY at_ms) FROM image_sources WHERE file_id=f.pk AND at_ms>=0),
            coalesce(e.status,'none'),coalesce(e.model,''),coalesce(e.reason,''),coalesce(e.text_revision,0),
            coalesce(n.status,'none'),coalesce(n.model,''),coalesce(n.reason,''),coalesce(n.text_revision,0)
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
			var notes, frames []byte
			var text, image IndexEntry
			if err := rows.Scan(append(item.columns(), &item.Post.ID, &item.Post.Title, &published, &archived,
				&item.Author.ID, &item.Author.Name, &item.Platform.ID, &item.Platform.Name, &item.NoteRevision, &notes, &frames,
				&image.Status, &image.Model, &image.Reason, &image.Revision, &text.Status, &text.Model, &text.Reason, &text.Revision)...); err != nil {
				return err
			}
			if err := json.Unmarshal(notes, &item.Notes); err != nil {
				return err
			}
			if err := json.Unmarshal(frames, &item.Frames); err != nil {
				return err
			}
			if slices.ContainsFunc(item.Notes, func(n Note) bool { return n.PlainText() != "" }) {
				item.TextIndex = &text
			}
			if item.Kind != "audio" {
				item.ImageIndex = &image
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
