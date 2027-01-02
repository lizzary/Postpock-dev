package library

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"postpock/internal/content"
)

type PostSummary struct {
	ID              string     `json:"id"`
	DatabaseID      string     `json:"databaseId,omitempty"`
	AuthorID        string     `json:"authorId"`
	Title           string     `json:"title"`
	Subtitle        string     `json:"subtitle"`
	PublishedAt     time.Time  `json:"publishedAt"`
	ArchivedAt      time.Time  `json:"archivedAt"`
	CoverID         *string    `json:"coverId"`
	ImageCount      int        `json:"imageCount"`
	VideoCount      int        `json:"videoCount"`
	AudioCount      int        `json:"audioCount"`
	AttachmentCount int        `json:"attachmentCount"`
	Language        string     `json:"language"`
	Revision        int64      `json:"revision"`
	TextRevision    int64      `json:"textRevision"`
	LocalModified   bool       `json:"localModified"`
	Hidden          bool       `json:"hidden"`
	EditedAt        *time.Time `json:"editedAt"`
}

type Post struct {
	PostSummary
	RemoteID        *string        `json:"remoteId"`
	SourceURL       *string        `json:"sourceUrl"`
	Body            content.Body   `json:"body"`
	Files           []File         `json:"files"`
	ExplicitCoverID *string        `json:"explicitCoverId"`
	Links           []ResolvedLink `json:"links"`
	PreviousID      *string        `json:"previousId"`
	NextID          *string        `json:"nextId"`
	Previous        *PostSummary   `json:"previous"`
	Next            *PostSummary   `json:"next"`
}

type PostQuery struct {
	Page     int
	PageSize int
	Sort     string
	Order    string
	IDsOnly  bool
}

type PostPage struct {
	Total int           `json:"total"`
	Posts []PostSummary `json:"posts,omitzero"`
	IDs   []string      `json:"ids,omitzero"`
}

// Keep the same priority as Edit.arrange. Separate lookups let the common
// image case stop at the first match in the files_post index.
const PostCoverSQL = `COALESCE(p.cover_id,
        (SELECT f.id FROM files f WHERE f.post_id=p.pk
            AND (f.role='image' OR (f.role='attachment' AND f.kind='image'))
            ORDER BY f.position LIMIT 1),
        (SELECT f.id FROM files f WHERE f.post_id=p.pk
            AND (f.role='video' OR (f.role='attachment' AND f.kind='video'))
            ORDER BY coalesce(f.width>0 AND f.height>0,0) DESC, f.position LIMIT 1))`

const hiddenPostSQL = `EXISTS (SELECT 1 FROM listed_posts i
        WHERE i.author_id=p.author_id AND i.remote_id=p.remote_id AND i.reason IS NOT NULL)`

const summaryColumns = `p.id,a.id,p.title,p.subtitle,p.published_at,p.archived_at,` + PostCoverSQL + `,
        (SELECT count(*) FROM files f WHERE f.post_id=p.pk AND f.role='image'),
        (SELECT count(*) FROM files f WHERE f.post_id=p.pk AND f.role='video'),
        (SELECT count(*) FROM files f WHERE f.post_id=p.pk AND f.role='audio'),
        (SELECT count(*) FROM files f WHERE f.post_id=p.pk AND f.role='attachment'),
        p.language,p.revision,p.text_revision,p.local_modified,p.edited_at,` + hiddenPostSQL

const postFrom = ` FROM posts p JOIN authors a ON a.pk=p.author_id `

