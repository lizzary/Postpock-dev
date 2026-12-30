package search

import (
	"context"
	"database/sql"
	"time"

	"postpock/internal/library"
	"postpock/internal/store"
)

type MeaningResult struct {
	Total int          `json:"total"`
	Posts []MeaningHit `json:"posts"`
}

type MeaningHit struct {
	DatabaseID  string    `json:"databaseId,omitempty"`
	ID          string    `json:"id"`
	PlatformID  string    `json:"platformId"`
	AuthorID    string    `json:"authorId"`
	AuthorName  string    `json:"authorName"`
	Title       string    `json:"title"`
	PublishedAt time.Time `json:"publishedAt"`
	CoverID     *string   `json:"coverId"`
	Score       float32   `json:"score"`
	Field       string    `json:"field"`
	FileID      *string   `json:"fileId"`
	Excerpt     string    `json:"excerpt"`
}

type ImageHit struct {
	DatabaseID string `json:"databaseId,omitempty"`
	original   string
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Extension  string  `json:"extension"`
	Role       string  `json:"role"`
	PostID     string  `json:"postId"`
	Title      string  `json:"title"`
	PlatformID string  `json:"platformId"`
	AuthorID   string  `json:"authorId"`
	AuthorName string  `json:"authorName"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Score      float32 `json:"score"`
}

type authorScope map[int64]bool

// A nil scope is unrestricted. A non-nil empty scope means none of the
// supplied author or platform IDs resolved in this library.
func (q Words) scope(ctx context.Context, tx *sql.Tx) (authorScope, error) {
	if len(q.authors)+len(q.platforms) == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.pk,a.id,p.id FROM authors a JOIN platforms p ON p.pk=a.platform_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scope := authorScope{}
	for rows.Next() {
		var pk int64
		var author, platform string
		if err := rows.Scan(&pk, &author, &platform); err != nil {
			return nil, err
		}
		if q.authors[author] || q.platforms[platform] {
			scope[pk] = true
		}
	}
	return scope, rows.Err()
}

func (s authorScope) single() int64 {
	if len(s) == 1 {
		for pk := range s {
			return pk
		}
	}
	return 0
}

var chunkFields = [...]fieldMask{
	store.FieldTitle:    titleField,
	store.FieldBody:     bodyField,
	store.FieldNote:     notesField,
	store.FieldFilename: fileField,
	store.FieldDocument: fileField,
}

func (q Words) Meaning(ctx context.Context, lib *library.Service, vector store.Vector, keywords WordResult) (MeaningResult, error) {
	result := MeaningResult{Posts: []MeaningHit{}}
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		scope, err := q.scope(ctx, tx)
		if err != nil {
			return err
		}
		// Explicit fields search the whole library. Author and platform
		// selections add only the three default fields within that scope.
		global := q.fields &^ imageField
		fields := global
		var author int64
		if len(scope) != 0 {
			fields |= defaultFields
			if global == 0 {
				author = scope.single()
			}
		}
		if fields == 0 {
			return nil
		}
		first, last := store.FieldDocument, store.FieldTitle
		for field, mask := range chunkFields {
			if fields&mask != 0 {
				first, last = min(first, field), max(last, field)
			}
		}
		seen := make(map[int64]bool)
		var top []store.Neighbor
		err = vector.Nearest(ctx, tx, author, first, last, func(n store.Neighbor) bool {
			if seen[n.Post] || keywords.matched[n.Post] {
				return true
			}
			field := chunkFields[n.Field]
			if global&field == 0 && !(scope[n.Author] && defaultFields&field != 0) {
				return true
			}
			seen[n.Post] = true
			if len(top) < 40 {
				top = append(top, n)
			}
			return true
		})
		if err != nil {
			return err
		}
		result.Total = len(seen)
		for _, n := range top {
			h := MeaningHit{Score: n.Score}
			for i, name := range fieldNames {
				if chunkFields[n.Field] == titleField>>i {
					h.Field = name
				}
			}
			var published int64
			err := tx.QueryRowContext(ctx, `SELECT p.id,p.title,p.published_at,a.id,a.name,l.id,
				coalesce(p.cover_id,(SELECT id FROM files WHERE post_id=p.pk AND role='image' ORDER BY position LIMIT 1)),
				f.id,c.text FROM text_chunks c JOIN posts p ON p.pk=c.post_id
				JOIN authors a ON a.pk=p.author_id JOIN platforms l ON l.pk=a.platform_id
				LEFT JOIN files f ON f.pk=c.file_id WHERE c.pk=?`, n.Chunk).
				Scan(&h.ID, &h.Title, &published, &h.AuthorID, &h.AuthorName, &h.PlatformID, &h.CoverID, &h.FileID, &h.Excerpt)
			if err != nil {
				return err
			}
			h.PublishedAt = time.UnixMilli(published)
			h.DatabaseID, h.PlatformID = q.databaseID, q.displayID(h.PlatformID)
			result.Posts = append(result.Posts, h)
		}
		return nil
	})
	return result, err
}

// Only picture-to-picture uses author selections as a restriction.
// Text-to-image searches the whole image field, deduplicating originals.
func (q Words) Images(ctx context.Context, lib *library.Service, vector store.Vector, picture bool) ([]ImageHit, error) {
	hits := []ImageHit{}
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		var scope authorScope
		if picture {
			var err error
			scope, err = q.scope(ctx, tx)
			if err != nil || scope != nil && len(scope) == 0 {
				return err
			}
		}
		details, err := tx.PrepareContext(ctx, `SELECT f.id,f.name,f.extension,f.role,p.id,p.title,a.id,a.name,l.id,coalesce(f.width,0),coalesce(f.height,0),
			CASE WHEN coalesce(f.sample_hash,'')='' THEN f.id ELSE f.size||':'||f.sample_hash||':'||coalesce(f.crc32,0) END
			FROM files f JOIN posts p ON p.pk=f.post_id JOIN authors a ON a.pk=f.author_id
			JOIN platforms l ON l.pk=a.platform_id WHERE f.pk=?`)
		if err != nil {
			return err
		}
		defer details.Close()
		seen := map[string]bool{}
		var readErr error
		err = vector.Nearest(ctx, tx, scope.single(), 0, 0, func(n store.Neighbor) bool {
			if scope != nil && !scope[n.Author] {
				return true
			}
			item := ImageHit{Score: n.Score}
			var key string
			readErr = details.QueryRowContext(ctx, n.File).Scan(&item.ID, &item.Name, &item.Extension, &item.Role, &item.PostID, &item.Title, &item.AuthorID, &item.AuthorName,
				&item.PlatformID, &item.Width, &item.Height, &key)
			if readErr != nil {
				return false
			}
			if picture || !seen[key] {
				item.DatabaseID, item.PlatformID = q.databaseID, q.displayID(item.PlatformID)
				item.original = key
				hits = append(hits, item)
				seen[key] = true
			}
			return len(hits) < 40
		})
		if err != nil {
			return err
		}
		return readErr
	})
	return hits, err
}

// Nearest stops at the similarity threshold. Only an empty picture result
// needs this extra check to distinguish a miss from an unindexed scope.
func (q Words) HasIndexedPictures(ctx context.Context, lib *library.Service, model string, favorites bool) (bool, error) {
	var found bool
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		scope, err := q.scope(ctx, tx)
		if err != nil || scope != nil && len(scope) == 0 {
			return err
		}
		query := `SELECT f.author_id FROM index_entries e JOIN files f ON f.pk=e.file_id
			WHERE e.model=? AND e.status='indexed' AND f.kind='image'`
		if favorites {
			query += ` AND EXISTS (SELECT 1 FROM favorites v WHERE v.post_id=f.post_id
				AND (v.file_id IS NULL OR v.file_id=f.pk) AND v.removed_at IS NULL)`
		}
		rows, err := tx.QueryContext(ctx, query, model)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var author int64
			if err := rows.Scan(&author); err != nil {
				return err
			}
			if scope == nil || scope[author] {
				found = true
				break
			}
		}
		return rows.Err()
	})
	return found, err
}
