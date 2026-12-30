package syncing

import (
	"context"
	"database/sql"
	"strings"

	"postpock/internal/events"
	"postpock/internal/library"
)

type Target struct {
	AuthorID string `json:"authorId"`
	RemoteID string `json:"remoteId"`
}

// A refresh can temporarily omit a post. Keep preferences independent of the
// replaceable rows, and preserve the platform's actual status and reason.
const ignoredJoin = ` LEFT JOIN app_state ig ON ig.key=` + library.IgnoredPostKeySQL + `
 AND i.status IN ('unsynced','unavailable') `

const eligibleTarget = ` FROM authors a JOIN checklist_items i ON i.author_id=a.pk
 WHERE a.id=? AND i.remote_id=? AND i.status IN ('unsynced','unavailable')
 AND NOT EXISTS (SELECT 1 FROM posts p WHERE p.author_id=a.pk AND p.remote_id=i.remote_id)`

// SetIgnored returns only transitions made by this request. An undo must not
// reverse an earlier action in another tab or change an already saved post.
func (s *Service) SetIgnored(ctx context.Context, items []Target, ignored bool) ([]Target, error) {
	return Collection{s}.SetIgnored(ctx, items, ignored)
}

func (c Collection) SetIgnored(ctx context.Context, items []Target, ignored bool) ([]Target, error) {
	if len(items) == 0 {
		return nil, library.InvalidField("items")
	}
	seen := make(map[Target]bool, len(items))
	authors := map[string]bool{}
	var ids []string
	for _, item := range items {
		if strings.TrimSpace(item.AuthorID) == "" || strings.TrimSpace(item.RemoteID) == "" || seen[item] {
			return nil, library.InvalidField("items")
		}
		seen[item] = true
		if !authors[item.AuthorID] {
			authors[item.AuthorID] = true
			ids = append(ids, item.AuthorID)
		}
	}
	if len(c) == 1 {
		return c[0].setIgnored(ctx, items, ignored)
	}
	owners, err := c.owners(ctx, ids)
	if err != nil {
		return nil, err
	}
	groups := make(map[*Service][]Target)
	for _, item := range items {
		s := owners[item.AuthorID]
		groups[s] = append(groups[s], item)
	}
	updated := make(map[Target]bool)
	for _, s := range c {
		if len(groups[s]) == 0 {
			continue
		}
		changed, err := s.setIgnored(ctx, groups[s], ignored)
		if err != nil {
			return nil, err
		}
		for _, item := range changed {
			updated[item] = true
		}
	}
	out := []Target{}
	for _, item := range items {
		if updated[item] {
			out = append(out, item)
		}
	}
	return out, nil
}

func (s *Service) setIgnored(ctx context.Context, items []Target, ignored bool) ([]Target, error) {
	query := `DELETE FROM app_state WHERE key=(SELECT ` + library.IgnoredPostKeySQL + eligibleTarget + `)`
	if ignored {
		query = `INSERT OR IGNORE INTO app_state(key,value) SELECT ` + library.IgnoredPostKeySQL + `,a.pk||':'||a.platform_id` + eligibleTarget
	}
	changed := []Target{}
	var authors []string
	notified := map[string]bool{}
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, query)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, item := range items {
			result, err := stmt.ExecContext(ctx, item.AuthorID, item.RemoteID)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				continue
			}
			changed = append(changed, item)
			if !notified[item.AuthorID] {
				authors = append(authors, item.AuthorID)
				notified[item.AuthorID] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(authors) > 0 {
		s.bus.Publish(events.Change{Topic: events.Checklists, AuthorIDs: authors})
	}
	return changed, nil
}

// The shared worker queue may have been running for a long time. Recheck
// unsaved targets before contacting the platform or downloading their files.
func (j *run) ignored(ctx context.Context, item article) (bool, error) {
	if item.postID != "" {
		return false, nil
	}
	release, err := j.gate.EnterTask(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	var ignored bool
	err = j.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM authors a JOIN checklist_items i ON a.pk=i.author_id
			JOIN app_state ig ON ig.key=`+library.IgnoredPostKeySQL+` WHERE a.id=? AND i.remote_id=?)`,
			item.AuthorID, item.RemoteID).Scan(&ignored)
	})
	return ignored, err
}
