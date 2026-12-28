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
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		part, err := q.Scope.resolve(ctx, tx)
		if err != nil {
			return err
		}
		if q.PostID != "" {
			part.where, part.args = "f.post_id=(SELECT pk FROM posts WHERE id=?)", []any{q.PostID}
		}
		// Read only compact fields for the distributions. Fetch titles and
		// names only for the requested page, within the same transaction.
		rows, err := tx.QueryContext(ctx, `SELECT f.pk,f.extension,f.size FROM files f
			JOIN authors a ON f.author_id=a.pk WHERE `+library.ArticleFileSQL+` AND `+part.where+`
			ORDER BY f.size DESC,f.id`, part.args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		extensions := map[string]Counts{}
		var selected []int64
		for rows.Next() {
			var pk, size int64
			var ext string
			if err := rows.Scan(&pk, &ext, &size); err != nil {
				return err
			}
			ext = strings.ToLower(ext)
			if q.Type != "" && q.Type != media.Category(ext) {
				continue
			}
			i := len(out.Sizes) - 1
			for i > 0 && out.Sizes[i].MinBytes > size {
				i--
			}
			band := &out.Sizes[i]
			matchSize := q.Size == "" || q.Size == band.Size
			matchExt := q.Extension == "" || ext == extension
			// Each distribution applies the other filters, leaving alternatives selectable.
			if matchExt {
				band.FileCount++
				band.Bytes += size
			}
			if matchSize {
				t := extensions[ext]
				t.FileCount++
				t.Bytes += size
				extensions[ext] = t
			}
			if !matchSize || !matchExt {
				continue
			}
			if out.Total >= offset && len(selected) < limit {
				selected = append(selected, pk)
			}
			out.Total++
			out.Bytes += size
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for ext, counts := range extensions {
			out.Extensions = append(out.Extensions, Extension{ext, counts})
		}
		slices.SortFunc(out.Extensions, func(a, b Extension) int {
			return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Extension, b.Extension))
		})
		if len(selected) == 0 {
			return nil
		}
		ids, _ := json.Marshal(selected)
		rows, err = tx.QueryContext(ctx, `SELECT f.id,f.name,f.extension,f.size,f.kind,f.role,p.id,p.title,a.id,a.name,pl.id
			FROM json_each(?) ids JOIN files f ON f.pk=ids.value JOIN posts p ON p.pk=f.post_id
			JOIN authors a ON a.pk=f.author_id JOIN platforms pl ON pl.pk=a.platform_id ORDER BY ids.key`, string(ids))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var f File
			if err := rows.Scan(&f.ID, &f.Name, &f.Extension, &f.Size, &f.Kind, &f.Role, &f.PostID, &f.PostTitle, &f.AuthorID, &f.AuthorName, &f.PlatformID); err != nil {
				return err
			}
			f.Type = media.Category(f.Extension)
			out.Files = append(out.Files, f)
		}
		return rows.Err()
	})
	return out, err
}
