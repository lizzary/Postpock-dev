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
	Waiting       int        `json:"waiting"`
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
	Others  int    `json:"others"`
	Files   []Part `json:"files"`
}

// Part gives the kind of the file and the status of each index it has. A
// noted picture or video has two, which can use different models.
type Part struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Text   string `json:"text,omitempty"`
	Image  string `json:"image,omitempty"`
}

type File struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Kind  string `json:"kind"`
	Role  string `json:"role"`
	Index string `json:"index,omitempty"`
	Notes int    `json:"notes"`
	Text  *Entry `json:"text,omitempty"`
	Image *Entry `json:"image,omitempty"`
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

const isVisual = "(f.kind='image' AND f.role IN ('image','cover','attachment') OR f.kind='video' AND f.role IN ('video','attachment'))"

// Read both entries in one row. A disabled video model contributes no work,
// even if an older image entry remains available for a future switch back.
const hasNoteText = library.HasNoteTextSQL

const fileFields = `f.note_revision, d.file_id IS NOT NULL,
	(SELECT count(*) FROM notes WHERE file_id=f.pk),
	` + hasNoteText + `,
	` + isVisual + `,` + entryFields + `,
	coalesce(i.status,'none'),coalesce(i.model,''),coalesce(i.reason,''),coalesce(i.text_revision,0)`

const fileJoins = ` LEFT JOIN file_texts d ON d.file_id=f.pk
	LEFT JOIN index_entries e ON e.file_id=f.pk AND e.kind='text'
	LEFT JOIN index_entries i ON i.file_id=f.pk AND i.kind='image' `

// A post waits for the automatic rules while the lists show it as "none" or
// "stale": it was never indexed, or it or one of its files needs an update.
// Files that were merely never indexed leave it "partial", which does not
// count. ?1 and ?2 are the text and image model, p and e the post and its entry.
const waitingSQL = `(e.pk IS NULL OR ?1<>'' AND (e.model<>?1 OR e.text_revision<>p.text_revision) OR p.pk IN (
	SELECT f.post_id FROM index_entries i JOIN files f ON f.pk=i.file_id
		WHERE i.kind='text' AND ?1<>'' AND (i.model<>?1 OR i.text_revision<>f.note_revision)
		OR i.kind='image' AND ?2<>'' AND (i.model<>?2 OR i.text_revision<>iif(f.kind='video',f.note_revision,1)) AND ` + isVisual + `
	UNION ALL SELECT f.post_id FROM notes n JOIN files f ON f.pk=n.file_id
		WHERE ?1<>'' AND NOT EXISTS(SELECT 1 FROM index_entries WHERE file_id=f.pk AND kind='text') AND ` + hasNoteText + `
	UNION ALL SELECT f.post_id FROM files f
		WHERE ?2<>'' AND f.kind='video' AND NOT EXISTS(SELECT 1 FROM index_entries WHERE file_id=f.pk AND kind='image') AND ` + isVisual + `))`

const postEntry = " FROM posts p LEFT JOIN index_entries e ON e.post_id=p.pk AND e.file_id IS NULL"

type fileState struct {
	revision                int64
	notes                   int
	document, noted, visual bool
	text, image             Entry
}

func (r *fileState) columns() []any {
	return []any{&r.revision, &r.document, &r.notes, &r.noted, &r.visual,
		&r.text.Status, &r.text.Model, &r.text.Reason, &r.text.revision,
		&r.image.Status, &r.image.Model, &r.image.Reason, &r.image.revision}
}

func (r *fileState) resolve(f *File, c selection, textQueued, imageQueued bool) {
	f.Notes = r.notes
	f.Status = none
	if r.document || r.noted {
		r.text.resolve(textQueued, c.text, r.revision)
		if r.noted && r.text.Status == none && c.text.ID != "" {
			r.text.Status = stale
		}
		f.Text = &r.text
		f.Index, f.Entry = "text", r.text
	}
	if r.visual && (f.Kind != "video" || c.image.ID != "") {
		rev := int64(1)
		if f.Kind == "video" {
			rev = r.revision
		}
		r.image.resolve(imageQueued, c.image, rev)
		if f.Kind == "video" && r.image.Status == none {
			r.image.Status = stale
		}
		f.Image = &r.image
		// An unavailable model cannot make an otherwise current file stale.
		if f.Text == nil || c.image.ID != "" && (c.text.ID == "" || priority(r.image.Status) >= priority(f.Status)) {
			f.Index, f.Entry = "image", r.image
		}
	}
}

func priority(status string) int {
	switch status {
	case queued:
		return 4
	case stale:
		return 3
	case failed:
		return 2
	case none:
		return 1
	default:
		return 0
	}
}

func (s *Service) queues(id string) (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queued[workKey{id, "text"}] != nil, s.queued[workKey{id, "image"}] != nil
}

