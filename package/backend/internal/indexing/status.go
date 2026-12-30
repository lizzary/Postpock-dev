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
	ID              string    `json:"id"`
	DatabaseID      string    `json:"databaseId,omitempty"`
	LocalPlatformID string    `json:"localPlatformId,omitempty"`
	Title           string    `json:"title"`
	PlatformID      string    `json:"platformId"`
	AuthorID        string    `json:"authorId"`
	Author          string    `json:"author"`
	PublishedAt     time.Time `json:"publishedAt"`
	Status          string    `json:"status"`
	Text            Entry     `json:"text"`
	Files           int       `json:"files"`
	IndexedFiles    int       `json:"indexedFiles"`
	Parts           *Parts    `json:"parts,omitempty"`
}

// Parts is the compact selection list. Names, sizes and failure diagnostics
// are only needed when the reader opens one article's file tray.
type Parts struct {
	CoverID string `json:"coverId,omitempty"`
	Notes   int    `json:"notes"`
	Others  int    `json:"others"`
	Files   []Part `json:"files"`
}

type Part struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

type File struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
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

type readMode int

const (
	summary readMode = iota
	selectionList
	fileDetails
)

// Both lists and task selection use the same snapshot and support rules.
// The summaries omit file details; a task keeps them only until submitted.
func (s *Service) read(ctx context.Context, c selection, mode readMode, where string, args ...any) ([]article, error) {
	out := []article{}
	byID := make(map[string]int)
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT p.id,p.title,pl.id,a.id,a.name,p.published_at,p.text_revision,coalesce(p.cover_id,''),`+entryFields+owners+
			"LEFT JOIN index_entries e ON e.post_id=p.pk AND e.file_id IS NULL "+where+" ORDER BY p.published_at DESC,p.id", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a article
			var published, revision int64
			var cover string
			if err := rows.Scan(&a.ID, &a.Title, &a.PlatformID, &a.AuthorID, &a.Author, &published, &revision, &cover,
				&a.Text.Status, &a.Text.Model, &a.Text.Reason, &a.Text.revision); err != nil {
				return err
			}
			if mode == selectionList {
				a.Parts = &Parts{CoverID: cover, Files: []Part{}}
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
		files, err := tx.QueryContext(ctx, `SELECT p.id,f.id,f.name,f.extension,f.size,f.kind,f.role,
   CASE WHEN `+isPicture+` THEN 'image' WHEN d.file_id IS NOT NULL THEN 'text' ELSE '' END,
   (SELECT count(*) FROM notes WHERE file_id=f.pk),`+entryFields+owners+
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
			var notes int
			if err := files.Scan(&id, &f.ID, &name.Name, &name.Extension, &f.Size, &f.Kind, &f.Role, &f.Index, &notes, &f.Status, &f.Model, &f.Reason, &f.revision); err != nil {
				return err
			}
			f.Noted = notes > 0
			f.resolve(s.Queued(f.ID), c.spec(f.Index), 1)
			a := &out[byID[id]]
			a.include(f)
			switch mode {
			case selectionList:
				p := a.Parts
				p.Notes += notes
				// Match library.PostCoverSQL using the rows already in file order.
				if p.CoverID == "" && f.Role == "image" {
					p.CoverID = f.ID
				}
				if f.Index == "" {
					p.Others++
				} else {
					p.Files = append(p.Files, Part{ID: f.ID, Kind: f.Index, Status: f.Status})
				}
			case fileDetails:
				f.Name = name.Filename()
				a.files = append(a.files, f)
			}
		}
		return files.Err()
	})
	return out, err
}

func (s *Service) Posts(ctx context.Context, platform, author string, withParts bool) ([]Post, error) {
	mode := summary
	if withParts {
		mode = selectionList
	}
	rows, err := s.read(ctx, s.current(), mode, "WHERE (?1='' OR pl.id=?1) AND (?2='' OR a.id=?2)", platform, author)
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
	rows, err := s.read(ctx, s.current(), fileDetails, "WHERE p.id=?", post)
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