func (p *PostSummary) scan(row interface{ Scan(...any) error }, extra ...any) error {
	var published, archived int64
	var edited sql.NullInt64
	fields := []any{&p.ID, &p.AuthorID, &p.Title, &p.Subtitle, &published, &archived,
		&p.CoverID, &p.ImageCount, &p.VideoCount, &p.AudioCount, &p.AttachmentCount,
		&p.Language, &p.Revision, &p.TextRevision, &p.LocalModified, &edited, &p.Hidden}
	if err := row.Scan(append(fields, extra...)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	p.PublishedAt = time.UnixMilli(published)
	p.ArchivedAt = time.UnixMilli(archived)
	if edited.Valid {
		t := time.UnixMilli(edited.Int64)
		p.EditedAt = &t
	}
	return nil
}

type postRow struct {
	Post
	pk            int64
	bodyJSON      string
	explicitCover string
	fingerprint   *string
	sourceHash    string
}

func readPost(ctx context.Context, tx *sql.Tx, id string) (postRow, error) {
	var p postRow
	row := tx.QueryRowContext(ctx, `SELECT `+summaryColumns+`,p.pk,p.remote_id,p.source_url,p.body,COALESCE(p.cover_id,''),p.fingerprint,COALESCE(p.source_hash,'')`+postFrom+`WHERE p.id=?`, id)
	err := p.scan(row, &p.pk, &p.RemoteID, &p.SourceURL, &p.bodyJSON, &p.explicitCover, &p.fingerprint, &p.sourceHash)
	if err != nil {
		return postRow{}, err
	}
	if err := json.Unmarshal([]byte(p.bodyJSON), &p.Body); err != nil {
		return postRow{}, fmt.Errorf("decode post %s: %w", id, err)
	}
	p.ExplicitCoverID = optionalText(p.explicitCover)
	p.Files, err = postFiles(ctx, tx, p.pk)
	return p, err
}

// ReadPost is the content snapshot used for indexing. Neighbor and link
// resolution are only needed when presenting an article to a reader.
func ReadPost(ctx context.Context, tx *sql.Tx, id string) (Post, error) {
	p, err := readPost(ctx, tx, id)
	return p.Post, err
}

func (p *postRow) neighbors(ctx context.Context, tx *sql.Tx) error {
	// 同一天甚至同一毫秒入库的文章，也要有确定的前后顺序。
	// 一并读取当前篇，保存后返回的文件计数也与列表一致。
	items, err := postSummaries(ctx, tx, `WHERE p.pk IN (?1,
        (SELECT pk FROM posts WHERE author_id=(SELECT author_id FROM posts WHERE pk=?1)
         AND (published_at,id)>(?2,?3) ORDER BY published_at,id LIMIT 1),
        (SELECT pk FROM posts WHERE author_id=(SELECT author_id FROM posts WHERE pk=?1)
         AND (published_at,id)<(?2,?3) ORDER BY published_at DESC,id DESC LIMIT 1))
        ORDER BY p.published_at DESC,p.id DESC`, p.pk, p.PublishedAt.UnixMilli(), p.ID)
	if err != nil {
		return err
	}
	for i, item := range items {
		if item.ID != p.ID {
			continue
		}
		p.PostSummary = item
		if i > 0 {
			p.Previous = &items[i-1]
			p.PreviousID = &p.Previous.ID
		}
		if i+1 < len(items) {
			p.Next = &items[i+1]
			p.NextID = &p.Next.ID
		}
		return nil
	}
	return ErrNotFound
}

func (s *Service) Post(ctx context.Context, id string) (Post, error) {
	var p postRow
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		p, err = readPost(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := p.neighbors(ctx, tx); err != nil {
			return err
		}
		p.Links, err = p.resolveLinks(ctx, tx, p.Body.Links())
		return err
	})
	return p.Post, err
}

func (q PostQuery) orderBy() (string, error) {
	column := map[string]string{"": "p.published_at", "publishedAt": "p.published_at", "archivedAt": "p.archived_at", "title": "p.title_key"}[q.Sort]
	if column == "" {
		return "", invalid("sort")
	}
	direction := " DESC"
	switch q.Order {
	case "", "desc":
	case "asc":
		direction = " ASC"
	default:
		return "", invalid("order")
	}
	return " ORDER BY " + column + direction + ",p.id" + direction, nil
}

func (s *Service) Posts(ctx context.Context, authorID string, q PostQuery) (PostPage, error) {
	return s.posts(ctx, authorID, "", q)
}

func (s *Service) PostsForKey(ctx context.Context, keyScope string, q PostQuery) (PostPage, error) {
	return s.posts(ctx, "", keyScope, q)
}

