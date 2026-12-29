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
func (d ImportTarget) Check(ctx context.Context, tx *sql.Tx) error {
	var platform string
	err := tx.QueryRowContext(ctx, `SELECT p.id FROM authors a JOIN platforms p ON p.pk=a.platform_id
		WHERE a.id=? AND (?='' OR EXISTS (
			SELECT 1 FROM mcp_keys k JOIN mcp_key_authors m ON m.key_id=k.pk
			WHERE k.id=? AND m.author_id=a.pk AND EXISTS (
				SELECT 1 FROM json_each(k.permissions) WHERE value='post.create')))`,
		d.AuthorID, d.KeyID, d.KeyID).Scan(&platform)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if platform != d.PlatformID {
		return invalid("platformId")
	}
	if d.KeyID != "" && len(d.Existing) != 0 {
		ids, err := json.Marshal(d.Existing)
		if err != nil {
			return err
		}
		var denied bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT value FROM json_each(?) EXCEPT SELECT id FROM posts WHERE author_id IN (`+KeyAuthorsSQL+`))`,
			string(ids), d.KeyID).Scan(&denied)
		if err != nil {
			return err
		}
		if denied {
			return ErrNotFound
		}
	}
	return nil
}

// Preserve the source address for re-export without claiming the platform's
// remote ID or changing its sync checklist.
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
