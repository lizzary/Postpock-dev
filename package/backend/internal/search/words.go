// Package search queries the current library without changing its indexes.
package search

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"unicode/utf8"

	"postpock/internal/content"
	"postpock/internal/library"
)

type WordQuery struct {
	Text        string   `json:"text"`
	Fields      []string `json:"fields"`
	PlatformIDs []string `json:"platformIds"`
	AuthorIDs   []string `json:"authorIds"`
	Fuzzy       bool     `json:"fuzzy"`
	PictureID   string   `json:"pictureId"`
}

// Larger bits outrank any combination of the lower-priority fields.
type fieldMask uint8

const (
	imageField fieldMask = 1 << iota
	fileField
	notesField
	bodyField
	titleField
	postFields = titleField | bodyField
	fileFields = notesField | imageField | fileField
)

var fieldNames = []string{"title", "body", "notes", "file", "image"}

type Words struct {
	terms              []string
	fields             fieldMask
	authors, platforms map[string]bool
	fuzzy              bool
	databaseID         string
	display            *library.PlatformMap
}

// ForDatabase translates logical platform selections into this library's
// local IDs. Keep the prepared query immutable: all methods share it.
func (q Words) ForDatabase(id string, platforms *library.PlatformMap) Words {
	q.databaseID, q.display = id, platforms
	if platforms != nil && len(q.platforms) != 0 {
		ids := make([]string, 0, len(q.platforms))
		for p := range q.platforms {
			ids = append(ids, p)
		}
		if local := platforms.LocalIDs(id, ids); len(local) != 0 {
			q.platforms = make(map[string]bool, len(local))
			for _, p := range local {
				q.platforms[p] = true
			}
		}
		// With no local match keep the original (unresolved) selections.
		// An empty filter would mean every author for a picture search.
	}
	return q
}

func (q Words) displayID(id string) string {
	if q.display != nil {
		return q.display.DisplayID(id)
	}
	return id
}

func (in WordQuery) Prepare() (Words, error) {
	q := Words{terms: splitTerms(in.Text), authors: make(map[string]bool), platforms: make(map[string]bool), fuzzy: in.Fuzzy}
	if in.PictureID != "" && strings.TrimSpace(in.PictureID) == "" {
		return Words{}, library.InvalidField("pictureId")
	}
	if len(q.terms) == 0 && in.PictureID == "" || strings.ContainsRune(in.Text, 0) {
		return Words{}, library.InvalidField("text")
	}
	for _, name := range in.Fields {
		i := slices.Index(fieldNames, name)
		if i < 0 {
			return Words{}, library.InvalidField("fields")
		}
		q.fields |= titleField >> i
	}
	for _, id := range in.AuthorIDs {
		if strings.TrimSpace(id) == "" {
			return Words{}, library.InvalidField("authorIds")
		}
		q.authors[id] = true
	}
	for _, id := range in.PlatformIDs {
		if strings.TrimSpace(id) == "" {
			return Words{}, library.InvalidField("platformIds")
		}
		q.platforms[id] = true
	}
	if q.fields == 0 {
		q.fields = postFields | fileFields
	}
	return q, nil
}

func splitTerms(text string) []string {
	rest := content.Normalize(text)
	var terms []string
	for len(rest) > 0 && len(terms) < 8 {
		// Only paired quotes at word boundaries group a phrase. Quotes
		// inside a word and unfinished quotes while typing stay literal.
		if rest[0] == '"' {
			end := strings.Index(rest[1:], `" `)
			if end < 0 && len(rest) > 1 && strings.HasSuffix(rest, `"`) {
				end = len(rest) - 2
			}
			if end >= 0 && strings.TrimSpace(rest[1:end+1]) != "" {
				terms = append(terms, strings.TrimSpace(rest[1:end+1]))
				rest = strings.TrimLeft(rest[end+2:], " ")
				continue
			}
		}
		term, tail, _ := strings.Cut(rest, " ")
		terms = append(terms, term)
		rest = tail
	}
	return terms
}

type WordResult struct {
	Total   int         `json:"total"`
	Posts   []PostHit   `json:"posts"`
	Authors []AuthorHit `json:"authors"`
	// Semantic results exclude all matches, even those past the first page.
	matched map[int64]bool
}

