package library

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"postpock/internal/content"
)

type NewPost struct {
	Title       string       `json:"title"`
	Subtitle    string       `json:"subtitle"`
	PublishedAt *time.Time   `json:"publishedAt"`
	ArchivedAt  *time.Time   `json:"archivedAt"`
	Body        content.Body `json:"body"`
}

type PostPatch struct {
	Revision    int64         `json:"revision"`
	Title       *string       `json:"title"`
	Subtitle    *string       `json:"subtitle"`
	PublishedAt *time.Time    `json:"publishedAt"`
	ArchivedAt  *time.Time    `json:"archivedAt"`
	Body        *content.Body `json:"body"`
}

func (s *Service) CreatePost(ctx context.Context, authorID string, in NewPost) (Post, error) {
	var p postRow
	p.ID = newID("post")
	p.AuthorID = authorID
	p.PublishedAt = s.now()
	p.ArchivedAt = p.PublishedAt
	patch := PostPatch{Title: &in.Title, Subtitle: &in.Subtitle, PublishedAt: in.PublishedAt, ArchivedAt: in.ArchivedAt, Body: &in.Body}
	return s.savePost(ctx, p, patch, nil)
}

func (s *Service) UpdatePost(ctx context.Context, id string, in PostPatch) (Post, error) {
	if in.Revision < 1 {
		return Post{}, invalid("revision")
	}
	if in == (PostPatch{Revision: in.Revision}) {
		return Post{}, invalid("body")
	}
	var p postRow
	var files map[string]bool
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		p, err = readPost(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.Revision != in.Revision {
			return ErrConflict
		}
		if in.Body == nil {
			return nil
		}
		rows, err := tx.QueryContext(ctx, "SELECT id FROM files WHERE post_id=?", p.pk)
		if err != nil {
			return err
		}
		defer rows.Close()
		files = make(map[string]bool)
		for rows.Next() {
			var fileID string
			if err := rows.Scan(&fileID); err != nil {
				return err
			}
			files[fileID] = true
		}
		return rows.Err()
	})
	if err != nil {
		return Post{}, err
	}
	edited := time.UnixMilli(s.now().UnixMilli())
	p.EditedAt = &edited
	return s.savePost(ctx, p, in, files)
}

func (p *postRow) apply(in PostPatch, files map[string]bool) error {
	p.Title = changeText(p.Title, in.Title)
	p.Subtitle = changeText(p.Subtitle, in.Subtitle)
	if p.Title == "" {
		return invalid("title")
	}
	if in.PublishedAt != nil {
		p.PublishedAt = *in.PublishedAt
	}
	if in.ArchivedAt != nil {
		p.ArchivedAt = *in.ArchivedAt
	}
	p.PublishedAt = time.UnixMilli(p.PublishedAt.UnixMilli())
	p.ArchivedAt = time.UnixMilli(p.ArchivedAt.UnixMilli())
	if p.PublishedAt.Year() < 1 || p.PublishedAt.Year() > 9999 {
		return invalid("publishedAt")
	}
	if p.ArchivedAt.Year() < 1 || p.ArchivedAt.Year() > 9999 {
		return invalid("archivedAt")
	}
	if in.Body != nil {
		p.Body = *in.Body
		if p.Body == nil {
			p.Body = content.Body{}
		}
		encoded, err := p.Body.Encode(files)
		if errors.Is(err, content.ErrTooLarge) {
			return ErrTooLarge
		}
		if err != nil {
			return invalid("body")
		}
		p.bodyJSON = encoded
	}
	if p.fingerprint != nil {
		original := content.Original{Title: p.Title, Subtitle: p.Subtitle, PublishedAt: p.PublishedAt.UnixMilli(), CoverID: p.explicitCover, Body: p.bodyJSON}
		p.LocalModified = original.Fingerprint() != *p.fingerprint
	}
	return nil
}

func (s *Service) savePost(ctx context.Context, p postRow, in PostPatch, files map[string]bool) (Post, error) {
	// 正文转换、规范化和指纹计算在写事务外做。写回时再次核对修订号。
	oldTitle, oldSubtitle, oldBody := p.Title, p.Subtitle, p.bodyJSON
	if err := p.apply(in, files); err != nil {
		return Post{}, err
	}
	textChanged := oldTitle != p.Title || oldSubtitle != p.Subtitle || oldBody != p.bodyJSON
	var titleText, bodyText string
	if textChanged {
		titleText = content.Normalize(p.Title + " " + p.Subtitle)
		bodyText = content.Normalize(p.Body.Text())
		p.Language = content.Language(titleText + " " + bodyText)
	}
	if err := s.prepareLinks(ctx, &p); err != nil {
		return Post{}, err
	}
	titleKey := content.TitleKey(p.Title)
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		if p.pk == 0 {
			err := tx.QueryRowContext(ctx, `INSERT INTO posts
                (id,author_id,title,subtitle,title_key,published_at,archived_at,body,language)
                SELECT ?,pk,?,?,?,?,?,?,? FROM authors WHERE id=?
                RETURNING pk,revision,text_revision`,
				p.ID, p.Title, p.Subtitle, titleKey, p.PublishedAt.UnixMilli(), p.ArchivedAt.UnixMilli(),
				p.bodyJSON, p.Language, p.AuthorID).Scan(&p.pk, &p.Revision, &p.TextRevision)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		} else {
			// 作者改名只会递增文字修订号，所以在数据库内累加，不能直接覆盖。
			err := tx.QueryRowContext(ctx, `UPDATE posts SET title=?,subtitle=?,title_key=?,published_at=?,archived_at=?,
                body=?,language=?,local_modified=?,edited_at=?,revision=revision+1,text_revision=text_revision+?
                WHERE pk=? AND revision=? RETURNING revision,text_revision`,
				p.Title, p.Subtitle, titleKey, p.PublishedAt.UnixMilli(), p.ArchivedAt.UnixMilli(),
				p.bodyJSON, p.Language, p.LocalModified, p.EditedAt.UnixMilli(), textChanged, p.pk, in.Revision).
				Scan(&p.Revision, &p.TextRevision)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrConflict
			}
			if err != nil {
				return err
			}
		}
		if textChanged {
			_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO fts_posts(rowid,title,body,notes)
                VALUES(?,?,?,COALESCE((SELECT notes FROM fts_posts WHERE rowid=?),''))`,
				p.pk, titleText, bodyText, p.pk)
			if err != nil {
				return err
			}
		}
		return p.neighbors(ctx, tx)
	})
	if err != nil {
		return Post{}, err
	}
	s.changed([]string{p.AuthorID}, []string{p.ID})
	return p.Post, nil
}
