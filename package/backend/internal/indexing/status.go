package indexing

import (
	"context"
	"database/sql"
	"time"

	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/models"
)

const (
	none    = "none"
	queued  = "queued"
	stale   = "stale"
	failed  = "failed"
	indexed = "indexed"
	partial = "partial"
)

type Stats struct {
	Total         int        `json:"total"`
	Indexed       int        `json:"indexed"`
	Unindexed     int        `json:"unindexed"`
	Files         int        `json:"files"`
	IndexedFiles  int        `json:"indexedFiles"`
	Pending       int        `json:"pending"`
	LastIndexedAt *time.Time `json:"lastIndexedAt"`
}

type Entry struct {
	Status   string `json:"status"`
	Model    string `json:"model,omitempty"`
	Reason   string `json:"reason,omitempty"`
	revision int64
}

type Post struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	PlatformID   string    `json:"platformId"`
	AuthorID     string    `json:"authorId"`
	Author       string    `json:"author"`
	PublishedAt  time.Time `json:"publishedAt"`
	Status       string    `json:"status"`
	Text         Entry     `json:"text"`
	Files        int       `json:"files"`
	IndexedFiles int       `json:"indexedFiles"`
}

type File struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Role  string `json:"role"`
	Index string `json:"index,omitempty"`
	Noted bool   `json:"noted"`
	Entry
}

type selection struct {
	text, image models.Spec
}

func (s *Service) current() selection {
	return selection{s.models.Current("text"), s.models.Current("image")}
}

func (c selection) spec(kind string) models.Spec {
	if kind == "image" {
		return c.image
	}
	return c.text
}

const isPicture = "f.kind='image' AND f.role IN ('image','cover','attachment')"

