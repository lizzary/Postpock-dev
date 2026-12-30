package library

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"postpock/internal/content"
	"postpock/internal/filestore"
)

type NewPost struct {
	Title       string       `json:"title"`
	Subtitle    string       `json:"subtitle"`
	PublishedAt *time.Time   `json:"publishedAt"`
	ArchivedAt  *time.Time   `json:"archivedAt"`
	Body        content.Body `json:"body"`
	CoverID     string       `json:"coverId"`
}

type PostPatch struct {
	Revision    int64         `json:"revision"`
	Title       *string       `json:"title"`
	Subtitle    *string       `json:"subtitle"`
	PublishedAt *time.Time    `json:"publishedAt"`
	ArchivedAt  *time.Time    `json:"archivedAt"`
	Body        *content.Body `json:"body"`
	CoverID     *string       `json:"coverId"`
}

func (in NewPost) Patch() PostPatch {
	if in.Body == nil {
		in.Body = content.Body{}
	}
	now := time.Now()
	if in.PublishedAt == nil {
		in.PublishedAt = &now
	}
	if in.ArchivedAt == nil {
		in.ArchivedAt = &now
	}
	return PostPatch{Title: &in.Title, Subtitle: &in.Subtitle, PublishedAt: in.PublishedAt, ArchivedAt: in.ArchivedAt, Body: &in.Body, CoverID: &in.CoverID}
}

type Edit struct {
	post        postRow
	previous    map[string]File
	removed     []filestore.File
	bodyFiles   map[string]bool
	textChanged bool
	Documents   map[string]*filestore.Document
	// WriteIndex publishes results prepared from staged files inside SavePost.
	WriteIndex     func(context.Context, *sql.Tx) error
	RetryTextIndex bool
	source         *Source
	importTarget   *ImportTarget
}

func (e *Edit) AuthorID() string { return e.post.AuthorID }

// IndexPost returns the proposed content and the text revision expected at
// commit. Concurrent author and note changes can advance it independently.
func (e *Edit) IndexPost() Post {
	p := e.post.Post
	if e.textChanged {
		p.TextRevision++
	}
	return p
}

// PreparePost freezes a validated edit before a background worker starts.
// The revision in this snapshot is checked again by the write transaction.
func (s *Service) PreparePost(ctx context.Context, id, author string, in PostPatch, added []filestore.File) (*Edit, error) {
	return s.preparePost(ctx, id, author, in, added, nil)
}

func (s *Service) preparePost(ctx context.Context, id, author string, in PostPatch, added []filestore.File, source *Source) (*Edit, error) {
	e := &Edit{previous: map[string]File{}, bodyFiles: map[string]bool{}, Documents: map[string]*filestore.Document{}}
	p := &e.post
	if author != "" {
		p.ID, p.AuthorID = id, author
		if in.Body == nil || in.PublishedAt == nil || in.ArchivedAt == nil || in.Revision != 0 {
			return nil, invalid("body")
		}
	} else {
		if source == nil && in.Revision < 1 {
			return nil, invalid("revision")
		}
		if in == (PostPatch{Revision: in.Revision}) {
			return nil, invalid("body")
		}
		err := s.db.Read(ctx, func(tx *sql.Tx) error {
			var err error
			*p, err = readPost(ctx, tx, id)
			return err
		})
		if err != nil {
			return nil, err
		}
		if source != nil {
			if p.LocalModified && !source.Overwrite {
				return nil, ErrKeepLocal
			}
		} else {
			if p.Revision != in.Revision {
				return nil, ErrConflict
			}
			edited := time.UnixMilli(s.now().UnixMilli())
			p.EditedAt = &edited
		}
	}
	for _, f := range p.Files {
		e.previous[f.ID] = f
		e.bodyFiles[f.ID] = true
	}
	for _, f := range added {
		e.bodyFiles[f.ID] = true
	}
	oldTitle, oldSubtitle, oldBody := p.Title, p.Subtitle, p.bodyJSON
	if err := p.apply(in, e.bodyFiles); err != nil {
		return nil, err
	}
	e.textChanged = oldTitle != p.Title || oldSubtitle != p.Subtitle || oldBody != p.bodyJSON
	if in.Body != nil || in.CoverID != nil {
		if err := e.arrange(added); err != nil {
			return nil, err
		}
	}
	return e, nil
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
		p.Body = withPlatformLinks(*in.Body)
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
	if in.CoverID != nil {
		p.explicitCover = *in.CoverID
	}
	p.ExplicitCoverID = optionalText(p.explicitCover)
	if p.fingerprint != nil {
		original := content.Original{Title: p.Title, Subtitle: p.Subtitle, PublishedAt: p.PublishedAt.UnixMilli(), CoverID: p.explicitCover, Body: p.bodyJSON}
		p.LocalModified = original.Fingerprint() != *p.fingerprint
	}
	return nil
}

