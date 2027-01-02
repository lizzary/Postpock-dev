package search

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"postpock/internal/content"
	"postpock/internal/library"
	"postpock/internal/store"
)

// MediaSearch is a search of the library that answers with media files. It
// uses the same methods, ranks, thresholds and limits, on fewer fields.
type MediaSearch struct {
	WordQuery
	MediaFilter
}

var mediaFields = []string{"title", "image", "notes"}

func (in *MediaSearch) Prepare() (Words, error) {
	if len(in.Fields) == 0 {
		in.Fields = mediaFields
	}
	for _, name := range in.Fields {
		if !slices.Contains(mediaFields, name) {
			return Words{}, library.InvalidField("fields")
		}
	}
	if err := in.MediaFilter.Validate(); err != nil {
		return Words{}, err
	}
	return in.WordQuery.Prepare()
}

// MediaMatch is what was found in one article: files that belong together
// and are listed in its order. Files and their reasons are parallel.
type MediaMatch struct {
	post      string
	rank      fieldMask
	published int64
	score     float32
	title     []Range
	files     []mediaFile
	hits      []MediaHit
}

// MediaHit says why a file was found, if its article's title doesn't: the
// moment of a video or recording, and the note or name that has the words.
type MediaHit struct {
	VideoFrame
	Field   string     `json:"field,omitempty"`
	Excerpt *Highlight `json:"excerpt,omitempty"`
}

// MediaFound is the answer of one method. Titles are keyed by article.
type MediaFound struct {
	MediaFiles
	Hits   map[string]MediaHit `json:"hits"`
	Titles map[string][]Range  `json:"titles"`
}

