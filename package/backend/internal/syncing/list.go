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

func (j *run) fetchLists(ctx context.Context) error {
	var first error
	successes := 0
	for _, a := range j.authors {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		j.progress("listing", 0)
		counts, err := j.fetchList(ctx, a)
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				return cause
			}
			if first == nil {
				first = err
			}
			j.issues = append(j.issues, tasks.Issue{AuthorID: a.local, Reason: reason(err)})
			j.counts["failed"]++
			j.log.Warn("Fetch post list failed", "authorId", a.local, "code", reason(err))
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

func (j *run) fetchList(ctx context.Context, a author) (tasks.Result, error) {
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
		// commits the verified ID together with the complete list.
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
	var posts []connector.Post
	err = j.read(ctx, func(ctx context.Context, page pw.Page) error {
		var err error
		posts, err = j.Posts(ctx, page, a.Author, span, &j.limit, func(n int) { j.progress("listing", n) })
		return err
	})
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
	counts := tasks.Result{"posts": int64(len(posts))}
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
		if span == (connector.PostRange{}) {
			if err := reconcileHistory(ctx, tx, pk, data, j.Info().LimitedHistory); err != nil {
				return err
			}
		}
		// Count the posts that were read by this task. Scope has the whole list.
		rows, err := tx.QueryContext(ctx, `SELECT iif(ig.key IS NULL,`+statusSQL+`,'ignored') AS status,count(*)
			FROM listed_posts i`+savedJoin+`WHERE i.author_id=? AND i.remote_id IN (SELECT value->>'id' FROM json_each(?)) GROUP BY status`, pk, data)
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

// Only a complete list can replace unseen rows. Even then, a platform with a
// limited timeline cannot establish that a missing saved article disappeared.
func reconcileHistory(ctx context.Context, tx *sql.Tx, pk int64, data string, limited bool) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM listed_posts WHERE author_id=? AND remote_id NOT IN
		(SELECT value->>'id' FROM json_each(?))`, pk, data)
	if err != nil || limited {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO listed_posts(author_id,remote_id,reason,title,published_at,source_url)
		SELECT author_id,remote_id,'gone',title,published_at,source_url
		FROM posts WHERE author_id=? AND remote_id IS NOT NULL`, pk)
	return err
}

func (j *run) changed(id string) {
	j.bus.Publish(events.Change{Topic: events.PostLists, AuthorIDs: []string{id}})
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

const replaceItems = `INSERT INTO listed_posts(author_id,remote_id,reason,title,published_at,source_url,plan,source_updated_at)
 SELECT ?1,value->>'id',nullif(value->>'Reason',''),value->>'Title',value->>'Published',value->>'URL',nullif(value->>'Plan',''),value->>'Updated'
 FROM json_each(?2) WHERE true ON CONFLICT(author_id,remote_id) DO UPDATE SET
 reason=excluded.reason,title=excluded.title,published_at=excluded.published_at,
 source_url=excluded.source_url,plan=excluded.plan,source_updated_at=excluded.source_updated_at`
