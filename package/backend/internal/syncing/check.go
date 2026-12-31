package syncing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector"
	"postpock/internal/events"
	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

func (j *run) check(ctx context.Context) error {
	var first error
	successes := 0
	for _, a := range j.authors {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		j.progress("listing", 0)
		counts, err := j.checkAuthor(ctx, a)
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				return cause
			}
			if first == nil {
				first = err
			}
			j.issues = append(j.issues, tasks.Issue{AuthorID: a.local, Reason: reason(err)})
			j.counts["failed"]++
			j.log.Warn("Check author failed", "authorId", a.local, "code", reason(err))
		} else {
			successes++
			for k, v := range counts {
				j.counts[k] += v
			}
		}
		j.mu.Lock()
		j.done++
		j.report()
		j.mu.Unlock()
		if fatal(err) {
			return err
		}
	}
	if successes == 0 {
		return first
	}
	return nil
}

func (j *run) list(ctx context.Context, a author, span connector.PostRange, progress func(int)) ([]connector.Post, error) {
	var list []connector.Post
	err := j.read(ctx, func(ctx context.Context, page pw.Page) error {
		var err error
		list, err = j.Posts(ctx, page, a.Author, span, &j.limit, progress)
		return err
	})
	return list, err
}

func (j *run) checkAuthor(ctx context.Context, a author) (tasks.Result, error) {
	if j.deleted(a.local, "") {
		return nil, library.ErrNotFound
	}
	release, err := j.gate.EnterTask(ctx)
	if err != nil {
		return nil, err
	}
	err = j.db.Read(ctx, func(tx *sql.Tx) error {
		current, err := lookupAuthor(ctx, tx, a.local)
		if err != nil {
			return err
		}
		if current.platform != a.platform {
			return library.ErrConflict
		}
		a = current
		return nil
	})
	release()
	if err != nil {
		return nil, err
	}
	var profile connector.Profile
	first := a.through == nil
	if first {
		// Only use a roster match to verify an unbound author. FillProfile
		// commits the verified ID together with the completed checklist.
		if _, ok := j.Platform.(connector.AuthorProfiler); ok && a.ID == "" {
			a.ID, err = j.session.RosterID(ctx, a.Handle)
			if err != nil {
				return nil, err
			}
		}
		err = j.read(ctx, func(ctx context.Context, page pw.Page) error {
			var err error
			profile, err = connector.ReadProfile(ctx, j.Platform, page, a.Author)
			return err
		})
		if err != nil {
			return nil, err
		}
		if profile.StableID() == "" || !strings.EqualFold(profile.Handle, a.Handle) || a.ID != "" && profile.ID != a.ID {
			return nil, connector.ErrIncomplete
		}
		a.ID = profile.ID
	}
	started := time.Now()
	span, through := j.period.resolve(a.through, started)
	posts, err := j.list(ctx, a, span, func(n int) { j.progress("listing", n) })
	if err != nil {
		return nil, err
	}
	data, err := metadata(posts)
	if err != nil {
		return nil, err
	}
	staged := staging{job: j}
	defer staged.cleanup()
	pictures := map[string]filestore.File{}
	for role, raw := range map[string]string{"avatar": profile.AvatarURL, "header": profile.HeaderURL} {
		if raw == "" || role == "avatar" && !a.avatar || role == "header" && !a.header {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			return nil, connector.ErrIncomplete
		}
		ref := connector.File{Role: role, Name: role, Extension: strings.TrimPrefix(path.Ext(u.Path), "."), URL: raw}
		f, err := staged.fetch(ctx, ref)
		if err != nil {
			return nil, err
		}
		if f.Kind != "image" {
			return nil, connector.ErrIncomplete
		}
		if err = staged.prepare(ctx, f); err != nil {
			return nil, err
		}
		pictures[role] = f
	}
	j.progress("comparing", len(posts))
	release, err = j.gate.EnterTask(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := staged.install(a.local, ""); err != nil {
		return nil, err
	}
	counts := tasks.Result{}
	err = j.db.Write(ctx, func(tx *sql.Tx) error {
		var pk int64
		err := tx.QueryRowContext(ctx, `SELECT a.pk FROM authors a JOIN platforms pl ON pl.pk=a.platform_id
   WHERE a.id=? AND a.handle=? AND pl.id=?`, a.local, a.Handle, a.platform).Scan(&pk)
		if errors.Is(err, sql.ErrNoRows) {
			return library.ErrNotFound
		}
		if err != nil {
			return err
		}
		if first {
			if err := library.FillProfile(ctx, tx, a.local, a.revision, profile, pictures); err != nil {
				return err
			}
		}
		if err := saveCheckpoint(ctx, tx, pk, started, through); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, replaceItems, pk, data); err != nil {
			return err
		}
		query := `SELECT iif(ig.key IS NULL,i.status,'ignored'),count(*)
			FROM checklist_items i` + ignoredJoin + `WHERE i.author_id=?`
		args := []any{pk}
		if span == (connector.PostRange{}) {
			if err := reconcileHistory(ctx, tx, pk, data, j.Info().LimitedHistory); err != nil {
				return err
			}
		} else {
			// Count the posts inspected by this task. Scope still counts the whole checklist.
			query += ` AND i.remote_id IN (SELECT value->>'id' FROM json_each(?))`
			args = append(args, data)
		}
		rows, err := tx.QueryContext(ctx, query+" GROUP BY 1", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var status string
			var n int64
			if err = rows.Scan(&status, &n); err != nil {
				return err
			}
			counts[status] = n
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	staged.committed = true
	if first {
		j.bus.Publish(events.Change{Topic: events.Library, AuthorIDs: []string{a.local}})
		j.bus.Publish(events.Change{Topic: events.Stats, AuthorIDs: []string{a.local}})
	}
	j.changed(a.local)
	return counts, nil
}

// Only a full refresh can replace unseen rows. Even then, a platform with a
// limited timeline cannot establish that a missing saved article disappeared.
func reconcileHistory(ctx context.Context, tx *sql.Tx, pk int64, data string, limited bool) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM checklist_items WHERE author_id=? AND remote_id NOT IN
		(SELECT value->>'id' FROM json_each(?))`, pk, data)
	if err != nil || limited {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO checklist_items(author_id,remote_id,status,reason,title,published_at,source_url,source_updated_at)
		SELECT author_id,remote_id,'synced','gone',title,published_at,source_url,source_updated_at
		FROM posts WHERE author_id=? AND remote_id IS NOT NULL`, pk)
	return err
}

func (j *run) changed(id string) {
	j.bus.Publish(events.Change{Topic: events.Checklists, AuthorIDs: []string{id}})
}

func millis(at time.Time) *int64 {
	if at.IsZero() {
		return nil
	}
	return new(at.UnixMilli())
}

func metadata(posts []connector.Post) (string, error) {
	type row struct {
		ID                       string `json:"id"`
		URL, Title, Plan, Reason string
		Published, Updated       *int64
	}
	list := make([]row, 0, len(posts))
	seen := make(map[string]bool, len(posts))
	for _, p := range posts {
		if p.ID == "" || seen[p.ID] || p.Reason != "" && p.Reason != "noAccess" && p.Reason != "gone" {
			return "", connector.ErrIncomplete
		}
		seen[p.ID] = true
		list = append(list, row{p.ID, p.URL, p.Title, p.Plan, p.Reason, millis(p.PublishedAt), millis(p.UpdatedAt)})
	}
	data, err := json.Marshal(list)
	return string(data), err
}

// Evaluate against the live post and previous comparison under the write lock.
// Merely changing a timestamp is not proof that the source hash changed.
const replaceItems = `WITH incoming AS (
 SELECT value->>'id' AS id,value->>'Title' AS title,value->>'URL' AS url,nullif(value->>'Plan','') AS plan,
 nullif(value->>'Reason','') AS reason,value->>'Published' AS published,value->>'Updated' AS updated FROM json_each(?2)
)
INSERT INTO checklist_items(author_id,remote_id,status,reason,title,published_at,source_url,plan,source_updated_at)
 SELECT ?1,i.id,CASE WHEN p.pk IS NULL THEN iif(i.reason IS NULL,'unsynced','unavailable')
 WHEN i.reason IS NULL AND old.status='updated' THEN 'updated' ELSE 'synced' END,
 i.reason,i.title,i.published,i.url,i.plan,i.updated
 FROM incoming i LEFT JOIN posts p ON p.author_id=?1 AND p.remote_id=i.id
 LEFT JOIN checklist_items old ON old.author_id=?1 AND old.remote_id=i.id
 WHERE true ON CONFLICT(author_id,remote_id) DO UPDATE SET
 status=excluded.status,reason=excluded.reason,title=excluded.title,published_at=excluded.published_at,
 source_url=excluded.source_url,plan=excluded.plan,source_updated_at=excluded.source_updated_at`
