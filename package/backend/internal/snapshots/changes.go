package snapshots

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"postpock/internal/filestore"
	"postpock/internal/library"
)

// Catalog entries have globally distinct IDs. The baseline needs descriptions
// and immutable file metadata for deleted items, never the article bodies.
type entry struct {
	library.SnapshotRecord
	hash string
}
type catalog map[string]entry

type baselineDetail struct {
	AuthorID, PlatformID, Name string
	Files                      []filestore.File
}

func (c catalog) add(r library.SnapshotRecord) {
	c[r.ID] = entry{r, r.Digest()}
	if r.Kind == "library" {
		for _, p := range library.SnapshotPlatforms(r) {
			c.add(p)
		}
	}
}

func working(ctx context.Context, tx *sql.Tx, saveAgainst catalog) (catalog, error) {
	c := catalog{}
	err := library.SnapshotRecords(ctx, tx, func(r library.SnapshotRecord) error {
		c.add(r)
		// Keep bodies only when a create task actually needs a new blob.
		if r.Kind == "post" {
			e := c[r.ID]
			if saveAgainst == nil || saveAgainst[r.ID].hash == e.hash {
				e.Data = nil
				c[r.ID] = e
			}
		}
		return ctx.Err()
	})
	return c, err
}

func baseline(ctx context.Context, tx *sql.Tx) (catalog, error) {
	rows, err := tx.QueryContext(ctx, "SELECT kind,id,revision,digest,detail FROM snapshot_baseline")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	c := catalog{}
	for rows.Next() {
		var item entry
		var raw []byte
		if err := rows.Scan(&item.Kind, &item.ID, &item.Revision, &item.hash, &raw); err != nil {
			return nil, err
		}
		var detail baselineDetail
		if err := json.Unmarshal(raw, &detail); err != nil {
			return nil, err
		}
		item.AuthorID, item.PlatformID, item.Name, item.Files = detail.AuthorID, detail.PlatformID, detail.Name, detail.Files
		c[item.ID] = item
	}
	return c, rows.Err()
}

func setBaseline(ctx context.Context, tx *sql.Tx, id string, c catalog) error {
	return updateBaseline(ctx, tx, id, nil, c)
}

func updateBaseline(ctx context.Context, tx *sql.Tx, id string, old, c catalog) error {
	if old == nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM snapshot_baseline"); err != nil {
			return err
		}
	} else {
		for id, e := range old {
			if _, kept := c[id]; kept {
				continue
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM snapshot_baseline WHERE kind=? AND id=?", e.Kind, id); err != nil {
				return err
			}
		}
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT OR REPLACE INTO snapshot_baseline(kind,id,revision,digest,detail) VALUES(?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, e := range c {
		if old[e.ID].hash == e.hash {
			continue
		}
		detail := baselineDetail{AuthorID: e.AuthorID, PlatformID: e.PlatformID, Name: e.Name, Files: e.Files}
		raw, err := json.Marshal(detail)
		if err != nil {
			return err
		}
		if _, err = stmt.ExecContext(ctx, e.Kind, e.ID, e.Revision, e.hash, string(raw)); err != nil {
			return err
		}
	}
	return state(ctx, tx, "snapshotCurrent", id)
}

type Counts struct {
	Added    int `json:"added"`
	Modified int `json:"modified"`
	Deleted  int `json:"deleted"`
}

func (n *Counts) count(action string) {
	switch action {
	case "added":
		n.Added++
	case "modified":
		n.Modified++
	case "deleted":
		n.Deleted++
	}
}

type Change struct {
	Action    string  `json:"action"`
	Kind      string  `json:"kind"`
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	AuthorID  string  `json:"authorId,omitempty"`
	PostID    string  `json:"postId,omitempty"`
	Bytes     int64   `json:"bytes,omitempty"`
	InLibrary bool    `json:"inLibrary,omitempty"`
	CoverID   *string `json:"coverId,omitempty"`
}

type AuthorChanges struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Counts
}
type Changes struct {
	Counts
	Library Counts          `json:"library"`
	Authors []AuthorChanges `json:"authors"`
	Content []Change        `json:"content"`
	Files   []Change        `json:"files"`
}

