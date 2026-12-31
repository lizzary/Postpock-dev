package search

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"

	"postpock/internal/content"
	"postpock/internal/library"
	"postpock/internal/store"
)

// A hit in a note or a video names the file and the moment it was found at.
type FavoriteHit struct {
	VideoFrame
	FileID     string `json:"fileId,omitempty"`
	FileKind   string `json:"fileKind,omitempty"`
	DatabaseID string `json:"databaseId,omitempty"`
	rank       fieldMask
	added      int64
	ID         string     `json:"id"`
	Field      string     `json:"field"`
	Score      float32    `json:"score,omitempty"`
	Excerpt    *Highlight `json:"excerpt,omitempty"`
}

type favoriteMatch struct {
	postMatch
	FavoriteHit
	post, file int64
}

// Terms may span multiple fields of a favorite, but never two sibling
// files unless the favorite is the article itself.
func (q Words) FavoriteWords(ctx context.Context, lib *library.Service) ([]FavoriteHit, error) {
	hits := []FavoriteHit{}
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		scope, err := q.scope(ctx, tx)
		if err != nil {
			return err
		}
		found := map[string]*favoriteMatch{}
		if q.fields == 0 {
			q.fields = defaultFields
		}
		// An author's name isn't stored in FTS. In the title domain a term
		// may match only that name, so only prefilter other domains.
		var filter string
		var args []any
		if q.fields&titleField == 0 {
			filter, args = q.candidates(q.fields&postFields != 0, q.fields&fileFields != 0)
		}
		check := func(hit *favoriteMatch, field fieldMask, name, value string) {
			if field&q.fields == 0 || value == "" {
				return
			}
			before := hit.fields
			match := value
			if field == titleField {
				// Highlight against the original title or author shown on the tile.
				match = content.Normalize(value)
			}
			hit.check(q.terms, field, match)
			if hit.fields != before && field > before {
				hit.Field = name
				excerpt := highlight(value, q.terms, true)
				hit.Excerpt = &excerpt
			}
		}
		// Avoid joining the whole article text onto every file. The separate
		// pass over file rows can use the post/position index for large posts.
		rows, err := tx.QueryContext(ctx, `SELECT v.id,v.post_id,coalesce(v.file_id,0),p.author_id,v.added_at,p.title||' '||p.subtitle,a.name,
			iif(v.file_id IS NULL,s.body,coalesce(f.alt,''))
			FROM favorites v JOIN posts p ON p.pk=v.post_id JOIN authors a ON a.pk=p.author_id
			LEFT JOIN files f ON f.pk=v.file_id JOIN fts_posts s ON s.rowid=p.pk WHERE v.removed_at IS NULL`+filter, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			h := new(favoriteMatch)
			var author int64
			var title, name, body string
			if err := rows.Scan(&h.ID, &h.post, &h.file, &author, &h.published, &title, &name, &body); err != nil {
				return err
			}
			if scope != nil && !scope[author] {
				continue
			}
			check(h, titleField, "title", title)
			check(h, titleField, "author", name)
			check(h, bodyField, "body", content.Normalize(body))
			found[h.ID] = h
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if q.fields&fileFields != 0 && len(found) > 0 {
			if q.fields&(imageField|fileField) == 0 {
				filter += " AND " + notedFileSQL
			}
			files, err := tx.QueryContext(ctx, `SELECT v.id,f.kind,f.role,s.name,s.text,s.notes FROM favorites v JOIN posts p ON p.pk=v.post_id
				JOIN files f ON f.post_id=v.post_id AND (v.file_id IS NULL OR f.pk=v.file_id)
				JOIN fts_files s ON s.rowid=f.pk WHERE v.removed_at IS NULL`+filter, args...)
			if err != nil {
				return err
			}
			defer files.Close()
			for files.Next() {
				var id, kind, role, name, text, notes string
				if err := files.Scan(&id, &kind, &role, &name, &text, &notes); err != nil {
					return err
				}
				h := found[id]
				if h == nil {
					continue
				}
				check(h, notesField, "notes", notes)
				if kind == "image" {
					check(h, imageField, "image", name)
				}
				if role == "attachment" || kind != "image" {
					check(h, fileField, "file", name)
					check(h, fileField, "file", text)
				}
			}
			if err := files.Err(); err != nil {
				return err
			}
		}
		all := uint8(1<<len(q.terms) - 1)
		for _, h := range found {
			if h.found == all {
				if h.Field == "notes" {
					if err := q.foundNote(ctx, tx, h); err != nil {
						return err
					}
				}
				h.DatabaseID = q.databaseID
				h.rank, h.added = h.fields, h.published
				hits = append(hits, h.FavoriteHit)
			}
		}
		slices.SortFunc(hits, compareFavorite)
		return nil
	})
	return hits, err
}

