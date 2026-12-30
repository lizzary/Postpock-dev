package library

import (
	"context"
	"database/sql"

	"postpock/internal/events"
)

type Impact struct {
	AuthorCount int     `json:"authorCount"`
	PostCount   int     `json:"postCount"`
	HiddenCount int     `json:"hiddenCount"`
	FileCount   int     `json:"fileCount"`
	Bytes       int64   `json:"bytes"`
	Account     *string `json:"account"`
	Restorable  bool    `json:"restorable"`
	Unsaved     int     `json:"unsaved"`
}

// Resolve the target again inside the deletion transaction. A preview cannot
// authorize deleting an author who has since moved to a different platform.
func deletionTarget(ctx context.Context, tx *sql.Tx, kind, id string) (int64, bool, error) {
	var pk int64
	var builtin bool
	var err error
	switch kind {
	case "author":
		err = tx.QueryRowContext(ctx, "SELECT pk FROM authors WHERE id=?", id).Scan(&pk)
	case "platform":
		err = tx.QueryRowContext(ctx, "SELECT pk,builtin FROM platforms WHERE id=?", id).Scan(&pk, &builtin)
	default:
		return 0, false, invalid("kind")
	}
	if err == sql.ErrNoRows {
		return 0, false, ErrNotFound
	}
	return pk, builtin, err
}

func (s *Service) Deletion(ctx context.Context, kind, id string) (Impact, error) {
	var impact Impact
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		pk, _, err := deletionTarget(ctx, tx, kind, id)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `WITH selected AS (
                SELECT pk FROM authors WHERE
                    (?1='author' AND pk=?2) OR (?1='platform' AND platform_id=?2)
            )
            SELECT
                (SELECT count(*) FROM selected),
                (SELECT count(*) FROM posts WHERE author_id IN (SELECT pk FROM selected)),
                (SELECT count(*) FROM posts p WHERE p.author_id IN (SELECT pk FROM selected) AND `+hiddenPostSQL+`),
                (SELECT count(*) FROM files f WHERE f.author_id IN (SELECT pk FROM selected) AND `+ArticleFileSQL+`),
                (SELECT coalesce(sum(size),0) FROM files WHERE author_id IN (SELECT pk FROM selected)),
                (SELECT coalesce(nullif(account->>'name',''),account->>'id') FROM connections
                    WHERE ?1='platform' AND platform_id=?2 AND invalid=0 AND ?3)`, kind, pk, s.db.Primary.Load() == nil).
			Scan(&impact.AuthorCount, &impact.PostCount, &impact.HiddenCount, &impact.FileCount, &impact.Bytes, &impact.Account)
		if err != nil {
			return err
		}
		impact.Unsaved = impact.AuthorCount + impact.PostCount
		if kind == "platform" {
			impact.Unsaved++
		}

		// A page preference or a note can change without a content revision.
		// Compare the same row digests used for the working diff.
		rows, err := tx.QueryContext(ctx, "SELECT id,digest FROM snapshot_baseline")
		if err != nil {
			return err
		}
		defer rows.Close()
		saved := map[string]string{}
		for rows.Next() {
			var key, digest string
			if err := rows.Scan(&key, &digest); err != nil {
				return err
			}
			saved[key] = digest
		}
		if err := rows.Err(); err != nil || len(saved) == 0 {
			return err
		}
		selected := map[string]bool{}
		match := func(r SnapshotRecord) {
			if saved[r.ID] == r.Digest() {
				impact.Unsaved--
			}
		}
		err = SnapshotRecords(ctx, tx, func(r SnapshotRecord) error {
			switch r.Kind {
			case "platform":
				if kind == "platform" && r.ID == id {
					match(r)
				}
			case "author":
				if kind == "author" && r.ID == id || kind == "platform" && r.PlatformID == id {
					selected[r.ID] = true
					match(r)
				}
			case "post":
				if selected[r.AuthorID] {
					match(r)
				}
			}
			return nil
		})
		impact.Restorable = impact.Unsaved == 0
		return err
	})
	return impact, err
}