func (s *Service) posts(ctx context.Context, authorID, keyScope string, q PostQuery) (PostPage, error) {
	if q.Page == 0 {
		q.Page = 1
	}
	if q.PageSize == 0 {
		q.PageSize = 50
	}
	if q.Page < 1 {
		return PostPage{}, invalid("page")
	}
	if q.PageSize < 1 || q.PageSize > 200 {
		return PostPage{}, invalid("pageSize")
	}
	order, err := q.orderBy()
	if err != nil {
		return PostPage{}, err
	}
	var result PostPage
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		where := "WHERE p.author_id=?"
		var arg any
		var err error
		if keyScope != "" {
			where = "WHERE p.author_id IN (" + ScopeAuthorsSQL + ")"
			arg = keyScope
			err = tx.QueryRowContext(ctx, "SELECT count(*) FROM posts p "+where, keyScope).Scan(&result.Total)
		} else {
			var pk int64
			err = tx.QueryRowContext(ctx, `SELECT a.pk,(SELECT count(*) FROM posts WHERE author_id=a.pk)
                FROM authors a WHERE a.id=?`, authorID).Scan(&pk, &result.Total)
			arg = pk
		}
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if q.IDsOnly {
			result.IDs = make([]string, 0, result.Total)
			rows, err := tx.QueryContext(ctx, "SELECT p.id FROM posts p "+where+order, arg)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					return err
				}
				result.IDs = append(result.IDs, id)
			}
			return rows.Err()
		}
		result.Posts = []PostSummary{}
		if q.Page-1 > result.Total/q.PageSize {
			return nil
		}
		result.Posts, err = postSummaries(ctx, tx, where+order+" LIMIT ? OFFSET ?", arg, q.PageSize, (q.Page-1)*q.PageSize)
		return err
	})
	return result, err
}

func postSummaries(ctx context.Context, tx *sql.Tx, clause string, args ...any) ([]PostSummary, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+summaryColumns+postFrom+clause, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []PostSummary{}
	for rows.Next() {
		var summary PostSummary
		if err := summary.scan(rows); err != nil {
			return nil, err
		}
		result = append(result, summary)
	}
	return result, rows.Err()
}

func (s *Service) RandomPost(ctx context.Context, authorID string) (PostSummary, error) {
	var p PostSummary
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, "SELECT "+summaryColumns+postFrom+`
            WHERE p.pk=(SELECT pk FROM posts WHERE ?='' OR author_id=(SELECT pk FROM authors WHERE id=?)
            ORDER BY random() LIMIT 1)`, authorID, authorID)
		return p.scan(row)
	})
	return p, err
}

func (s *Service) Covers(ctx context.Context, authorID string, limit int) ([]PostSummary, error) {
	if limit == 0 {
		limit = 6
	}
	if limit < 1 || limit > 200 {
		return nil, invalid("limit")
	}
	var result []PostSummary
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		result, err = postSummaries(ctx, tx, "WHERE (?='' OR a.id=?) AND "+PostCoverSQL+" IS NOT NULL ORDER BY random() LIMIT ?", authorID, authorID, limit)
		return err
	})
	return result, err
}

// Sample across posts, not drives. Each member emits at most limit rows
// with their random keys. The global winners must be among those rows.
func (c Collection) Sample(ctx context.Context, covers bool, limit int) ([]PostSummary, error) {
	if limit == 0 {
		limit = 6
	}
	if limit < 1 || limit > 200 {
		return nil, invalid("limit")
	}
	type sample struct {
		post PostSummary
		key  int64
	}
	var all []sample
	where := ""
	if covers {
		where = " WHERE " + PostCoverSQL + " IS NOT NULL"
	}
	for _, s := range c {
		err := s.db.Read(ctx, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, "SELECT "+summaryColumns+",random() AS rank"+postFrom+where+" ORDER BY rank LIMIT ?", limit)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var item sample
				if err := item.post.scan(rows, &item.key); err != nil {
					return err
				}
				item.post.DatabaseID = s.DatabaseID()
				all = append(all, item)
			}
			return rows.Err()
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(all, func(a, b sample) int { return cmp.Compare(a.key, b.key) })
	out := make([]PostSummary, min(limit, len(all)))
	for i := range out {
		out[i] = all[i].post
	}
	return out, nil
}
