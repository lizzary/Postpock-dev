package library

import (
	"context"
	"database/sql"

	"postpock/internal/events"
)

type Impact struct {
	AuthorCount int     `json:"authorCount"`
	PostCount   int     `json:"postCount"`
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
		// Only a matching revision in the current snapshot is recoverable.
		return tx.QueryRowContext(ctx, `WITH selected AS (
                SELECT pk,id,revision FROM authors WHERE
                    (?1='author' AND pk=?2) OR (?1='platform' AND platform_id=?2)
            ), objects(kind,id,revision) AS (
                SELECT 'platform',id,revision FROM platforms WHERE ?1='platform' AND pk=?2
                UNION ALL SELECT 'author',id,revision FROM selected
                UNION ALL SELECT 'post',id,revision FROM posts WHERE author_id IN (SELECT pk FROM selected)
            )
            SELECT
                (SELECT count(*) FROM selected),
                (SELECT count(*) FROM objects WHERE kind='post'),
                (SELECT count(*) FROM files WHERE author_id IN (SELECT pk FROM selected) AND `+articleFile+`),
                (SELECT coalesce(sum(size),0) FROM files WHERE author_id IN (SELECT pk FROM selected)),
                (SELECT coalesce(nullif(account->>'name',''),account->>'id') FROM connections
                    WHERE ?1='platform' AND platform_id=?2 AND invalid=0),
                count(*)=count(b.id),count(*)-count(b.id)
            FROM objects o LEFT JOIN snapshot_baseline b USING(kind,id,revision)`, kind, pk).
			Scan(&impact.AuthorCount, &impact.PostCount, &impact.FileCount, &impact.Bytes, &impact.Account, &impact.Restorable, &impact.Unsaved)
	})
	return impact, err
}

func (s *Service) Delete(ctx context.Context, kind, id string) error {
	var paths, ids []string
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
		if err := removeAuthorPrefs(ctx, tx, ids); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM authors WHERE "+where, pk); err != nil {
			return err
		}
		if kind == "platform" {
			if _, err := tx.ExecContext(ctx, "DELETE FROM view_prefs WHERE scope=?", "media:platform:"+id); err != nil {
				return err
			}
			if err := deletePlatform(ctx, tx, pk, builtin); err != nil {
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
	}
	if kind == "platform" {
		s.changed(nil, nil)
	} else {
		s.changed(ids, nil)
	}
	return nil
}

func deletePlatform(ctx context.Context, tx *sql.Tx, pk int64, builtin bool) error {
	if !builtin {
		if _, err := tx.ExecContext(ctx, `UPDATE platforms SET position=position-1,revision=revision+1
            WHERE position>(SELECT position FROM platforms WHERE pk=?)`, pk); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM platforms WHERE pk=?", pk)
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM connections WHERE platform_id=?", pk); err != nil {
		return err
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