type AuthorHit struct {
	DatabaseID string    `json:"databaseId,omitempty"`
	ID         string    `json:"id"`
	PlatformID string    `json:"platformId"`
	Name       Highlight `json:"name"`
	Avatar     *string   `json:"avatar"`
}

func (q Words) Run(ctx context.Context, lib *library.Service) (WordResult, error) {
	return q.run(ctx, lib, "", true, true)
}

// Authors finds only those, by their names.
func (q Words) Authors(ctx context.Context, lib *library.Service) (WordResult, error) {
	return q.run(ctx, lib, "", true, false)
}

// The authorization boundary applies in addition to the chosen platforms
// and authors, before anything is counted.
func (q Words) RunForKey(ctx context.Context, lib *library.Service, keyScope string, authors, posts bool) (WordResult, error) {
	if keyScope == "" {
		return WordResult{}, library.ErrNotFound
	}
	return q.run(ctx, lib, keyScope, authors, posts)
}

func (q Words) matchesName(name string) bool {
	return q.containsAll(content.Normalize(name))
}

// MatchesPlatform also respects the chosen places: a platform is not part of
// a search that is limited to other platforms, or to single authors.
func (q Words) MatchesPlatform(p library.Platform) bool {
	return (len(q.authors)+len(q.platforms) == 0 || q.platforms[p.ID]) && q.matchesName(p.Name)
}

func (q Words) run(ctx context.Context, lib *library.Service, keyScope string, authors, posts bool) (WordResult, error) {
	result := WordResult{Posts: []PostHit{}, Authors: []AuthorHit{}}
	err := lib.Read(ctx, func(tx *sql.Tx) error {
		scope, err := q.scope(ctx, tx)
		if err != nil || scope.empty() {
			return err
		}
		if authors {
			if err := q.matchAuthors(ctx, tx, scope, &result, keyScope); err != nil {
				return err
			}
		}
		if !posts {
			return nil
		}
		hits, err := q.matchPosts(ctx, tx, scope, keyScope)
		if err != nil {
			return err
		}
		result.Total = len(hits)
		if q.fuzzy {
			result.matched = make(map[int64]bool, len(hits))
			for _, hit := range hits {
				result.matched[hit.pk] = true
			}
		}
		for _, hit := range hits[:min(len(hits), 60)] {
			post, err := q.details(ctx, tx, hit)
			if err != nil {
				return err
			}
			if !authors {
				post.AuthorName = ""
			}
			post.DatabaseID, post.PlatformID = q.databaseID, q.displayID(post.PlatformID)
			result.Posts = append(result.Posts, post)
		}
		return nil
	})
	return result, err
}

func (q Words) matchAuthors(ctx context.Context, tx *sql.Tx, scope authorScope, result *WordResult, keyScope string) error {
	query := `SELECT a.pk,a.id,p.id,a.name,nullif(a.avatar,'')
        FROM authors a JOIN platforms p ON p.pk=a.platform_id`
	var args []any
	if keyScope != "" {
		query += " WHERE a.pk IN (" + library.ScopeAuthorsSQL + ")"
		args = append(args, keyScope)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY a.name,a.id", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() && len(result.Authors) < 6 {
		var pk int64
		var name string
		var author AuthorHit
		if err := rows.Scan(&pk, &author.ID, &author.PlatformID, &name, &author.Avatar); err != nil {
			return err
		}
		if scope.has(pk) && q.matchesName(name) {
			author.DatabaseID, author.PlatformID = q.databaseID, q.displayID(author.PlatformID)
			author.Name = highlight(name, q.terms, false)
			result.Authors = append(result.Authors, author)
		}
	}
	return rows.Err()
}

func (q Words) containsAll(text string) bool {
	for _, term := range q.terms {
		if !strings.Contains(text, term) {
			return false
		}
	}
	return true
}

// Restrict a search for notes to the sparse set of files that can have them.
const notedFileSQL = "f.pk IN (SELECT file_id FROM notes)"

