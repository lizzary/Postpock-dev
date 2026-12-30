package stats

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"postpock/internal/library"
	"postpock/internal/media"
)

type FileQuery struct {
	Scope
	Page
	PostID    string
	Type      string
	Extension string
	Size      string
}

type File struct {
	DatabaseID string `json:"databaseId,omitempty"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Extension  string `json:"extension"`
	Size       int64  `json:"size"`
	Type       string `json:"type"`
	Kind       string `json:"kind"`
	Role       string `json:"role"`
	PostID     string `json:"postId"`
	PostTitle  string `json:"postTitle"`
	AuthorID   string `json:"authorId"`
	AuthorName string `json:"authorName"`
	PlatformID string `json:"platformId"`
}

type SizeBand struct {
	Size     string `json:"size"`
	MinBytes int64  `json:"minBytes"`
	Counts
}

type Extension struct {
	Extension string `json:"extension"`
	Counts
}

type FilePage struct {
	Total      int         `json:"total"`
	Bytes      int64       `json:"bytes"`
	Files      []File      `json:"files"`
	Sizes      []SizeBand  `json:"sizes"`
	Extensions []Extension `json:"extensions"`
}

func (s *Service) Files(ctx context.Context, q FileQuery) (FilePage, error) {
	return Collection{Services: []*Service{s}}.Files(ctx, q)
}

func (c Collection) Files(ctx context.Context, q FileQuery) (FilePage, error) {
	out := FilePage{Files: []File{}, Extensions: []Extension{}, Sizes: []SizeBand{
		{Size: "lt1MiB"}, {Size: "1to10MiB", MinBytes: 1 << 20}, {Size: "10to100MiB", MinBytes: 10 << 20},
		{Size: "100to1024MiB", MinBytes: 100 << 20}, {Size: "ge1GiB", MinBytes: 1 << 30},
	}}
	offset, limit, err := q.Page.bounds()
	if err != nil {
		return out, err
	}
	if q.PostID != "" && (q.PlatformID != "" || q.AuthorID != "") {
		return out, library.InvalidField("postId")
	}
	switch q.Type {
	case "", "image", "video", "audio", "project", "document", "archive", "other":
	default:
		return out, library.InvalidField("type")
	}
	if q.Size != "" && !slices.ContainsFunc(out.Sizes, func(b SizeBand) bool { return b.Size == q.Size }) {
		return out, library.InvalidField("size")
	}
	// A single dot selects files without an extension.
	extension := strings.ToLower(strings.TrimPrefix(q.Extension, "."))
	if len(extension) >= 100 || strings.ContainsAny(extension, `/\:.*?"<>|`) || strings.IndexFunc(extension, unicode.IsControl) >= 0 {
		return out, library.InvalidField("extension")
	}
	r := fileScan{
		FilePage: out, query: q, extension: extension, extensions: map[string]Counts{},
		multi: len(c.Services) > 1, start: offset, end: offset + limit,
	}
	if err := c.each(q.Scope, func(s *Service, scope Scope) error { return r.read(ctx, s, scope) }); err != nil {
		return FilePage{}, err
	}
	out = r.FilePage
	for ext, counts := range r.extensions {
		out.Extensions = append(out.Extensions, Extension{ext, counts})
	}
	slices.SortFunc(out.Extensions, func(a, b Extension) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Extension, b.Extension))
	})
	if r.multi && offset < len(r.candidates) {
		out.Files, err = c.globalFiles(ctx, r.candidates, offset, limit)
	}
	return out, err
}

type fileCandidate struct {
	owner *Service
	id    string
	size  int64
}

type fileScan struct {
	FilePage
	query      FileQuery
	extension  string
	extensions map[string]Counts
	multi      bool
	start, end int
	candidates []fileCandidate
}

