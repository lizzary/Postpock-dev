// Package syncing fetches what platforms have: the list of an author's posts,
// the posts that are not saved yet, and new versions of those that are. A list
// is the only source of work IDs.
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
	FetchedAt  *time.Time `json:"fetchedAt"`
	Counts     Counts     `json:"counts"`
}

type Platform struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Authors []Author `json:"authors"`
}

// The status of a listed post (i) is never stored. It follows from what is
// saved at the moment, so nobody has to correct it after a deletion or an undo.
const savedJoin = ` LEFT JOIN posts p ON p.author_id=i.author_id AND p.remote_id=i.remote_id
 LEFT JOIN post_updates u ON u.post_id=p.pk` + ignoredJoin
const statusSQL = `CASE WHEN p.pk IS NULL THEN iif(i.reason IS NULL,'unsynced','unavailable')
 WHEN u.source_hash<>p.source_hash THEN 'updated' ELSE 'synced' END`

func localTime(ms *int64) *time.Time {
	if ms == nil {
		return nil
	}
	return new(time.UnixMilli(*ms))
}

func (s *Service) Scope(ctx context.Context) ([]Platform, error) {
	result := []Platform{}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `WITH listed AS (
    SELECT i.author_id,iif(ig.key IS NULL,`+statusSQL+`,'ignored') AS status FROM listed_posts i`+savedJoin+`),
   n AS (SELECT author_id,sum(status='synced') AS synced,sum(status='unsynced') AS unsynced,sum(status='updated') AS updated,
    sum(status='unavailable') AS unavailable,sum(status='ignored') AS ignored FROM listed GROUP BY author_id)
   SELECT pl.id,pl.name,a.id,a.handle,a.name,c.fetched_at,
    coalesce(n.synced,0),coalesce(n.unsynced,0),coalesce(n.updated,0),coalesce(n.unavailable,0),coalesce(n.ignored,0)
   FROM platforms pl LEFT JOIN authors a ON a.platform_id=pl.pk AND a.handle<>''
   LEFT JOIN post_lists c ON c.author_id=a.pk LEFT JOIN n ON n.author_id=a.pk
   WHERE pl.builtin ORDER BY pl.position,coalesce(a.position,a.pk)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, name string
			var aid, handle, author *string
			var fetched *int64
			var n Counts
			if err := rows.Scan(&id, &name, &aid, &handle, &author, &fetched, &n.Synced, &n.Unsynced, &n.Updated, &n.Unavailable, &n.Ignored); err != nil {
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
				p.Authors = append(p.Authors, Author{DatabaseID: s.db.ID, ID: *aid, Handle: *handle, Name: *author, FetchedAt: localTime(fetched), Counts: n})
			}
		}
		return rows.Err()
	})
	return result, err
}

type PostList struct {
	DatabaseID string     `json:"databaseId,omitempty"`
	AuthorID   string     `json:"authorId"`
	FetchedAt  *time.Time `json:"fetchedAt"`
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
	LocalModified  bool       `json:"localModified"`
	EditedAt       *time.Time `json:"editedAt"`
	ModifiedFields []string   `json:"modifiedFields"`
}

func (s *Service) PostLists(ctx context.Context, ids []string) ([]PostList, error) {
	if len(ids) == 0 {
		return nil, library.InvalidField("authorIds")
	}
	raw, _ := json.Marshal(ids)
	result := []PostList{}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		// Only edited articles require the body. Don't load every saved article
		// just to display a title and a status.
		rows, err := tx.QueryContext(ctx, `SELECT a.id,pl.id,c.fetched_at,i.remote_id,`+statusSQL+`,i.reason,i.title,i.published_at,i.source_url,i.plan,i.source_updated_at,
   p.id,p.title,coalesce(p.local_modified,0),p.edited_at,ig.key IS NOT NULL,
   CASE WHEN p.local_modified THEN p.fingerprint END,
   CASE WHEN p.local_modified THEN p.body END,p.subtitle,p.published_at,p.cover_id
   FROM authors a JOIN platforms pl ON pl.pk=a.platform_id LEFT JOIN post_lists c ON a.pk=c.author_id
   LEFT JOIN listed_posts i ON i.author_id=a.pk`+savedJoin+`
   WHERE a.id IN (SELECT value FROM json_each(?)) AND a.handle<>''
   ORDER BY coalesce(a.position,a.pk),i.published_at DESC,i.remote_id DESC`, string(raw))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var aid, platform string
			var fetched, published, updated, edited, localPublished *int64
			var remote, status, title, fp, body, subtitle, cover *string
			item := Item{ModifiedFields: []string{}}
			err := rows.Scan(&aid, &platform, &fetched, &remote, &status, &item.Reason, &title, &published, &item.SourceURL, &item.Plan, &updated,
				&item.PostID, &item.LocalTitle, &item.LocalModified, &edited, &item.Ignored, &fp, &body, &subtitle, &localPublished, &cover)
			if err != nil {
				return err
			}
			if s.sites[platform] == nil {
				return library.InvalidField("authorIds")
			}
			if len(result) == 0 || result[len(result)-1].AuthorID != aid {
				result = append(result, PostList{DatabaseID: s.db.ID, AuthorID: aid, FetchedAt: localTime(fetched), Items: []Item{}})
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
				item.ModifiedFields, err = current.ChangedFrom(*fp)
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
	err := tx.QueryRowContext(ctx, `SELECT pl.id,a.name,a.handle,coalesce(a.remote_id,''),a.revision,coalesce(gap.value,c.fetched_at),
  a.avatar='' AND 'avatar' NOT IN (SELECT value FROM json_each(a.edited)),
  a.header='' AND 'header' NOT IN (SELECT value FROM json_each(a.edited))
  FROM authors a JOIN platforms pl ON a.platform_id=pl.pk LEFT JOIN post_lists c ON c.author_id=a.pk
  LEFT JOIN app_state gap ON gap.key='listGap:'||c.author_id
  WHERE a.id=? AND a.handle<>''`, id).Scan(&a.platform, &a.Name, &a.Handle, &a.ID, &a.revision, &a.through, &a.avatar, &a.header)
	if errors.Is(err, sql.ErrNoRows) {
		err = library.ErrNotFound
	}
	return a, err
}

type Selection struct {
	AuthorID string `json:"authorId"`
	RemoteID string `json:"remoteId"`
	// Restore asks for the version of the platform even if that has not
	// changed, in order to take back what was edited here.
	Restore bool `json:"restore"`
}

type work struct {
	Selection
	postID, reason, hash string
	modified, ignored    bool
	published            *int64
}

const itemQuery = `SELECT coalesce(i.reason,''),coalesce(p.id,''),coalesce(p.source_hash,''),coalesce(p.local_modified,0),
 ig.key IS NOT NULL,i.published_at
 FROM listed_posts i JOIN authors a ON a.pk=i.author_id JOIN platforms pl ON pl.pk=a.platform_id` + savedJoin + `
 WHERE a.id=? AND i.remote_id=? AND pl.id=? AND a.handle=?`

func (w *work) read(ctx context.Context, stmt *sql.Stmt, a author) error {
	if strings.TrimSpace(w.RemoteID) == "" {
		return library.InvalidField("items")
	}
	err := stmt.QueryRowContext(ctx, a.local, w.RemoteID, a.platform, a.Handle).Scan(&w.reason, &w.postID, &w.hash, &w.modified, &w.ignored, &w.published)
	if errors.Is(err, sql.ErrNoRows) {
		return library.ErrNotFound
	}
	return err
}
