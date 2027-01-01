package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"postpock/internal/filestore"
)

type ImportTarget struct {
	PlatformID, AuthorID, KeyID string
	// References to existing posts, excluding links within this import.
	Existing []string
}

// A queued import can outlive a change of platform, key or author scope.
// Repeat the check inside the transaction that creates each post.
func (s *Service) CheckImport(ctx context.Context, tx *sql.Tx, d ImportTarget) error {
	var platform string
	err := tx.QueryRowContext(ctx, `SELECT p.id FROM authors a JOIN platforms p ON p.pk=a.platform_id WHERE a.id=?`, d.AuthorID).Scan(&platform)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if platform != d.PlatformID {
		return invalid("platformId")
	}
	if d.KeyID == "" {
		return nil
	}
	authors := []string{d.AuthorID}
	if len(d.Existing) > 0 {
		ids, err := json.Marshal(d.Existing)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT a.id FROM json_each(?) j LEFT JOIN posts p ON p.id=j.value
     LEFT JOIN authors a ON a.pk=p.author_id`, string(ids))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id sql.NullString
			if err := rows.Scan(&id); err != nil {
				return err
			}
			if !id.Valid {
				return ErrNotFound
			}
			if id.String != d.AuthorID {
				authors = append(authors, id.String)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return s.CheckMCP(ctx, tx, d.KeyID, authors, "post.create")
}

// Preserve the source address for re-export without claiming the platform's
// remote ID or changing the list of its author's posts.
func (s *Service) PrepareImport(ctx context.Context, id string, d ImportTarget, input NewPost, sourceURL string, files []filestore.File) (*Edit, error) {
	if !website(sourceURL) {
		return nil, invalid("sourceUrl")
	}
	e, err := s.PreparePost(ctx, id, d.AuthorID, input.Patch(), files)
	if err != nil {
		return nil, err
	}
	e.post.SourceURL = optionalText(sourceURL)
	e.importTarget = &d
	return e, nil
}
