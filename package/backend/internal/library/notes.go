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
)

// Coordinates and pen width are relative to the original image.
type Stroke struct {
	Width  float64      `json:"width"`
	Color  string       `json:"color,omitempty"`
	Points [][2]float64 `json:"points"`
}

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
	if (n.X == nil) != (n.Y == nil) || n.X != nil && (*n.X < 0 || *n.X > 1 || *n.Y < 0 || *n.Y > 1) {
		return invalid("notes")
	}
	for _, stroke := range n.Strokes {
		if stroke.Width <= 0 || stroke.Width > 1 || len(stroke.Points) == 0 || stroke.Color != "" && !hexColor.MatchString(stroke.Color) {
			return invalid("notes.strokes")
		}
		for _, p := range stroke.Points {
			if p[0] < 0 || p[0] > 1 || p[1] < 0 || p[1] > 1 {
				return invalid("notes.strokes.points")
			}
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
	var authorID, postID string
	var changed bool
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		// The original is immutable, but an edit can remove it or change its role.
		var file, post int64
		err := tx.QueryRowContext(ctx, `SELECT f.pk,p.pk,p.id,a.id,
            (SELECT json_group_array(json(data) ORDER BY position) FROM notes WHERE file_id=f.pk)<>?
            FROM files f JOIN posts p ON p.pk=f.post_id JOIN authors a ON a.pk=p.author_id
            WHERE f.id=? AND `+MediaFileSQL, string(data), id).Scan(&file, &post, &postID, &authorID, &changed)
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
		if _, err := tx.ExecContext(ctx, "UPDATE posts SET text_revision=text_revision+1 WHERE pk=?", post); err != nil {
			return err
		}
		_, err = refreshNoteText(ctx, tx, post)
		return err
	})
	if err == nil && changed {
		s.changed([]string{authorID}, []string{postID})
	}
	return notes, err
}

// File edits and note edits share the same ordering and FTS representation.
// Project only text, since a drawing can be much larger than its caption.
func refreshNoteText(ctx context.Context, tx *sql.Tx, post int64) (bool, error) {
	var text string
	err := tx.QueryRowContext(ctx, `SELECT coalesce(group_concat(
        coalesce(json_extract(n.data,'$.title'),'') || ' ' || json_extract(n.data,'$.text'),
        ' ' ORDER BY f.position,n.position),'')
        FROM files f JOIN notes n ON n.file_id=f.pk WHERE f.post_id=?`, post).Scan(&text)
	if err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, "UPDATE fts_posts SET notes=?1 WHERE rowid=?2 AND notes<>?1", content.Normalize(text), post)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}
