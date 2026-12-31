package library

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"postpock/internal/content"
	"postpock/internal/store"
)

// HasNoteTextSQL excludes drawing-only annotations from text indexing.
const HasNoteTextSQL = `EXISTS(SELECT 1 FROM notes WHERE file_id=f.pk
	AND (json_extract(data,'$.text')<>'' OR json_extract(data,'$.title')<>''))`

// Coordinates and pen width are relative to the original image. A point below
// 0 or above 1 lies beside it: a stroke can cross its border.
type Stroke struct {
	Width  float64      `json:"width"`
	Color  string       `json:"color,omitempty"`
	Points [][2]float64 `json:"points"`
}

// X and Y are where the text box of a drawn note begins. Like the points of a
// stroke they may lie outside the image, since that is where boxes have room.
type Note struct {
	Text    string   `json:"text"`
	Title   string   `json:"title,omitempty"`
	AtMS    *int64   `json:"atMs,omitempty"`
	X       *float64 `json:"x,omitempty"`
	Y       *float64 `json:"y,omitempty"`
	Strokes []Stroke `json:"strokes,omitempty"`
}

func (n Note) PlainText() string { return strings.TrimSpace(n.Title + " " + n.Text) }

func (n Note) validateImage() error {
	if n.AtMS != nil || n.Title != "" || utf8.RuneCountInString(n.Text) > 200 {
		return invalid("notes")
	}
	if (n.X == nil) != (n.Y == nil) {
		return invalid("notes")
	}
	for _, stroke := range n.Strokes {
		if stroke.Width <= 0 || stroke.Width > 1 || len(stroke.Points) == 0 || stroke.Color != "" && !hexColor.MatchString(stroke.Color) {
			return invalid("notes.strokes")
		}
	}
	return nil
}

func cleanNotes(input []Note, kind string, duration int64) ([]Note, error) {
	if input == nil {
		return nil, invalid("notes")
	}
	notes := []Note{}
	boxes := 0
	for _, n := range input {
		n.Text, n.Title = strings.TrimSpace(n.Text), strings.TrimSpace(n.Title)
		if n.Text == "" && n.Title == "" && len(n.Strokes) == 0 {
			continue
		}
		if kind == "image" {
			if err := n.validateImage(); err != nil {
				return nil, err
			}
			if n.Text != "" {
				boxes++
			}
			if boxes > 20 {
				return nil, invalid("notes")
			}
		} else {
			if n.X != nil || n.Y != nil || len(n.Strokes) != 0 || utf8.RuneCountInString(n.Title) > 60 || utf8.RuneCountInString(n.Text) > 1000 {
				return nil, invalid("notes")
			}
			if n.AtMS == nil || *n.AtMS < 0 || duration > 0 && *n.AtMS > duration {
				return nil, invalid("notes.atMs")
			}
		}
		notes = append(notes, n)
	}
	if kind != "image" {
		slices.SortStableFunc(notes, func(a, b Note) int { return cmp.Compare(*a.AtMS, *b.AtMS) })
	}
	return notes, nil
}

func (s *Service) SaveNotes(ctx context.Context, id string, input []Note) ([]Note, error) {
	var kind string
	var duration int64
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT f.kind,coalesce(f.duration_ms,0) FROM files f WHERE f.id=? AND "+MediaFileSQL, id).Scan(&kind, &duration)
	})
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	notes, err := cleanNotes(input, kind, duration)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(notes)
	if err != nil {
		return nil, err
	}
	var plain strings.Builder
	for _, n := range notes {
		plain.WriteString(n.PlainText())
		plain.WriteByte(' ')
	}
	text := content.Normalize(plain.String())
	var authorID, postID string
	var changed bool
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		// The original is immutable, but an edit can remove it or change its role.
		var file int64
		err := tx.QueryRowContext(ctx, `SELECT f.pk,p.id,a.id,
            (SELECT json_group_array(json(data) ORDER BY position) FROM notes WHERE file_id=f.pk)<>?
            FROM files f JOIN posts p ON p.pk=f.post_id JOIN authors a ON a.pk=p.author_id
            WHERE f.id=? AND `+MediaFileSQL, string(data), id).Scan(&file, &postID, &authorID, &changed)
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		if err != nil || !changed {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM notes WHERE file_id=?", file); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO notes(file_id,position,data)
            SELECT ?,key+1,value FROM json_each(?)`, file, string(data)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE files SET note_revision=note_revision+1 WHERE pk=?", file); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE fts_files SET notes=? WHERE rowid=?", text, file); err != nil {
			return err
		}
		// A file without any note text will no longer be scheduled for text indexing.
		if text == "" {
			if _, err := tx.ExecContext(ctx, "DELETE FROM text_chunks WHERE file_id=? AND field=?", file, store.FieldNote); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM index_entries WHERE file_id=? AND kind='text'", file); err != nil {
				return err
			}
		}
		if kind == "video" {
			return pruneVideoFrames(ctx, tx, file)
		}
		return nil
	})
	if err == nil && changed {
		s.changed([]string{authorID}, []string{postID})
	}
	return notes, err
}

// A timestamp can be shared by several notes. Keep its thumbnail and
// vector until the last referencing note disappears, and keep the cover.
func pruneVideoFrames(ctx context.Context, tx *sql.Tx, file int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM image_sources WHERE file_id=?1 AND at_ms>=0
		AND at_ms NOT IN (SELECT json_extract(data,'$.atMs') FROM notes WHERE file_id=?1)`, file); err != nil {
		return err
	}
	// Changing just the wording or removing timestamps requires no new frames.
	_, err := tx.ExecContext(ctx, `UPDATE index_entries SET text_revision=(SELECT note_revision FROM files WHERE pk=?1)
		WHERE file_id=?1 AND kind='image' AND status='indexed' AND NOT EXISTS (
			SELECT 1 FROM notes n WHERE n.file_id=?1 AND NOT EXISTS (
				SELECT 1 FROM image_sources i WHERE i.file_id=?1 AND i.at_ms=json_extract(n.data,'$.atMs')))`, file)
	return err
}