// Intersect by post, not by row of fts_files. A title and two distinct
// attachments can each contribute one required word. Short words are
// checked only on this candidate set, as are FTS case-folding false hits.
func (q Words) candidates(posts, files bool) (string, []any) {
	var expressions []string
	var args []any
	for _, term := range q.terms {
		if utf8.RuneCountInString(term) < 3 {
			continue
		}
		literal := `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
		var sources []string
		if posts {
			sources = append(sources, "SELECT rowid FROM fts_posts WHERE fts_posts MATCH ?")
			args = append(args, literal)
		}
		if files {
			sources = append(sources, `SELECT f.post_id FROM fts_files JOIN files f ON f.pk=fts_files.rowid WHERE fts_files MATCH ?`)
			if q.fields&(imageField|fileField) == 0 {
				literal = "notes: " + literal
			}
			args = append(args, literal)
		}
		expressions = append(expressions, "SELECT * FROM ("+strings.Join(sources, " UNION ALL ")+")")
	}
	if len(expressions) == 0 {
		return "", nil
	}
	return " AND p.pk IN (" + strings.Join(expressions, " INTERSECT ") + ")", args
}

type postMatch struct {
	pk, published int64
	fields        fieldMask
	found         uint8
}

func (m *postMatch) check(terms []string, field fieldMask, value string) {
	if value == "" {
		return
	}
	for i, term := range terms {
		if strings.Contains(value, term) {
			m.found |= 1 << i
			m.fields |= field
		}
	}
}

func (q Words) matchPosts(ctx context.Context, tx *sql.Tx, scope authorScope, keyScope string) ([]postMatch, error) {
	posts, files := q.fields&postFields != 0, q.fields&fileFields != 0
	filter, args := q.candidates(posts, files)
	within, ids := scope.posts()
	filter, args = filter+within, append(args, ids...)
	if keyScope != "" {
		filter += " AND p.author_id IN (" + library.ScopeAuthorsSQL + ")"
		args = append(args, keyScope)
	}
	all := uint8(1<<len(q.terms) - 1)
	var hits []postMatch
	// Only file searches need a second pass to combine matches by post.
	matches := make(map[int64]postMatch)
	if posts {
		rows, err := tx.QueryContext(ctx, `SELECT p.pk,p.published_at,s.title,s.body
            FROM fts_posts s JOIN posts p ON p.pk=s.rowid WHERE 1`+filter, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var hit postMatch
		var title, body string
		for rows.Next() {
			hit = postMatch{}
			if err := rows.Scan(&hit.pk, &hit.published, &title, &body); err != nil {
				return nil, err
			}
			if q.fields&titleField != 0 {
				hit.check(q.terms, titleField, title)
			}
			if q.fields&bodyField != 0 {
				hit.check(q.terms, bodyField, body)
			}
			if files && hit.found != 0 {
				matches[hit.pk] = hit
			} else if hit.found == all {
				hits = append(hits, hit)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if files {
		var conditions []string
		if q.fields&notesField != 0 {
			conditions = append(conditions, notedFileSQL)
		}
		if q.fields&imageField != 0 {
			conditions = append(conditions, "f.kind='image'")
		}
		if q.fields&fileField != 0 {
			conditions = append(conditions, "f.role='attachment'")
		}
		rows, err := tx.QueryContext(ctx, `SELECT p.pk,p.published_at,f.kind='image',f.role='attachment',s.name,s.text,s.notes
            FROM files f JOIN posts p ON p.pk=f.post_id JOIN fts_files s ON s.rowid=f.pk
            WHERE (`+strings.Join(conditions, " OR ")+")"+filter, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var pk, published int64
		var image, attachment bool
		var name, text, notes string
		for rows.Next() {
			if err := rows.Scan(&pk, &published, &image, &attachment, &name, &text, &notes); err != nil {
				return nil, err
			}
			hit := matches[pk]
			if q.fields&notesField != 0 {
				hit.check(q.terms, notesField, notes)
			}
			if image && q.fields&imageField != 0 {
				hit.check(q.terms, imageField, name)
			}
			if attachment && q.fields&fileField != 0 {
				hit.check(q.terms, fileField, name)
				hit.check(q.terms, fileField, text)
			}
			if hit.found != 0 {
				hit.pk, hit.published = pk, published
				matches[pk] = hit
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		for _, hit := range matches {
			if hit.found == all {
				hits = append(hits, hit)
			}
		}
	}
	slices.SortFunc(hits, func(a, b postMatch) int {
		return cmp.Or(cmp.Compare(b.fields, a.fields), cmp.Compare(b.published, a.published), cmp.Compare(b.pk, a.pk))
	})
	return hits, nil
}
