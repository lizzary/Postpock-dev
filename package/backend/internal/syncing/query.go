// Package syncing owns platform checklists and the three background tasks
// that build or consume them. A checklist is the only source of work IDs.
package syncing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"postpock/internal/connector"
	"postpock/internal/content"
	"postpock/internal/library"
)

type Counts struct {
	Synced      int `json:"synced"`
	Unsynced    int `json:"unsynced"`
	Updated     int `json:"updated"`
	Unavailable int `json:"unavailable"`
	Ignored     int `json:"ignored"`
}

type Author struct {
	DatabaseID string     `json:"databaseId,omitempty"`
	ID         string     `json:"id"`
	Handle     string     `json:"handle"`
	Name       string     `json:"name"`
	CheckedAt  *time.Time `json:"checkedAt"`
	Counts     Counts     `json:"counts"`
}

type Platform struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Authors []Author `json:"authors"`
}

func localTime(ms *int64) *time.Time {
	if ms == nil {
		return nil
	}
	return new(time.UnixMilli(*ms))
}

func (s *Service) Scope(ctx context.Context) ([]Platform, error) {
	result := []Platform{}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT pl.id,pl.name,a.id,a.handle,a.name,c.checked_at,
   count(i.remote_id) FILTER (WHERE i.status='synced'),count(i.remote_id) FILTER (WHERE i.status='unsynced' AND ig.key IS NULL),
   count(i.remote_id) FILTER (WHERE i.status='updated'),count(i.remote_id) FILTER (WHERE i.status='unavailable' AND ig.key IS NULL),
   count(ig.key)
   FROM platforms pl LEFT JOIN authors a ON a.platform_id=pl.pk AND a.handle<>''
   LEFT JOIN checklists c ON c.author_id=a.pk LEFT JOIN checklist_items i ON i.author_id=a.pk`+ignoredJoin+`
   WHERE pl.builtin GROUP BY pl.pk,a.pk ORDER BY pl.position,coalesce(a.position,a.pk)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, name string
			var aid, handle, author *string
			var checked *int64
			var n Counts
			if err := rows.Scan(&id, &name, &aid, &handle, &author, &checked, &n.Synced, &n.Unsynced, &n.Updated, &n.Unavailable, &n.Ignored); err != nil {
				return err
			}
			if s.sites[id] == nil {
				continue
			}
			if len(result) == 0 || result[len(result)-1].ID != id {
				result = append(result, Platform{id, name, []Author{}})
			}
			if aid != nil {
				p := &result[len(result)-1]
				p.Authors = append(p.Authors, Author{DatabaseID: s.db.ID, ID: *aid, Handle: *handle, Name: *author, CheckedAt: localTime(checked), Counts: n})
			}
		}
		return rows.Err()
	})
	return result, err
}

type Checklist struct {
	DatabaseID string     `json:"databaseId,omitempty"`
	AuthorID   string     `json:"authorId"`
	CheckedAt  *time.Time `json:"checkedAt"`
	Items      []Item     `json:"items"`
}

type Item struct {
	RemoteID       string     `json:"remoteId"`
	Status         string     `json:"status"`
	Reason         *string    `json:"reason"`
	Hidden         bool       `json:"hidden"`
	Ignored        bool       `json:"ignored"`
	Title          string     `json:"title"`
	PublishedAt    *time.Time `json:"publishedAt"`
	SourceURL      *string    `json:"sourceUrl"`
	Plan           *string    `json:"plan"`
	UpdatedAt      *time.Time `json:"updatedAt"`
	PostID         *string    `json:"postId"`
	LocalTitle     *string    `json:"localTitle"`
	LocalCoverID   *string    `json:"localCoverId"`
	LocalModified  bool       `json:"localModified"`
	EditedAt       *time.Time `json:"editedAt"`
	ModifiedFields []string   `json:"modifiedFields"`
}

func changes(original string, current content.Original) ([]string, error) {
	var old, now map[string]string
	if err := json.Unmarshal([]byte(original), &old); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(current.Fingerprint()), &now); err != nil {
		return nil, err
	}
	fields := []string{}
	for _, name := range []string{"title", "subtitle", "publishedAt", "coverId", "body"} {
		if old[name] != now[name] {
			fields = append(fields, name)
		}
	}
	return fields, nil
}