func (e entry) postID() string {
	if e.Kind == "post" {
		return e.ID
	}
	return ""
}

func (c *Changes) files(old, next entry) {
	before := make(map[string]filestore.File, len(old.Files))
	for _, f := range old.Files {
		before[f.ID] = f
	}
	add := func(action string, f filestore.File, item entry) {
		c.Files = append(c.Files, Change{Action: action, Kind: "file", ID: f.ID, Name: f.Filename(), AuthorID: item.AuthorID, PostID: item.postID(), Bytes: f.Size})
	}
	for _, f := range next.Files {
		prev, exists := before[f.ID]
		if !exists {
			add("added", f, next)
		} else if prev.Filename() != f.Filename() || prev.SampleHash != f.SampleHash || prev.Size != f.Size {
			add("modified", f, next)
		}
		delete(before, f.ID)
	}
	for _, f := range before {
		add("deleted", f, old)
	}
}

func compare(before, after catalog) Changes {
	out := Changes{Authors: []AuthorChanges{}, Content: []Change{}, Files: []Change{}}
	groups := map[string]*AuthorChanges{}
	visit := func(action string, item entry) {
		out.count(action)
		out.Content = append(out.Content, Change{Action: action, Kind: item.Kind, ID: item.ID, Name: item.Name, AuthorID: item.AuthorID})
		a, ok := after[item.AuthorID]
		if !ok {
			out.Library.count(action)
		} else {
			if groups[a.ID] == nil {
				groups[a.ID] = &AuthorChanges{ID: a.ID, Name: a.Name}
			}
			groups[a.ID].count(action)
		}
		out.files(before[item.ID], after[item.ID])
	}
	for id, item := range after {
		prev, found := before[id]
		if !found {
			if len(before) == 0 && (item.Kind == "platform" && item.Revision == 1 && !strings.HasPrefix(id, "platform_") || item.Kind == "library" && library.EmptySnapshot(item.SnapshotRecord)) {
				continue
			}
			visit("added", item)
		} else if prev.hash != item.hash {
			visit("modified", item)
		}
	}
	for id, item := range before {
		if _, found := after[id]; !found {
			visit("deleted", item)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		out.Authors = append(out.Authors, *groups[id])
	}
	byID := func(a, b Change) int { return cmp.Compare(a.ID, b.ID) }
	slices.SortFunc(out.Content, byID)
	slices.SortFunc(out.Files, byID)
	return out
}

// The diff keeps historical titles, even when the live article was renamed.
// Resolve navigation and covers in one read, without fetching article bodies.
func (c *Changes) livePosts(ctx context.Context, tx *sql.Tx) error {
	var ids []string
	var posts []*Change
	for i := range c.Content {
		item := &c.Content[i]
		if item.Kind == "post" {
			ids = append(ids, item.ID)
			posts = append(posts, item)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT ids.key,"+library.PostCoverSQL+" FROM json_each(?) ids JOIN posts p ON p.id=ids.value", string(raw))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var index int
		var cover *string
		if err := rows.Scan(&index, &cover); err != nil {
			return err
		}
		posts[index].InLibrary, posts[index].CoverID = true, cover
	}
	return rows.Err()
}

func (s *Service) Changes(ctx context.Context, id string) (Changes, error) {
	var out Changes
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var before, after catalog
		if id == "working" {
			base, err := baseline(ctx, tx)
			if err != nil {
				return err
			}
			live, err := working(ctx, tx, nil)
			if err != nil {
				return err
			}
			out = compare(base, live)
			return out.livePosts(ctx, tx)
		}
		list, err := timeline(ctx, tx)
		if err != nil {
			return err
		}
		index := slices.IndexFunc(list, func(row Snapshot) bool { return row.ID == id })
		if index < 0 {
			return library.ErrNotFound
		}
		repo, err := s.repository(false)
		if err != nil {
			return err
		}
		if after, _, err = readCatalog(ctx, repo, list[index].hash); err != nil {
			return err
		}
		if index+1 < len(list) {
			before, _, err = readCatalog(ctx, repo, list[index+1].hash)
		}
		if err != nil {
			return err
		}
		out = compare(before, after)
		return out.livePosts(ctx, tx)
	})
	return out, err
}