func (s *Service) SavePost(ctx context.Context, e *Edit, receipt string) (Post, error) {
	// 正文转换、规范化和指纹计算在写事务外做。写回时再次核对修订号。
	p := &e.post
	textChanged := e.textChanged
	var titleText, bodyText string
	if textChanged {
		titleText = content.Normalize(p.Title + " " + p.Subtitle)
		bodyText = content.Normalize(p.Body.Text())
		p.Language = content.Language(titleText + " " + bodyText)
	}
	if err := s.prepareLinks(ctx, p); err != nil {
		return Post{}, err
	}
	titleKey := content.TitleKey(p.Title)
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		if e.importTarget != nil {
			if err := s.CheckImport(ctx, tx, *e.importTarget); err != nil {
				return err
			}
		}
		if e.source != nil {
			if err := e.checkSource(ctx, tx); err != nil {
				return err
			}
		}
		if p.pk == 0 {
			err := tx.QueryRowContext(ctx, `INSERT INTO posts
                (id,author_id,title,subtitle,title_key,published_at,archived_at,body,language,cover_id,source_url)
                SELECT ?,pk,?,?,?,?,?,?,?,?,? FROM authors WHERE id=?
                RETURNING pk,revision,text_revision`,
				p.ID, p.Title, p.Subtitle, titleKey, p.PublishedAt.UnixMilli(), p.ArchivedAt.UnixMilli(),
				p.bodyJSON, p.Language, p.ExplicitCoverID, p.SourceURL, p.AuthorID).Scan(&p.pk, &p.Revision, &p.TextRevision)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		} else {
			// 作者改名只会递增文字修订号，所以在数据库内累加，不能直接覆盖。
			err := tx.QueryRowContext(ctx, `UPDATE posts SET title=?,subtitle=?,title_key=?,published_at=?,archived_at=?,
                body=?,language=?,local_modified=?,edited_at=?,cover_id=?,revision=revision+1,text_revision=text_revision+?
                WHERE pk=? AND revision=? RETURNING revision,text_revision`,
				p.Title, p.Subtitle, titleKey, p.PublishedAt.UnixMilli(), p.ArchivedAt.UnixMilli(),
				p.bodyJSON, p.Language, p.LocalModified, editedMillis(p.EditedAt), p.ExplicitCoverID, textChanged, p.pk, p.Revision).
				Scan(&p.Revision, &p.TextRevision)
			if errors.Is(err, sql.ErrNoRows) {
				var exists bool
				if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM posts WHERE pk=?)", p.pk).Scan(&exists); err != nil {
					return err
				}
				if !exists {
					return ErrNotFound
				}
				return ErrConflict
			}
			if err != nil {
				return err
			}
		}
		if err := e.writeFiles(ctx, tx); err != nil {
			return err
		}
		if e.source != nil {
			if err := e.writeSource(ctx, tx); err != nil {
				return err
			}
		}
		if receipt != "" {
			if _, err := tx.ExecContext(ctx, "INSERT INTO app_state(key,value) VALUES(?,?)", "ingest:"+receipt, p.ID); err != nil {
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
		if e.WriteIndex != nil {
			if err := e.WriteIndex(ctx, tx); err != nil {
				return err
			}
		}
		return p.neighbors(ctx, tx)
	})
	if err != nil {
		return Post{}, err
	}
	s.changed([]string{p.AuthorID}, []string{p.ID})
	if p.RemoteID != nil || e.source != nil {
		s.checklistChanged([]string{p.AuthorID}, []string{p.ID})
	}
	s.removeFiles(p.AuthorID, p.ID, e.removed)
	return p.Post, nil
}
