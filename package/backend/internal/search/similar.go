package search

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"time"

	"postpock/internal/library"
	"postpock/internal/store"
)

// How many articles and pictures an answer has at most.
const mostSimilarPosts, mostPictures = 40, 40

type MeaningResult struct {
	Total int          `json:"total"`
	Posts []MeaningHit `json:"posts"`
}

type MeaningHit struct {
	VideoFrame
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
	FileKind    string    `json:"fileKind,omitempty"`
	Excerpt     string    `json:"excerpt"`
}

type ImageHit struct {
	VideoFrame
	DatabaseID string `json:"databaseId,omitempty"`
	original   string
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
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

// A nil timestamp denotes the representative video cover. A note at the
// beginning of a video must still expose an explicit zero.
type VideoFrame struct {
	AtMS         *int64 `json:"atMs,omitempty"`
	ThumbnailURL string `json:"thumbnailUrl,omitempty"`
}

func videoFrame(databaseID, id string, atMS *int64) VideoFrame {
	path := "/media/" + url.PathEscape(id)
	if atMS == nil {
		path += "/medium"
	} else {
		path += "/frames/" + strconv.FormatInt(*atMS, 10)
	}
	if databaseID != "" {
		path += "?databaseId=" + url.QueryEscape(databaseID)
	}
	return VideoFrame{AtMS: atMS, ThumbnailURL: path}
}

// The moment of a note, and its picture once that has been indexed.
func noteFrame(databaseID, id string, atMS *int64, stored bool) VideoFrame {
	if atMS == nil || !stored {
		return VideoFrame{AtMS: atMS}
	}
	return videoFrame(databaseID, id, atMS)
}

type authorScope map[int64]bool

// A nil scope is unrestricted. A non-nil empty scope means none of the
// supplied author or platform IDs resolved in this library.
func (s authorScope) has(author int64) bool { return s == nil || s[author] }
func (s authorScope) empty() bool           { return s != nil && len(s) == 0 }

// posts limits a query to the scope before any text is read.
func (s authorScope) posts() (string, []any) {
	if s == nil {
		return "", nil
	}
	ids, _ := json.Marshal(slices.Collect(maps.Keys(s)))
	return " AND p.author_id IN (SELECT value FROM json_each(?))", []any{string(ids)}
}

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
		fields := q.fields &^ imageField
		if err != nil || scope.empty() || fields == 0 {
			return err
		}
		first, last := store.FieldDocument, store.FieldTitle
		for field, mask := range chunkFields {
			if fields&mask != 0 {
				first, last = min(first, field), max(last, field)
			}
		}
		seen := make(map[int64]bool)
		var top []store.Neighbor
		err = vector.Nearest(ctx, tx, scope.single(), first, last, func(n store.Neighbor) bool {
			if seen[n.Post] || keywords.matched[n.Post] || !scope.has(n.Author) || fields&chunkFields[n.Field] == 0 {
				return true
			}
			seen[n.Post] = true
			if len(top) < mostSimilarPosts {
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
			var frame bool
			err := tx.QueryRowContext(ctx, `SELECT p.id,p.title,p.published_at,a.id,a.name,l.id,`+library.PostCoverSQL+`,
				f.id,coalesce(f.kind,''),c.text,c.at_ms,EXISTS(SELECT 1 FROM image_sources i WHERE i.file_id=c.file_id AND i.at_ms=c.at_ms)
                FROM text_chunks c JOIN posts p ON p.pk=c.post_id
				JOIN authors a ON a.pk=p.author_id JOIN platforms l ON l.pk=a.platform_id
				LEFT JOIN files f ON f.pk=c.file_id WHERE c.pk=?`, n.Chunk).
				Scan(&h.ID, &h.Title, &published, &h.AuthorID, &h.AuthorName, &h.PlatformID, &h.CoverID, &h.FileID, &h.FileKind, &h.Excerpt, &h.AtMS, &frame)
			if err != nil {
				return err
			}
			if h.FileID != nil {
				h.VideoFrame = noteFrame(q.databaseID, *h.FileID, h.AtMS, frame)
			}
			h.PublishedAt = time.UnixMilli(published)
			h.DatabaseID, h.PlatformID = q.databaseID, q.displayID(h.PlatformID)
			result.Posts = append(result.Posts, h)
		}
		return nil
	})
	return result, err
}

// Text-to-image deduplicates originals. Searching by a picture keeps them,
// because where else the same picture was posted is part of the answer.
// only: limits it to media files, without standalone covers. nil for all.
func (q Words) Images(ctx context.Context, lib *library.Service, vector store.Vector, picture bool, only *MediaFilter) ([]ImageHit, error) {
	hits := []ImageHit{}
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		scope, err := q.scope(ctx, tx)
		if err != nil || scope.empty() {
			return err
		}
		where, args := "f.pk=?", []any{nil}
		if only != nil {
			filter, more := only.conditions()
			where, args = where+" AND "+filter, append(args, more...)
		}
		details, err := tx.PrepareContext(ctx, `SELECT f.id,f.kind,f.name,f.extension,f.role,p.id,p.title,a.id,a.name,l.id,coalesce(f.width,0),coalesce(f.height,0),
			CASE WHEN coalesce(f.sample_hash,'')='' THEN f.id ELSE f.size||':'||f.sample_hash||':'||coalesce(f.crc32,0) END
			FROM files f JOIN posts p ON p.pk=f.post_id JOIN authors a ON a.pk=f.author_id
			JOIN platforms l ON l.pk=a.platform_id WHERE `+where)
		if err != nil {
			return err
		}
		defer details.Close()
		// Nearest streams in score order. Only the best frame of each file
		// competes for a place in the result, including in picture searches.
		files := map[int64]bool{}
		seen := map[string]bool{}
		var readErr error
		err = vector.Nearest(ctx, tx, scope.single(), 0, 0, func(n store.Neighbor) bool {
			if files[n.File] || !scope.has(n.Author) {
				return true
			}
			files[n.File] = true
			item := ImageHit{Score: n.Score}
			var key string
			args[0] = n.File
			readErr = details.QueryRowContext(ctx, args...).Scan(&item.ID, &item.Kind, &item.Name, &item.Extension, &item.Role, &item.PostID, &item.Title, &item.AuthorID, &item.AuthorName,
				&item.PlatformID, &item.Width, &item.Height, &key)
			if only != nil && readErr == sql.ErrNoRows {
				readErr = nil
				return true
			}
			if readErr != nil {
				return false
			}
			if picture || !seen[key] {
				item.DatabaseID, item.PlatformID = q.databaseID, q.displayID(item.PlatformID)
				if item.Kind == "video" {
					item.VideoFrame = videoFrame(q.databaseID, item.ID, n.AtMS)
				}
				item.original = key
				hits = append(hits, item)
				seen[key] = true
			}
			return len(hits) < mostPictures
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
		if err != nil || scope.empty() {
			return err
		}
		query := `SELECT f.author_id FROM index_entries e JOIN files f ON f.pk=e.file_id
			WHERE e.kind='image' AND e.model=? AND e.status='indexed' AND f.kind IN ('image','video')`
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
			if scope.has(author) {
				found = true
				break
			}
		}
		return rows.Err()
	})
	return found, err
}