func (s *Service) Checklists(ctx context.Context, ids []string) ([]Checklist, error) {
	if len(ids) == 0 {
		return nil, library.InvalidField("authorIds")
	}
	raw, _ := json.Marshal(ids)
	result := []Checklist{}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		// Only edited articles require the body. Don't load every saved article
		// just to display a title and a status.
		rows, err := tx.QueryContext(ctx, `SELECT a.id,pl.id,c.checked_at,i.remote_id,i.status,i.reason,i.title,i.published_at,i.source_url,i.plan,i.source_updated_at,
   p.id,p.title,coalesce(p.cover_id,(SELECT id FROM files WHERE post_id=p.pk AND role='image' ORDER BY position LIMIT 1)),
   coalesce(p.local_modified,0),p.edited_at,ig.key IS NOT NULL,
   CASE WHEN p.local_modified THEN p.fingerprint END,
   CASE WHEN p.local_modified THEN p.body END,p.subtitle,p.published_at,p.cover_id
   FROM authors a JOIN platforms pl ON pl.pk=a.platform_id LEFT JOIN checklists c ON a.pk=c.author_id
   LEFT JOIN checklist_items i ON i.author_id=a.pk LEFT JOIN posts p ON p.author_id=a.pk AND p.remote_id=i.remote_id`+ignoredJoin+`
   WHERE a.id IN (SELECT value FROM json_each(?)) AND a.handle<>''
   ORDER BY coalesce(a.position,a.pk),i.published_at DESC,i.remote_id DESC`, string(raw))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var aid, platform string
			var checked, published, updated, edited, localPublished *int64
			var remote, status, title, fp, body, subtitle, cover *string
			item := Item{ModifiedFields: []string{}}
			err := rows.Scan(&aid, &platform, &checked, &remote, &status, &item.Reason, &title, &published, &item.SourceURL, &item.Plan, &updated,
				&item.PostID, &item.LocalTitle, &item.LocalCoverID, &item.LocalModified, &edited, &item.Ignored, &fp, &body, &subtitle, &localPublished, &cover)
			if err != nil {
				return err
			}
			if s.sites[platform] == nil {
				return library.InvalidField("authorIds")
			}
			if len(result) == 0 || result[len(result)-1].AuthorID != aid {
				result = append(result, Checklist{DatabaseID: s.db.ID, AuthorID: aid, CheckedAt: localTime(checked), Items: []Item{}})
			}
			if remote == nil {
				continue
			}
			item.RemoteID, item.Status, item.Title = *remote, *status, *title
			item.PublishedAt, item.UpdatedAt = localTime(published), localTime(updated)
			item.Hidden = item.PostID != nil && item.Reason != nil
			if item.LocalModified && fp != nil {
				current := content.Original{Title: *item.LocalTitle, Subtitle: *subtitle, PublishedAt: *localPublished, Body: *body}
				if cover != nil {
					current.CoverID = *cover
				}
				item.ModifiedFields, err = changes(*fp, current)
				if err != nil {
					return err
				}
				item.EditedAt = localTime(edited)
			}
			c := &result[len(result)-1]
			c.Items = append(c.Items, item)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(result) != len(ids) {
			return library.InvalidField("authorIds")
		}
		return nil
	})
	return result, err
}

type author struct {
	connector.Author
	local, platform string
	revision        int64
	through         *int64
	avatar, header  bool
}

func lookupAuthor(ctx context.Context, tx *sql.Tx, id string) (author, error) {
	a := author{local: id}
	err := tx.QueryRowContext(ctx, `SELECT pl.id,a.name,a.handle,coalesce(a.remote_id,''),a.revision,coalesce(gap.value,c.checked_at),
  a.avatar='' AND 'avatar' NOT IN (SELECT value FROM json_each(a.edited)),
  a.header='' AND 'header' NOT IN (SELECT value FROM json_each(a.edited))
  FROM authors a JOIN platforms pl ON a.platform_id=pl.pk LEFT JOIN checklists c ON c.author_id=a.pk
  LEFT JOIN app_state gap ON gap.key='checkGap:'||c.author_id
  WHERE a.id=? AND a.handle<>''`, id).Scan(&a.platform, &a.Name, &a.Handle, &a.ID, &a.revision, &a.through, &a.avatar, &a.header)
	if errors.Is(err, sql.ErrNoRows) {
		err = library.ErrNotFound
	}
	return a, err
}

type Selection struct {
	AuthorID  string `json:"authorId"`
	RemoteID  string `json:"remoteId"`
	Overwrite bool   `json:"overwrite"`
}

type work struct {
	Selection
	postID, status, reason, hash string
	version                      int
	modified, ignored            bool
	updated                      int64
	published                    *int64
}

const itemQuery = `SELECT i.status,coalesce(i.reason,''),coalesce(p.id,''),coalesce(p.source_hash,''),coalesce(p.local_modified,0),
 coalesce(p.parser_version,0),coalesce(p.source_updated_at,0),ig.key IS NOT NULL,i.published_at
 FROM checklist_items i JOIN authors a ON a.pk=i.author_id JOIN platforms pl ON pl.pk=a.platform_id
 LEFT JOIN posts p ON p.author_id=i.author_id AND p.remote_id=i.remote_id` + ignoredJoin + `
 WHERE a.id=? AND i.remote_id=? AND pl.id=? AND a.handle=?`

func (w *work) read(ctx context.Context, stmt *sql.Stmt, a author) error {
	if strings.TrimSpace(w.RemoteID) == "" {
		return library.InvalidField("items")
	}
	err := stmt.QueryRowContext(ctx, a.local, w.RemoteID, a.platform, a.Handle).Scan(&w.status, &w.reason, &w.postID, &w.hash, &w.modified, &w.version, &w.updated, &w.ignored, &w.published)
	if errors.Is(err, sql.ErrNoRows) {
		return library.ErrNotFound
	}
	return err
}