// MediaWords finds the files that have all words in their own name or notes,
// or in the title of their article. A sibling file never helps (see
// FavoriteWords). It also returns the keys of the files, for MediaMeaning.
func (q Words) MediaWords(ctx context.Context, lib *library.Service, only MediaFilter) ([]MediaMatch, map[int64]bool, error) {
	matches, found := []MediaMatch{}, map[int64]bool{}
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		scope, err := q.scope(ctx, tx)
		if err != nil || scope.empty() {
			return err
		}
		filter, args := only.conditions()
		candidates, literals := q.candidates(q.fields&titleField != 0, true)
		within, ids := scope.posts()
		filter, args = filter+candidates+within, slices.Concat(args, literals, ids)
		column := func(field fieldMask, name string) string {
			if q.fields&field == 0 {
				return "''"
			}
			return name
		}
		rows, err := tx.QueryContext(ctx, `SELECT p.pk,p.id,p.published_at,f.pk,f.id,coalesce(f.width,0),coalesce(f.height,0),`+
			column(titleField, "s.title")+","+column(imageField, "n.name")+","+column(notesField, "iif("+notedFileSQL+",n.notes,'')")+`
			FROM posts p JOIN files f ON f.post_id=p.pk JOIN fts_posts s ON s.rowid=p.pk JOIN fts_files n ON n.rowid=f.pk
			WHERE `+filter+" ORDER BY p.pk,f.position", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		all := uint8(1<<len(q.terms) - 1)
		var post, last int64
		var posts, named, noted []int64 // keys of the articles, and of the files whose name or notes have words
		for rows.Next() {
			var f mediaFile
			var id, title, name, notes string
			hit := postMatch{}
			if err := rows.Scan(&post, &id, &hit.published, &hit.pk, &f.id, &f.width, &f.height, &title, &name, &notes); err != nil {
				return err
			}
			hit.check(q.terms, titleField, title)
			titled := hit.found == all
			hit.check(q.terms, imageField, name)
			hit.check(q.terms, notesField, notes)
			if hit.found != all {
				continue
			}
			if last != post {
				last = post
				matches = append(matches, MediaMatch{post: id, published: hit.published})
				posts = append(posts, post)
			}
			m := &matches[len(matches)-1]
			m.rank |= hit.fields
			m.files = append(m.files, f)
			m.hits = append(m.hits, MediaHit{})
			found[hit.pk] = true
			switch {
			case hit.fields&notesField != 0:
				noted = append(noted, hit.pk)
			case !titled:
				named = append(named, hit.pk)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := q.explain(ctx, tx, matches, posts, named, noted); err != nil {
			return err
		}
		// The same order as that of the articles in matchPosts.
		slices.Reverse(matches)
		slices.SortStableFunc(matches, compareMedia)
		return nil
	})
	return matches, found, err
}

// explain reads the original texts of what was found in the normalized ones.
func (q Words) explain(ctx context.Context, tx *sql.Tx, matches []MediaMatch, posts, named, noted []int64) error {
	type place struct{ match, file int }
	places := map[string]place{}
	for i, m := range matches {
		for k, f := range m.files {
			places[f.id] = place{i, k}
		}
	}
	read := func(query string, keys []int64, row func(*sql.Rows) error) error {
		if len(keys) == 0 {
			return nil
		}
		data, err := json.Marshal(keys)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, query, string(data))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := row(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	at := 0
	err := read("SELECT title FROM posts WHERE pk IN (SELECT value FROM json_each(?)) ORDER BY pk", posts, func(rows *sql.Rows) error {
		var title string
		err := rows.Scan(&title)
		if matches[at].rank&titleField != 0 {
			matches[at].title = highlight(title, q.terms, false).Ranges
		}
		at++
		return err
	})
	if err != nil {
		return err
	}
	err = read(`SELECT id,name||iif(extension='','','.'||extension)||iif(alt='','',' '||alt) FROM files WHERE pk IN (SELECT value FROM json_each(?))`, named, func(rows *sql.Rows) error {
		var id, name string
		err := rows.Scan(&id, &name)
		excerpt := highlight(name, q.terms, true)
		p := places[id]
		matches[p.match].hits[p.file] = MediaHit{Field: "image", Excerpt: &excerpt}
		return err
	})
	if err != nil {
		return err
	}
	// Of several notes the one with the most words counts, then the first.
	most := map[string]int{}
	return read(`SELECT f.id,json_extract(n.data,'$.atMs'),coalesce(json_extract(n.data,'$.title'),''),json_extract(n.data,'$.text'),`+hasFrameSQL+`
		FROM notes n JOIN files f ON f.pk=n.file_id WHERE f.pk IN (SELECT value FROM json_each(?)) ORDER BY f.pk,n.position`, noted, func(rows *sql.Rows) error {
		var id string
		var note library.Note
		var stored bool
		if err := rows.Scan(&id, &note.AtMS, &note.Title, &note.Text, &stored); err != nil {
			return err
		}
		text, words := content.Normalize(note.PlainText()), 0
		for _, term := range q.terms {
			if strings.Contains(text, term) {
				words++
			}
		}
		if words > most[id] {
			most[id] = words
			excerpt := highlight(note.PlainText(), q.terms, true)
			p := places[id]
			matches[p.match].hits[p.file] = MediaHit{noteFrame(q.databaseID, id, note.AtMS, stored), "notes", &excerpt}
		}
		return nil
	})
}

// MediaMeaning finds files through titles and notes that are close to the
// query. The closest articles come first, as many as in a search of the
// library. exact: the files that have the words (see MediaWords).
func (q Words) MediaMeaning(ctx context.Context, lib *library.Service, vector store.Vector, only MediaFilter, exact map[int64]bool) ([]MediaMatch, error) {
	matches := []MediaMatch{}
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		scope, err := q.scope(ctx, tx)
		fields := q.fields & (titleField | notesField)
		if err != nil || scope.empty() || fields == 0 {
			return err
		}
		first, last := store.FieldTitle, store.FieldNote
		if fields == titleField {
			last = first
		} else if fields == notesField {
			first = last
		}
		filter, args := only.conditions()
		// A title stands for all files of its article, a note for its own.
		files, err := tx.PrepareContext(ctx, `SELECT f.pk,f.id,coalesce(f.width,0),coalesce(f.height,0),p.id FROM files f JOIN posts p ON p.pk=f.post_id
			WHERE f.post_id=? AND ? IN (0,f.pk) AND `+filter+" ORDER BY f.position")
		if err != nil {
			return err
		}
		defer files.Close()
		seen, posts := map[int64]bool{}, map[int64]bool{}
		maps.Copy(seen, exact)
		var readErr error
		err = vector.Nearest(ctx, tx, scope.single(), first, last, func(n store.Neighbor) bool {
			if !scope.has(n.Author) || fields&chunkFields[n.Field] == 0 {
				return true
			}
			if !posts[n.Post] && len(posts) == mostSimilarPosts {
				return false
			}
			file := n.File
			if n.Field == store.FieldTitle {
				file = 0
			}
			m := MediaMatch{score: n.Score}
			readErr = m.read(ctx, files, append([]any{n.Post, file}, args...), seen)
			if readErr == nil && len(m.files) > 0 {
				posts[n.Post] = true
				if file != 0 {
					m.hits[0], readErr = q.similarMediaNote(ctx, tx, n, m.files[0].id)
				}
				matches = append(matches, m)
			}
			return readErr == nil
		})
		return errors.Join(err, readErr)
	})
	return matches, err
}

