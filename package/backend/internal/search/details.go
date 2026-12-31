package search

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"postpock/internal/content"
	"postpock/internal/filestore"
	"postpock/internal/library"
)

type PostHit struct {
	DatabaseID  string `json:"databaseId,omitempty"`
	rank        fieldMask
	ID          string    `json:"id"`
	PlatformID  string    `json:"platformId"`
	AuthorID    string    `json:"authorId"`
	AuthorName  string    `json:"authorName"`
	PublishedAt time.Time `json:"publishedAt"`
	CoverID     *string   `json:"coverId"`
	Fields      []string  `json:"fields"`
	Title       Highlight `json:"title"`
	Excerpt     Highlight `json:"excerpt"`
	Files       []FileHit `json:"files"`
	Notes       []NoteHit `json:"notes"`
}

type FileHit struct {
	ID      string     `json:"id"`
	Kind    string     `json:"kind"`
	Name    Highlight  `json:"name"`
	Excerpt *Highlight `json:"excerpt"`
}

type NoteHit struct {
	FileID       string    `json:"fileId"`
	FileKind     string    `json:"fileKind"`
	Position     int       `json:"position"`
	AtMS         *int64    `json:"atMs"`
	ThumbnailURL string    `json:"thumbnailUrl,omitempty"`
	Excerpt      Highlight `json:"excerpt"`
}

// Decode original blocks only for the first page, after scoring the
// normalized index. All reads share the snapshot used for the count.
func (q Words) details(ctx context.Context, tx *sql.Tx, hit postMatch) (PostHit, error) {
	p := PostHit{rank: hit.fields, Files: []FileHit{}, Notes: []NoteHit{}, PublishedAt: time.UnixMilli(hit.published)}
	var title, subtitle string
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT p.id,a.id,a.name,l.id,p.title,p.subtitle,p.body,`+library.PostCoverSQL+`
        FROM posts p JOIN authors a ON a.pk=p.author_id JOIN platforms l ON l.pk=a.platform_id WHERE p.pk=?`, hit.pk).
		Scan(&p.ID, &p.AuthorID, &p.AuthorName, &p.PlatformID, &title, &subtitle, &raw, &p.CoverID)
	if err != nil {
		return p, err
	}
	var body content.Body
	if err := json.Unmarshal(raw, &body); err != nil {
		return p, err
	}
	for i, name := range fieldNames {
		if hit.fields&(titleField>>i) != 0 {
			p.Fields = append(p.Fields, name)
		}
	}
	terms := func(field fieldMask) []string {
		if hit.fields&field == 0 {
			return nil
		}
		return q.terms
	}
	if subtitle != "" {
		title += " " + subtitle
	}
	p.Title = highlight(title, terms(titleField), false)
	p.Excerpt = highlight(body.Text(), terms(bodyField), true)
	if hit.fields&(fileField|imageField) != 0 {
		if err := q.fileHits(ctx, tx, hit, &p); err != nil {
			return p, err
		}
	}
	if hit.fields&notesField != 0 {
		notes, err := q.noteHits(ctx, tx, "f.post_id=?", hit.pk)
		if err != nil {
			return p, err
		}
		p.Notes = append(p.Notes, notes...)
	}
	return p, nil
}

func (q Words) fileHits(ctx context.Context, tx *sql.Tx, hit postMatch, p *PostHit) error {
	rows, err := tx.QueryContext(ctx, `SELECT f.id,f.kind,f.role,f.name,f.extension,f.alt,coalesce(t.text,'')
        FROM files f LEFT JOIN file_texts t ON t.file_id=f.pk
        WHERE f.post_id=? ORDER BY f.position`, hit.pk)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var file filestore.File
		var role, alt, doc string
		if err := rows.Scan(&file.ID, &file.Kind, &role, &file.Name, &file.Extension, &alt, &doc); err != nil {
			return err
		}
		attachment := role == "attachment" && hit.fields&fileField != 0
		if !attachment && !(file.Kind == "image" && hit.fields&imageField != 0) {
			continue
		}
		name := strings.TrimSpace(file.Filename() + " " + alt)
		f := FileHit{ID: file.ID, Kind: file.Kind, Name: highlight(name, q.terms, false)}
		if attachment && doc != "" {
			text := highlight(doc, q.terms, true)
			if len(text.Ranges) > 0 {
				f.Excerpt = &text
			}
		}
		if len(f.Name.Ranges) > 0 || f.Excerpt != nil {
			p.Files = append(p.Files, f)
		}
	}
	return rows.Err()
}

// noteHits returns the notes with any of the words, in the order of the post.
// A frame that has yet to be indexed leaves only the time of the note.
func (q Words) noteHits(ctx context.Context, tx *sql.Tx, where string, key int64) ([]NoteHit, error) {
	rows, err := tx.QueryContext(ctx, `SELECT f.id,f.kind,n.position,json_extract(n.data,'$.atMs'),
        coalesce(json_extract(n.data,'$.title'),''),json_extract(n.data,'$.text'),`+hasFrameSQL+`
        FROM files f JOIN notes n ON n.file_id=f.pk WHERE `+where+` ORDER BY f.position,n.position`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []NoteHit
	for rows.Next() {
		var n NoteHit
		var note library.Note
		var hasFrame bool
		if err := rows.Scan(&n.FileID, &n.FileKind, &n.Position, &n.AtMS, &note.Title, &note.Text, &hasFrame); err != nil {
			return nil, err
		}
		n.Excerpt = highlight(note.PlainText(), q.terms, true)
		if len(n.Excerpt.Ranges) > 0 {
			n.ThumbnailURL = noteFrame(q.databaseID, n.FileID, n.AtMS, hasFrame).ThumbnailURL
			hits = append(hits, n)
		}
	}
	return hits, rows.Err()
}

// Selects whether the frame at the time of note n is stored.
const hasFrameSQL = `EXISTS(SELECT 1 FROM image_sources i WHERE i.file_id=n.file_id AND i.at_ms=json_extract(n.data,'$.atMs'))`
