package stats

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"

	"postpock/internal/library"
	"postpock/internal/media"
)

type Scope struct {
	PlatformID string
	AuthorID   string
}

type section struct {
	id, name string
	where    string
	args     []any
}

func (s Scope) resolve(ctx context.Context, tx *sql.Tx) (section, error) {
	var result section
	var query string
	switch {
	case s.AuthorID != "" && s.PlatformID != "":
		return result, library.InvalidField("authorId")
	case s.AuthorID != "":
		result.id, result.where = s.AuthorID, "a.pk=?"
		query = "SELECT pk,name FROM authors WHERE id=?"
	case s.PlatformID != "":
		result.id, result.where = s.PlatformID, "a.platform_id=?"
		query = "SELECT pk,name FROM platforms WHERE id=?"
	default:
		return section{where: "1"}, nil
	}
	var pk int64
	err := tx.QueryRowContext(ctx, query, result.id).Scan(&pk, &result.name)
	if errors.Is(err, sql.ErrNoRows) {
		return result, library.ErrNotFound
	}
	result.args = []any{pk}
	return result, err
}

type Counts struct {
	FileCount int   `json:"fileCount"`
	Bytes     int64 `json:"bytes"`
}

type Node struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	AuthorCount int    `json:"authorCount"`
	PostCount   int    `json:"postCount"`
	Counts
	AuxiliaryBytes int64             `json:"auxiliaryBytes"`
	Types          map[string]Counts `json:"types"`
}

type Space struct {
	Node
	ChildType string `json:"childType"`
	Children  []Node `json:"children"`
}

func (n *Node) add(category string, count int, size int64) {
	n.Bytes += size
	if category == "" {
		n.AuxiliaryBytes += size
		return
	}
	n.FileCount += count
	t := n.Types[category]
	t.FileCount += count
	t.Bytes += size
	n.Types[category] = t
}

func (s *Service) Space(ctx context.Context, scope Scope) (Space, error) {
	var out Space
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		part, err := scope.resolve(ctx, tx)
		if err != nil {
			return err
		}
		out.Node = Node{ID: part.id, Name: part.name, Types: map[string]Counts{}}
		out.Children = []Node{}
		// Start with the catalog to keep empty authors and posts visible.
		var children, key string
		switch {
		case scope.AuthorID != "":
			out.ChildType, key = "post", "coalesce(f.post_id,0)"
			children = `SELECT p.pk,p.id,p.title,1,1 FROM posts p WHERE p.author_id=?`
		case scope.PlatformID != "":
			out.ChildType, key = "author", "a.pk"
			children = `SELECT a.pk,a.id,a.name,1,count(p.pk) FROM authors a
				LEFT JOIN posts p ON p.author_id=a.pk WHERE a.platform_id=? GROUP BY a.pk`
		default:
			out.ChildType, key = "platform", "a.platform_id"
			children = `SELECT pl.pk,pl.id,pl.name,count(distinct a.pk),count(p.pk) FROM platforms pl
				LEFT JOIN authors a ON a.platform_id=pl.pk LEFT JOIN posts p ON p.author_id=a.pk GROUP BY pl.pk`
		}
		rows, err := tx.QueryContext(ctx, children, part.args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		index := map[int64]int{}
		for rows.Next() {
			var pk int64
			n := Node{Types: map[string]Counts{}}
			if err := rows.Scan(&pk, &n.ID, &n.Name, &n.AuthorCount, &n.PostCount); err != nil {
				return err
			}
			out.AuthorCount += n.AuthorCount
			out.PostCount += n.PostCount
			index[pk] = len(out.Children)
			out.Children = append(out.Children, n)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if scope.AuthorID != "" {
			out.AuthorCount = 1
		}

		rows, err = tx.QueryContext(ctx, `SELECT `+key+`,`+library.ArticleFileSQL+`,f.extension,count(*),sum(f.size)
			FROM files f JOIN authors a ON a.pk=f.author_id WHERE `+part.where+` GROUP BY 1,2,3`, part.args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var pk, size int64
			var count int
			var article bool
			var ext, category string
			if err := rows.Scan(&pk, &article, &ext, &count, &size); err != nil {
				return err
			}
			if article {
				category = media.Category(ext)
			}
			out.add(category, count, size)
			// Profile images have no post to charge within an author.
			if i, ok := index[pk]; ok {
				out.Children[i].add(category, count, size)
			}
		}
		return rows.Err()
	})
	slices.SortFunc(out.Children, func(a, b Node) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.ID, b.ID))
	})
	return out, err
}