// read adds the files of a query that haven't been seen yet.
func (m *MediaMatch) read(ctx context.Context, files *sql.Stmt, args []any, seen map[int64]bool) error {
	rows, err := files.QueryContext(ctx, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pk int64
		var f mediaFile
		if err := rows.Scan(&pk, &f.id, &f.width, &f.height, &m.post); err != nil {
			return err
		}
		if !seen[pk] {
			seen[pk] = true
			m.files = append(m.files, f)
			m.hits = append(m.hits, MediaHit{})
		}
	}
	return rows.Err()
}

func (q Words) similarMediaNote(ctx context.Context, tx *sql.Tx, n store.Neighbor, id string) (MediaHit, error) {
	excerpt := Highlight{Ranges: []Range{}}
	var stored bool
	err := tx.QueryRowContext(ctx, `SELECT c.text,EXISTS(SELECT 1 FROM image_sources i WHERE i.file_id=c.file_id AND i.at_ms=c.at_ms)
		FROM text_chunks c WHERE c.pk=?`, n.Chunk).Scan(&excerpt.Text, &stored)
	return MediaHit{noteFrame(q.databaseID, id, n.AtMS, stored), "notes", &excerpt}, err
}

// Higher ranks and scores first, then the latest articles.
func compareMedia(a, b MediaMatch) int {
	return cmp.Or(cmp.Compare(b.rank, a.rank), cmp.Compare(b.score, a.score), cmp.Compare(b.published, a.published))
}

// MergeMedia puts the matches of one method in all databases in one order.
func MergeMedia(parts [][]MediaMatch, similar bool) MediaFound {
	all := slices.Concat(parts...)
	if len(parts) > 1 {
		slices.SortStableFunc(all, compareMedia)
	}
	files := 0
	for _, m := range all {
		files += len(m.files)
	}
	out := MediaFound{MediaFiles: newMediaFiles(files), Hits: map[string]MediaHit{}, Titles: map[string][]Range{}}
	for _, m := range all {
		if _, known := out.PostStarts[m.post]; similar && !known && len(out.PostStarts) == mostSimilarPosts {
			break
		}
		for i, f := range m.files {
			out.add(f, m.post)
			if h := m.hits[i]; h.Excerpt != nil || h.AtMS != nil || h.ThumbnailURL != "" {
				out.Hits[f.id] = h
			}
		}
		if len(m.title) > 0 {
			out.Titles[m.post] = m.title
		}
	}
	return out
}

// MediaOf presents pictures and video frames that were found by their look.
func MediaOf(images []ImageHit) MediaFound {
	matches := make([]MediaMatch, len(images))
	for i, h := range images {
		matches[i] = MediaMatch{post: h.PostID, files: []mediaFile{{h.ID, h.Width, h.Height}}, hits: []MediaHit{{VideoFrame: h.VideoFrame}}}
	}
	return MergeMedia([][]MediaMatch{matches}, false)
}