// Coverage counts the article itself, independently of its files. Outstanding
// work excludes failures and types for which no model is available.
func (s *Service) Stats(ctx context.Context) (Stats, error) {
	var out Stats
	c := s.current()
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var last sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT count(*),
   count(*) FILTER(WHERE e.status='indexed' AND e.model=?1 AND e.text_revision=p.text_revision),
   count(*) FILTER(WHERE e.pk IS NULL),
   count(*) FILTER(WHERE ?1<>'' AND (e.pk IS NULL OR e.status<>'failed' AND (e.model<>?1 OR e.text_revision<>p.text_revision))),
   (SELECT value FROM app_state WHERE key='lastIndexedAt')
   FROM posts p LEFT JOIN index_entries e ON e.post_id=p.pk AND e.file_id IS NULL`, c.text.ID).
			Scan(&out.Total, &out.Indexed, &out.Unindexed, &out.Pending, &last); err != nil {
			return err
		}
		if last.Valid {
			out.LastIndexedAt = new(time.UnixMilli(last.Int64))
		}
		var pending int
		err := tx.QueryRowContext(ctx, `SELECT count(*),
   count(*) FILTER(WHERE status='indexed' AND model=selected AND text_revision=1),
   count(*) FILTER(WHERE selected<>'' AND (status IS NULL OR status<>'failed' AND (model<>selected OR text_revision<>1)))
   FROM (SELECT e.status,e.model,e.text_revision,CASE WHEN d.file_id IS NULL THEN ?2 ELSE ?1 END AS selected
   FROM files f LEFT JOIN file_texts d ON d.file_id=f.pk LEFT JOIN index_entries e ON e.file_id=f.pk
   WHERE f.post_id IS NOT NULL AND (d.file_id IS NOT NULL OR `+isPicture+`))`, c.text.ID, c.image.ID).
			Scan(&out.Files, &out.IndexedFiles, &pending)
		out.Pending += pending
		return err
	})
	return out, err
}

func (e *Entry) resolve(isQueued bool, spec models.Spec, revision int64) {
	switch {
	case isQueued:
		e.Status = queued
	case e.Status == failed, e.Status == none:
	case e.Model != spec.ID || e.revision != revision:
		e.Status = stale
	}
}

func (p *Post) include(f File) {
	if f.Index == "" {
		return
	}
	p.Files++
	switch f.Status {
	case indexed:
		p.IndexedFiles++
	case queued:
		p.Status = queued
	case stale:
		if p.Status != queued && p.Status != none {
			p.Status = stale
		}
	case failed:
		if p.Status == partial || p.Status == indexed {
			p.Status = failed
		}
	case none:
		if p.Status == indexed {
			p.Status = partial
		}
	}
}

type article struct {
	Post
	files []File
}

const entryFields = "coalesce(e.status,'none'),coalesce(e.model,''),coalesce(e.reason,''),coalesce(e.text_revision,0)"
const owners = " FROM posts p JOIN authors a ON a.pk=p.author_id JOIN platforms pl ON pl.pk=a.platform_id "

// Both lists and task selection use the same snapshot and support rules.
// The summaries omit file details; a task keeps them only until submitted.
func (s *Service) read(ctx context.Context, c selection, details bool, where string, args ...any) ([]article, error) {
	out := []article{}
	byID := make(map[string]int)
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT p.id,p.title,pl.id,a.id,a.name,p.published_at,p.text_revision,`+entryFields+owners+
			"LEFT JOIN index_entries e ON e.post_id=p.pk AND e.file_id IS NULL "+where+" ORDER BY p.published_at DESC,p.id", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a article
			var published, revision int64
			if err := rows.Scan(&a.ID, &a.Title, &a.PlatformID, &a.AuthorID, &a.Author, &published, &revision,
				&a.Text.Status, &a.Text.Model, &a.Text.Reason, &a.Text.revision); err != nil {
				return err
			}
			a.PublishedAt = time.UnixMilli(published)
			a.Text.resolve(s.Queued(a.ID), c.text, revision)
			a.Status = a.Text.Status
			byID[a.ID] = len(out)
			out = append(out, a)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(out) == 0 {
			return nil
		}
		files, err := tx.QueryContext(ctx, `SELECT p.id,f.id,f.name,f.extension,f.kind,f.role,
   CASE WHEN `+isPicture+` THEN 'image' WHEN d.file_id IS NOT NULL THEN 'text' ELSE '' END,
   EXISTS(SELECT 1 FROM notes WHERE file_id=f.pk),`+entryFields+owners+
			`JOIN files f ON f.post_id=p.pk LEFT JOIN file_texts d ON d.file_id=f.pk
    LEFT JOIN index_entries e ON e.file_id=f.pk `+where+" ORDER BY f.post_id,f.position", args...)
		if err != nil {
			return err
		}
		defer files.Close()
		for files.Next() {
			var id string
			var name filestore.File
			var f File
			if err := files.Scan(&id, &f.ID, &name.Name, &name.Extension, &f.Kind, &f.Role, &f.Index, &f.Noted, &f.Status, &f.Model, &f.Reason, &f.revision); err != nil {
				return err
			}
			f.resolve(s.Queued(f.ID), c.spec(f.Index), 1)
			a := &out[byID[id]]
			a.include(f)
			if details {
				f.Name = name.Filename()
				a.files = append(a.files, f)
			}
		}
		return files.Err()
	})
	return out, err
}

func (s *Service) Posts(ctx context.Context, platform, author string) ([]Post, error) {
	rows, err := s.read(ctx, s.current(), false, "WHERE (?1='' OR pl.id=?1) AND (?2='' OR a.id=?2)", platform, author)
	if err != nil {
		return nil, err
	}
	posts := make([]Post, len(rows))
	for i := range rows {
		posts[i] = rows[i].Post
	}
	return posts, nil
}

func (s *Service) Files(ctx context.Context, post string) ([]File, error) {
	rows, err := s.read(ctx, s.current(), true, "WHERE p.id=?", post)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, library.ErrNotFound
	}
	if rows[0].files == nil {
		return []File{}, nil
	}
	return rows[0].files, nil
}
