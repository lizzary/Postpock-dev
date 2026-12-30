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
	Details    bool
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
	DatabaseID  string `json:"databaseId,omitempty"`
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	AuthorCount int    `json:"authorCount"`
	PostCount   int    `json:"postCount"`
	Counts
	AuxiliaryBytes int64             `json:"auxiliaryBytes"`
	Types          map[string]Counts `json:"types"`
	CoverID        *string           `json:"coverId,omitempty"`
	PostTypes      map[string]int    `json:"postTypes,omitempty"`
	Children       []Node            `json:"children,omitzero"`
}

type Space struct {
	Node
	ChildType string `json:"childType"`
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

// The map needs one more level than the table. Read it in the same transaction
// as the parent totals, including authors and posts with no article files.
func (s *Space) descendants(ctx context.Context, tx *sql.Tx, part section, parents map[int64]int) (map[int64]int, error) {
	var query string
	switch s.ChildType {
	case "platform":
		query = `SELECT a.platform_id,a.pk,a.id,a.name,count(p.pk),NULL FROM authors a
			LEFT JOIN posts p ON p.author_id=a.pk GROUP BY a.pk`
	case "author":
		query = `SELECT a.pk,p.pk,p.id,p.title,1,` + library.PostCoverSQL + `
			FROM posts p JOIN authors a ON a.pk=p.author_id WHERE a.platform_id=?`
	default:
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, query, part.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	index := map[int64]int{}
	for rows.Next() {
		var parent, pk int64
		n := Node{AuthorCount: 1, Types: map[string]Counts{}}
		if err := rows.Scan(&parent, &pk, &n.ID, &n.Name, &n.PostCount, &n.CoverID); err != nil {
			return nil, err
		}
		p := &s.Children[parents[parent]]
		index[pk] = len(p.Children)
		p.Children = append(p.Children, n)
	}
	return index, rows.Err()
}

// Count each post once, by the type accounting for the most bytes in it.
// Files are grouped by post so only the current post's types are retained.
type primaryType struct {
	post  int64
	bytes map[string]int64
	nodes []*Node
}

func (p *primaryType) finish() {
	if len(p.bytes) == 0 {
		return
	}
	var main string
	for k, n := range p.bytes {
		if main == "" || n > p.bytes[main] || (n == p.bytes[main] && k < main) {
			main = k
		}
	}
	for _, n := range p.nodes {
		if n.PostTypes == nil {
			n.PostTypes = map[string]int{}
		}
		n.PostTypes[main]++
	}
	clear(p.bytes)
}

func (n *Node) arrange(details bool) {
	if details {
		// Posts with no article files still belong in the post-count view.
		left := n.PostCount
		for _, count := range n.PostTypes {
			left -= count
		}
		if left > 0 {
			if n.PostTypes == nil {
				n.PostTypes = map[string]int{}
			}
			n.PostTypes["other"] += left
		}
	}
	for i := range n.Children {
		n.Children[i].arrange(details)
	}
	slices.SortFunc(n.Children, func(a, b Node) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.ID, b.ID))
	})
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
			children = `SELECT p.pk,p.id,p.title,1,1,` + library.PostCoverSQL + ` FROM posts p WHERE p.author_id=?`
		case scope.PlatformID != "":
			out.ChildType, key = "author", "a.pk"
			children = `SELECT a.pk,a.id,a.name,1,count(p.pk),NULL FROM authors a
				LEFT JOIN posts p ON p.author_id=a.pk WHERE a.platform_id=? GROUP BY a.pk`
		default:
			out.ChildType, key = "platform", "a.platform_id"
			children = `SELECT pl.pk,pl.id,pl.name,count(distinct a.pk),count(p.pk),NULL FROM platforms pl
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
			if err := rows.Scan(&pk, &n.ID, &n.Name, &n.AuthorCount, &n.PostCount, &n.CoverID); err != nil {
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

		var descendants map[int64]int
		group := "0,0"
		if scope.Details {
			descendants, err = out.descendants(ctx, tx, part, index)
			if err != nil {
				return err
			}
			group = "a.pk,coalesce(f.post_id,0)"
		}
		rows, err = tx.QueryContext(ctx, `SELECT `+key+`,`+group+`,`+library.ArticleFileSQL+`,f.extension,count(*),sum(f.size)
			FROM files f JOIN authors a ON a.pk=f.author_id WHERE `+part.where+` GROUP BY 1,2,3,4,5 ORDER BY 1,2,3`, part.args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		main := primaryType{bytes: map[string]int64{}}
		for rows.Next() {
			var pk, author, post, size int64
			var count int
			var article bool
			var ext, category string
			if err := rows.Scan(&pk, &author, &post, &article, &ext, &count, &size); err != nil {
				return err
			}
			if article {
				category = media.Category(ext)
			}
			if post != main.post {
				main.finish()
				main.post = post
			}
			main.nodes = append(main.nodes[:0], &out.Node)
			if i, ok := index[pk]; ok {
				child := &out.Children[i]
				main.nodes = append(main.nodes, child)
				next := post
				if out.ChildType == "platform" {
					next = author
				}
				if j, ok := descendants[next]; ok {
					main.nodes = append(main.nodes, &child.Children[j])
				}
			}
			for _, n := range main.nodes {
				n.add(category, count, size)
			}
			if article && scope.Details {
				main.bytes[category] += size
			}
		}
		main.finish()
		return rows.Err()
	})
	out.arrange(scope.Details)
	// Only the largest posts can have a field of their own on the platform
	// map. Opening an author reads their complete list, in the same order.
	if out.ChildType == "author" {
		for i := range out.Children {
			a := &out.Children[i]
			a.Children = a.Children[:min(len(a.Children), 24)]
		}
	}
	return out, err
}