func (s *Service) Delete(ctx context.Context, kind, id string) error {
	return s.deleteCatalog(ctx, kind, id, false)
}

// A separate preview cannot guard against an author moving to this
// platform before deletion. Check emptiness in the deletion transaction.
func (s *Service) DeleteEmptyPlatform(ctx context.Context, id string) error {
	return s.deleteCatalog(ctx, "platform", id, true)
}

func (s *Service) deleteCatalog(ctx context.Context, kind, id string, emptyOnly bool) error {
	var paths, ids []string
	var revoked bool
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		pk, builtin, err := deletionTarget(ctx, tx, kind, id)
		if err != nil {
			return err
		}
		where := "pk=?"
		if kind == "platform" {
			where = "platform_id=?"
		}
		rows, err := tx.QueryContext(ctx, "SELECT id FROM authors WHERE "+where, pk)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var aid string
			if err := rows.Scan(&aid); err != nil {
				return err
			}
			ids = append(ids, aid)
			paths = append(paths, "media/"+aid)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if emptyOnly && (builtin || len(ids) > 0) {
			return ErrConflict
		}
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mcp_key_authors WHERE
			author_id IN (SELECT pk FROM authors WHERE `+where+"))", pk).Scan(&revoked); err != nil {
			return err
		}
		if err := removeAuthorPrefs(ctx, tx, ids); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM authors WHERE "+where, pk); err != nil {
			return err
		}
		if err := pruneSyncState(ctx, tx); err != nil {
			return err
		}
		if kind == "platform" {
			if _, err := tx.ExecContext(ctx, "DELETE FROM view_prefs WHERE scope=?", "media:platform:"+id); err != nil {
				return err
			}
			if err := s.deletePlatform(ctx, tx, pk, builtin); err != nil {
				return err
			}
		}
		return forgetMissingLastPost(ctx, tx)
	})
	if err != nil {
		return err
	}
	s.removeMedia(paths)
	if len(ids) > 0 {
		s.bus.Publish(events.Change{Topic: events.Checklists, AuthorIDs: ids, Deleted: true})
		if revoked {
			s.bus.Publish(events.Change{Topic: events.MCPKeys, AuthorIDs: ids})
		}
	}
	if kind == "platform" {
		s.changed(nil, nil)
	} else {
		s.changed(ids, nil)
	}
	return nil
}

func (s *Service) deletePlatform(ctx context.Context, tx *sql.Tx, pk int64, builtin bool) error {
	if !builtin {
		if _, err := tx.ExecContext(ctx, `UPDATE platforms SET position=position-1,revision=revision+1
            WHERE position>(SELECT position FROM platforms WHERE pk=?)`, pk); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM platforms WHERE pk=?", pk)
		return err
	}
	// An attachment's dormant account is independent of the active login.
	if s.db.Primary.Load() == nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM connections WHERE platform_id=?", pk); err != nil {
			return err
		}
	}
	var from, to int
	if err := tx.QueryRowContext(ctx, `SELECT p.position,b.position FROM platforms p JOIN builtin_platforms b USING(id)
        WHERE p.pk=?`, pk).Scan(&from, &to); err != nil {
		return err
	}
	if from != to {
		step := 1
		if from < to {
			step = -1
		}
		if _, err := tx.ExecContext(ctx, `UPDATE platforms SET position=position+?,revision=revision+1
            WHERE position BETWEEN ? AND ? AND pk!=?`, step, min(from, to), max(from, to), pk); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE platforms AS p SET
        (name,color,icon,url,author_url,position)=(SELECT name,color,icon,url,author_url,position FROM builtin_platforms WHERE id=p.id),
        revision=revision+1 WHERE pk=?`, pk)
	return err
}
