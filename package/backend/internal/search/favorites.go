package search

import (
	"cmp"
	"context"
	"database/sql"
	"slices"

	"postpock/internal/content"
	"postpock/internal/library"
	"postpock/internal/store"
)

type FavoriteHit struct {
	VideoFrame
	FileID     string `json:"fileId,omitempty"`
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
		rows, err := tx.QueryContext(ctx, `SELECT v.id,p.author_id,v.added_at,p.title||' '||p.subtitle,a.name,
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
			if err := rows.Scan(&h.ID, &author, &h.published, &title, &name, &body); err != nil {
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
		return v.Nearest(ctx, tx, scope.single(), first, last, func(n store.Neighbor) bool {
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
					if video := videos[n.File]; video != "" {
						hit.FileID = video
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
			return true
		})
	})
	return hits, err
}