// The full-text index only knows that the words are somewhere in the notes of
// a file. Show the first note that has them, as it was written.
func (q Words) foundNote(ctx context.Context, tx *sql.Tx, h *favoriteMatch) error {
	where, key := "f.post_id=?", h.post
	if h.file != 0 {
		where, key = "f.pk=?", h.file
	}
	notes, err := q.noteHits(ctx, tx, where, key)
	if err != nil || len(notes) == 0 {
		return err
	}
	n := notes[0]
	h.FileID, h.FileKind, h.Excerpt = n.FileID, n.FileKind, &n.Excerpt
	h.VideoFrame = VideoFrame{AtMS: n.AtMS, ThumbnailURL: n.ThumbnailURL}
	return nil
}

func compareFavorite(a, b FavoriteHit) int {
	return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(b.rank, a.rank), cmp.Compare(b.added, a.added), cmp.Compare(a.ID, b.ID))
}

// Map each vector to all of its eligible targets before selecting the best
// match. A single picture can represent both a post and a file favorite.
func (q Words) FavoriteVectors(ctx context.Context, lib *library.Service, v store.Vector, text bool, exclude []FavoriteHit) ([]FavoriteHit, error) {
	hits := []FavoriteHit{}
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		scope, err := q.scope(ctx, tx)
		if err != nil || scope != nil && len(scope) == 0 {
			return err
		}
		query := "SELECT id,post_id,coalesce(file_id,0),'' FROM favorites WHERE removed_at IS NULL"
		if !text {
			query = `SELECT v.id,v.post_id,f.pk,iif(f.kind='video',f.id,'') FROM favorites v JOIN files f ON f.post_id=v.post_id
				WHERE v.removed_at IS NULL AND f.kind IN ('image','video') AND (v.file_id IS NULL OR v.file_id=f.pk)`
		}
		rows, err := tx.QueryContext(ctx, query+" ORDER BY 1")
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := make(map[string]bool, len(exclude))
		for _, h := range exclude {
			seen[h.ID] = true
		}
		posts, files, titles := map[int64][]string{}, map[int64][]string{}, map[int64][]string{}
		videos := map[int64]string{}
		for rows.Next() {
			var id, video string
			var post, file int64
			if err := rows.Scan(&id, &post, &file, &video); err != nil {
				return err
			}
			if seen[id] {
				continue
			}
			if file == 0 {
				posts[post] = append(posts[post], id)
			} else {
				files[file] = append(files[file], id)
				if video != "" {
					videos[file] = video
				}
				if text {
					titles[post] = append(titles[post], id)
				}
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(posts)+len(files) == 0 {
			return nil
		}
		first, last := 0, 0
		if text {
			first, last = store.FieldTitle, store.FieldDocument
		}
		var readErr error
		err = v.Nearest(ctx, tx, scope.single(), first, last, func(n store.Neighbor) bool {
			if scope != nil && !scope[n.Author] {
				return true
			}
			field := "image"
			if text {
				if chunkFields[n.Field]&q.fields == 0 {
					return true
				}
				for i, name := range fieldNames {
					if chunkFields[n.Field] == titleField>>i {
						field = name
						break
					}
				}
			}
			emit := func(ids []string) {
				for _, id := range ids {
					if seen[id] {
						continue
					}
					seen[id] = true
					hit := FavoriteHit{ID: id, Field: field, Score: n.Score, DatabaseID: q.databaseID}
					if n.Field == store.FieldNote {
						if err := q.similarNote(ctx, tx, n, &hit); err != nil {
							readErr = err
							return
						}
					} else if video := videos[n.File]; video != "" {
						hit.FileID, hit.FileKind = video, "video"
						hit.VideoFrame = videoFrame(q.databaseID, video, n.AtMS)
					}
					hits = append(hits, hit)
				}
			}
			emit(posts[n.Post])
			emit(files[n.File])
			if n.Field == store.FieldTitle {
				emit(titles[n.Post])
			}
			return readErr == nil
		})
		return errors.Join(err, readErr)
	})
	return hits, err
}

func (q Words) similarNote(ctx context.Context, tx *sql.Tx, n store.Neighbor, hit *FavoriteHit) error {
	var frame bool
	excerpt := Highlight{Ranges: []Range{}}
	err := tx.QueryRowContext(ctx, `SELECT f.id,f.kind,c.text,EXISTS(SELECT 1 FROM image_sources i WHERE i.file_id=c.file_id AND i.at_ms=c.at_ms)
		FROM text_chunks c JOIN files f ON f.pk=c.file_id WHERE c.pk=?`, n.Chunk).Scan(&hit.FileID, &hit.FileKind, &excerpt.Text, &frame)
	hit.Excerpt = &excerpt
	hit.VideoFrame = noteFrame(q.databaseID, hit.FileID, n.AtMS, frame)
	return err
}