// ResolveMedia applies the same model and queue rules as the index lists.
func (s *Service) ResolveMedia(item *library.MediaItem) {
	var c selection
	var tq, iq bool
	if s != nil {
		tq, iq = s.queues(item.ID)
		c = s.current()
	}
	r := fileState{revision: item.NoteRevision}
	if e := item.TextIndex; e != nil {
		r.noted, r.text = true, Entry{Status: e.Status, Model: e.Model, Reason: e.Reason, revision: e.Revision}
	}
	if e := item.ImageIndex; e != nil {
		r.visual, r.image = true, Entry{Status: e.Status, Model: e.Model, Reason: e.Reason, revision: e.Revision}
	}
	f := File{Kind: item.Kind}
	r.resolve(&f, c, tq, iq)
	item.IndexStatus = f.Status
	item.TextIndex, item.ImageIndex = f.Text.media(), f.Image.media()
}

func (e *Entry) media() *library.IndexEntry {
	if e == nil {
		return nil
	}
	return &library.IndexEntry{Status: e.Status, Reason: e.Reason}
}

// Coverage counts the article itself, independently of its files. Outstanding
// work excludes failures and types for which no model is available.
func (s *Service) Stats(ctx context.Context) (Stats, error) {
	var out Stats
	c := s.current()
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT count(*),
   count(*) FILTER(WHERE e.status='indexed' AND e.model=?1 AND e.text_revision=p.text_revision),
   count(*) FILTER(WHERE e.pk IS NULL),
   count(*) FILTER(WHERE ?1<>'' AND (e.pk IS NULL OR e.model<>?1 OR e.text_revision<>p.text_revision)),
   count(*) FILTER(WHERE `+waitingSQL+`)`+postEntry, c.text.ID, c.image.ID).
			Scan(&out.Total, &out.Indexed, &out.Unindexed, &out.Pending, &out.Waiting); err != nil {
			return err
		}
		var err error
		out.LastIndexedAt, err = lastIndexed(ctx, tx)
		if err != nil {
			return err
		}
		// Aggregate inside SQLite. Coverage and pending count files once, even
		// when both entries need work. A failed entry is retried automatically
		// only after its model or input revision changes.
		var pending int
		err = tx.QueryRowContext(ctx, `WITH state AS (
			SELECT d.file_id IS NOT NULL OR `+hasNoteText+` AS has_text,
				`+isVisual+` AND (f.kind<>'video' OR ?2<>'') AS has_image,
				CASE WHEN e.model=?1 AND e.text_revision=f.note_revision THEN e.status ELSE 'none' END AS txt,
				CASE WHEN i.model=?2 AND i.text_revision=iif(f.kind='video',f.note_revision,1) THEN i.status ELSE 'none' END AS img
			FROM files f `+fileJoins+` WHERE f.post_id IS NOT NULL
		), applicable AS (
			SELECT txt,img,has_text AND (?1<>'' OR NOT has_image OR ?2='') AS need_text,
				has_image AND (?2<>'' OR NOT has_text) AS need_image
			FROM state WHERE has_text OR has_image
		)
		SELECT count(*),
			count(*) FILTER(WHERE (NOT need_text OR txt='indexed') AND (NOT need_image OR img='indexed')),
			count(*) FILTER(WHERE need_text AND ?1<>'' AND txt='none' OR need_image AND ?2<>'' AND img='none')
		FROM applicable`, c.text.ID, c.image.ID).Scan(&out.Files, &out.IndexedFiles, &pending)
		out.Pending += pending
		return err
	})
	return out, err
}

func lastIndexed(ctx context.Context, tx *sql.Tx) (*time.Time, error) {
	var at sql.NullInt64
	err := tx.QueryRowContext(ctx, "SELECT (SELECT value FROM app_state WHERE key='lastIndexedAt')").Scan(&at)
	if err != nil || !at.Valid {
		return nil, err
	}
	return new(time.UnixMilli(at.Int64)), nil
}

func (e *Entry) resolve(isQueued bool, spec models.Spec, revision int64) {
	switch {
	case isQueued:
		e.Status = queued
	case spec.ID == "":
		// A missing model makes this index unavailable. Keep a usable entry
		// usable and avoid reporting work that cannot be submitted.
	case e.Status == none:
	case e.Model != spec.ID || e.revision != revision:
		e.Status, e.Reason = stale, ""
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
	coverSQL := "''"
	if mode == selectionList {
		coverSQL = "coalesce(" + library.PostCoverSQL + ",'')"
	}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT p.id,p.title,pl.id,a.id,a.name,p.published_at,p.text_revision,`+coverSQL+","+entryFields+owners+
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
   `+fileFields+owners+"JOIN files f ON f.post_id=p.pk "+fileJoins+where+" ORDER BY f.post_id,f.position", args...)
		if err != nil {
			return err
		}
		defer files.Close()
		for files.Next() {
			var id string
			var name filestore.File
			var f File
			var r fileState
			if err := files.Scan(append([]any{&id, &f.ID, &name.Name, &name.Extension, &f.Size, &f.Kind, &f.Role}, r.columns()...)...); err != nil {
				return err
			}
			tq, iq := s.queues(f.ID)
			r.resolve(&f, c, tq, iq)
			a := &out[byID[id]]
			a.include(f)
			switch mode {
			case selectionList:
				p := a.Parts
				if f.Index == "" {
					p.Others++
					continue
				}
				part := Part{ID: f.ID, Kind: f.Kind, Status: f.Status}
				if f.Text != nil {
					part.Text = f.Text.Status
				}
				if f.Image != nil {
					part.Image = f.Image.Status
				}
				p.Files = append(p.Files, part)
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