func (r *fileScan) read(ctx context.Context, s *Service, scope Scope) error {
	q := r.query
	return s.db.Read(ctx, func(tx *sql.Tx) error {
		part, err := scope.resolve(ctx, tx)
		if err != nil {
			return err
		}
		if q.PostID != "" {
			part.where, part.args = "f.post_id=(SELECT pk FROM posts WHERE id=?)", []any{q.PostID}
		}
		// Gather compact sort keys and distributions. Resolve names only
		// for the requested page, even when paging deep into a collection.
		rows, err := tx.QueryContext(ctx, `SELECT f.id,f.extension,f.size FROM files f
			JOIN authors a ON f.author_id=a.pk WHERE `+library.ArticleFileSQL+` AND `+part.where+`
			ORDER BY f.size DESC,f.id`, part.args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		var selected []string
		local := 0
		for rows.Next() {
			var size int64
			var id, ext string
			if err := rows.Scan(&id, &ext, &size); err != nil {
				return err
			}
			ext = strings.ToLower(ext)
			if q.Type != "" && q.Type != media.Category(ext) {
				continue
			}
			i := len(r.Sizes) - 1
			for i > 0 && r.Sizes[i].MinBytes > size {
				i--
			}
			band := &r.Sizes[i]
			matchSize := q.Size == "" || q.Size == band.Size
			matchExt := q.Extension == "" || ext == r.extension
			// Each distribution applies the other filters, leaving alternatives selectable.
			if matchExt {
				band.FileCount++
				band.Bytes += size
			}
			if matchSize {
				t := r.extensions[ext]
				t.FileCount++
				t.Bytes += size
				r.extensions[ext] = t
			}
			if !matchSize || !matchExt {
				continue
			}
			if r.multi && local < r.end {
				r.candidates = append(r.candidates, fileCandidate{s, id, size})
			} else if !r.multi && local >= r.start && local < r.end {
				selected = append(selected, id)
			}
			local++
			r.Total++
			r.Bytes += size
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(selected) > 0 {
			r.Files, err = fileDetails(ctx, tx, selected)
			return err
		}
		return nil
	})
}

func (c Collection) globalFiles(ctx context.Context, candidates []fileCandidate, offset, limit int) ([]File, error) {
	slices.SortFunc(candidates, func(a, b fileCandidate) int {
		return cmp.Or(cmp.Compare(b.size, a.size), cmp.Compare(a.id, b.id), cmp.Compare(a.owner.db.ID, b.owner.db.ID))
	})
	page := candidates[offset:min(len(candidates), offset+limit)]
	byDB := map[*Service][]int{}
	for i, item := range page {
		byDB[item.owner] = append(byDB[item.owner], i)
	}
	out := make([]File, len(page))
	for s, positions := range byDB {
		ids := make([]string, len(positions))
		for i, pos := range positions {
			ids[i] = page[pos].id
		}
		err := s.db.Read(ctx, func(tx *sql.Tx) error {
			files, err := fileDetails(ctx, tx, ids)
			if err != nil {
				return err
			}
			// A delete between the compact scan and the detail lookup must
			// not attach one file's metadata to another row.
			if len(files) != len(positions) {
				return library.ErrConflict
			}
			for i, f := range files {
				f.DatabaseID = s.db.ID
				f.PlatformID = c.Platforms.DisplayID(f.PlatformID)
				out[positions[i]] = f
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func fileDetails(ctx context.Context, tx *sql.Tx, selected []string) ([]File, error) {
	var files []File
	ids, _ := json.Marshal(selected)
	rows, err := tx.QueryContext(ctx, `SELECT f.id,f.name,f.extension,f.size,f.kind,f.role,p.id,p.title,a.id,a.name,pl.id
			FROM json_each(?) ids JOIN files f ON f.id=ids.value JOIN posts p ON p.pk=f.post_id
			JOIN authors a ON a.pk=f.author_id JOIN platforms pl ON pl.pk=a.platform_id ORDER BY ids.key`, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f File
		if err := rows.Scan(&f.ID, &f.Name, &f.Extension, &f.Size, &f.Kind, &f.Role, &f.PostID, &f.PostTitle, &f.AuthorID, &f.AuthorName, &f.PlatformID); err != nil {
			return nil, err
		}
		f.Type = media.Category(f.Extension)
		files = append(files, f)
	}
	return files, rows.Err()
}
