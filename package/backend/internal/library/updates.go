package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"postpock/internal/connector"
	"postpock/internal/content"
	"postpock/internal/filestore"
)

// Update is the version of a saved post that was last fetched from its
// platform. It waits beside the post until the reader applies or discards it.
type Update struct {
	ID        string // another one with every fetch
	PostID    string
	FetchedAt time.Time
	Post      PostPatch // refers to files by their local IDs
	Source    Source
	Added     []filestore.File // originals the post does not have yet
	Documents map[string]*filestore.Document
}

// waitingContent is how the content of an update is stored.
type waitingContent struct {
	Post   PostPatch
	Source Source
}

const (
	waitingFiles = ` FROM post_updates u,json_each(u.files) f `
	// Files that only a waiting update has are served like those of a post.
	waitingFileSQL = `SELECT f.value,a.id,p.id` + waitingFiles + `JOIN posts p ON p.pk=u.post_id
   JOIN authors a ON a.pk=p.author_id WHERE f.value->>'id'=?`
)

func waitingFile(ctx context.Context, tx *sql.Tx, id string) (f File, author, post string, err error) {
	var raw []byte
	if err = tx.QueryRowContext(ctx, waitingFileSQL, id).Scan(&raw, &author, &post); err == nil {
		err = json.Unmarshal(raw, &f.File)
	}
	return f, author, post, err
}

func (u *Update) scan(row interface{ Scan(...any) error }) error {
	var fetched int64
	var raw, files, documents []byte
	err := row.Scan(&u.PostID, &u.ID, &fetched, &raw, &files, &documents)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	u.FetchedAt = time.UnixMilli(fetched)
	var c waitingContent
	if err := errors.Join(json.Unmarshal(raw, &c), json.Unmarshal(files, &u.Added), json.Unmarshal(documents, &u.Documents)); err != nil {
		return err
	}
	u.Post, u.Source = c.Post, c.Source
	return nil
}

const updateSQL = `SELECT p.id,u.id,u.fetched_at,u.content,u.files,u.documents FROM post_updates u JOIN posts p ON p.pk=u.post_id`

// WaitingUpdate returns the update of a post, or ErrNotFound.
func (s *Service) WaitingUpdate(ctx context.Context, post string) (*Update, error) {
	u := &Update{}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return u.scan(tx.QueryRowContext(ctx, updateSQL+" WHERE p.id=?", post))
	})
	if err != nil {
		return nil, err
	}
	return u, nil
}

// Difference sums up what an update would do to a post.
type Difference struct {
	// title, subtitle, publishedAt, coverId, body, names, keys, or format in
	// place of body if it is only laid out in another way.
	Fields []string `json:"fields"`
	// How much more a reader would find in the body, negative for less. The
	// title and the subtitle do not count: platforms take them from the body.
	Characters int `json:"characters"`
	Links      int `json:"links"`
	// Originals by role. One is replaced if another has come in its place.
	Added     map[string]int `json:"added"`
	Removed   map[string]int `json:"removed"`
	Replaced  map[string]int `json:"replaced"`
	Notes     int            `json:"notes"` // what the reader has attached to originals that would go
	Favorites int            `json:"favorites"`
	Less      bool           `json:"less"` // the post would lose content, and not just formatting
}

// spot is where an original stands among those that both versions have.
type spot struct{ id, role, after, before string }

func spots(files []File, shared map[string]bool) []spot {
	var out []spot
	last, open := "", 0
	for _, f := range files {
		switch {
		case f.Role == "linkImage", f.Role == "videoCover":
		case shared[f.ID]:
			for ; open < len(out); open++ {
				out[open].before = f.ID
			}
			last = f.ID
		default:
			out = append(out, spot{id: f.ID, role: f.Role, after: last})
		}
	}
	return out
}

// A picture that was uploaded once more stands where the old one stood. One
// that went missing is lost, even if there is a new one somewhere else.
func (d *Difference) compareOriginals(before, after []File) (gone []string) {
	d.Added, d.Removed, d.Replaced = map[string]int{}, map[string]int{}, map[string]int{}
	shared := map[string]bool{}
	for _, f := range before {
		shared[f.ID] = slices.ContainsFunc(after, func(g File) bool { return f.ID == g.ID })
	}
	added := spots(after, shared)
	for _, old := range spots(before, shared) {
		gone = append(gone, old.id)
		i := slices.IndexFunc(added, func(s spot) bool {
			return s.role == old.role && (s.role == "cover" || s.after == old.after || s.before == old.before)
		})
		if i < 0 {
			d.Removed[old.role]++
			continue
		}
		d.Replaced[old.role]++
		added = slices.Delete(added, i, i+1)
	}
	for _, s := range added {
		d.Added[s.role]++
	}
	return gone
}

func countLinks(body content.Body) int {
	targets := map[content.Link]bool{}
	for _, link := range body.Links() {
		targets[link] = true
	}
	return len(targets)
}

// keyValue is the value of a platform's own key for a post, with its names.
type keyValue struct {
	Kind, ID, Value string
	Labels          map[string]map[string]string
}

func postKeys(ctx context.Context, tx *sql.Tx, post int64) (map[string]keyValue, error) {
	rows, err := tx.QueryContext(ctx, "SELECT kind,key,value,coalesce(labels,'{}') FROM post_keys WHERE post_id=?", post)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := map[string]keyValue{}
	for rows.Next() {
		var k keyValue
		var labels []byte
		if err := rows.Scan(&k.Kind, &k.ID, &k.Value, &labels); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(labels, &k.Labels); err != nil {
			return nil, err
		}
		keys[k.ID] = k
	}
	return keys, rows.Err()
}

// KeyChange is a detail that only the platform has, such as the plan a post
// needs. Before or after is nil if only one of the versions has it.
type KeyChange struct {
	Labels map[string]string `json:"labels"`
	Before *KeyLabel         `json:"before"`
	After  *KeyLabel         `json:"after"`
}

type KeyLabel struct {
	Value  string            `json:"value"`
	Labels map[string]string `json:"labels"`
}

func (e *Edit) keyChanges(ctx context.Context, tx *sql.Tx) ([]KeyChange, error) {
	old, err := postKeys(ctx, tx, e.before.pk)
	if err != nil {
		return nil, err
	}
	changes := []KeyChange{}
	for _, k := range e.source.Keys {
		was, known := old[k.ID]
		delete(old, k.ID)
		if known && was.Kind == k.Kind && was.Value == k.Value {
			continue
		}
		c := KeyChange{Labels: k.Labels, After: &KeyLabel{k.Value, k.ValueLabels}}
		if known {
			c.Before = &KeyLabel{was.Value, was.Labels["value"]}
		}
		changes = append(changes, c)
	}
	for _, k := range old {
		changes = append(changes, KeyChange{Labels: k.Labels["key"], Before: &KeyLabel{k.Value, k.Labels["value"]}})
	}
	return changes, nil
}

func (e *Edit) difference(ctx context.Context, tx *sql.Tx) (d Difference, keys []KeyChange, err error) {
	before, after := &e.before, &e.post
	if d.Fields, err = before.original().ChangedFrom(after.original().Fingerprint()); err != nil {
		return d, nil, err
	}
	for _, f := range before.Files {
		if ref, ok := e.source.Files[f.ID]; ok && f.Role == "attachment" && f.Name != ref.Name {
			d.Fields = append(d.Fields, "names")
			break
		}
	}
	if keys, err = e.keyChanges(ctx, tx); err != nil {
		return d, nil, err
	}
	if len(keys) > 0 {
		d.Fields = append(d.Fields, "keys")
	}
	was, is := content.Visible(before.Body.Text()), content.Visible(after.Body.Text())
	d.Characters = len(is) - len(was)
	d.Links = countLinks(after.Body) - countLinks(before.Body)
	gone := d.compareOriginals(before.Files, after.Files)
	if i := slices.Index(d.Fields, "body"); i >= 0 && slices.Equal(was, is) && slices.Equal(before.Body.Links(), after.Body.Links()) &&
		slices.EqualFunc(before.Files, after.Files, func(a, b File) bool { return a.ID == b.ID }) {
		d.Fields[i] = "format"
	}
	d.Less = d.Characters < 0 || d.Links < 0 || len(d.Removed) > 0
	if len(gone) > 0 {
		ids, err := json.Marshal(gone)
		if err != nil {
			return d, nil, err
		}
		err = tx.QueryRowContext(ctx, `WITH gone AS (SELECT pk FROM files WHERE id IN (SELECT value FROM json_each(?)))
   SELECT (SELECT count(*) FROM notes WHERE file_id IN gone),(SELECT count(*) FROM favorites WHERE file_id IN gone AND removed_at IS NULL)`,
			string(ids)).Scan(&d.Notes, &d.Favorites)
		if err != nil {
			return d, nil, err
		}
	}
	return d, keys, nil
}

// Compare an update with the post as it is now, which the reader may have
// edited since the update was fetched.
func (s *Service) compare(ctx context.Context, u *Update) (e *Edit, d Difference, keys []KeyChange, err error) {
	if e, err = s.PrepareRemote(ctx, u.PostID, "", u.Post, u.Added, u.Source); err != nil {
		return nil, d, nil, err
	}
	e.Documents, e.update = u.Documents, u.ID
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		d, keys, err = e.difference(ctx, tx)
		return err
	})
	return e, d, keys, err
}

// StageUpdate lets a fetched version wait for the reader, in place of the one
// that waited before (replaces, if any). It reports false if nothing would
// change. Then only the references to the platform are brought up to date.
func (s *Service) StageUpdate(ctx context.Context, u *Update, replaces string) (bool, error) {
	u.ID, u.FetchedAt = newID("update"), s.now()
	e, d, _, err := s.compare(ctx, u)
	if err != nil {
		return false, err
	}
	raw, err := json.Marshal(waitingContent{u.Post, u.Source})
	if err != nil {
		return false, err
	}
	files, err := json.Marshal(u.Added)
	if err != nil {
		return false, err
	}
	documents, err := json.Marshal(u.Documents)
	if err != nil {
		return false, err
	}
	var unused []filestore.File
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		var revision int64
		var waiting string
		err := tx.QueryRowContext(ctx, `SELECT p.revision,coalesce(u.id,'') FROM posts p LEFT JOIN post_updates u ON u.post_id=p.pk WHERE p.pk=?`, e.post.pk).Scan(&revision, &waiting)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// The update was put together with files of this revision and of that update.
		if revision != e.post.Revision || waiting != replaces {
			return ErrConflict
		}
		if unused, err = dropUpdate(ctx, tx, e.post.pk, u.Added); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO post_updates(post_id,id,fetched_at,source_hash,content,files,documents) VALUES(?,?,?,?,?,?,?)`,
			e.post.pk, u.ID, u.FetchedAt.UnixMilli(), u.Source.Hash, string(raw), string(files), string(documents)); err != nil {
			return err
		}
		return relist(ctx, tx, e.post.pk, u.Source.Post)
	})
	if err != nil {
		return false, err
	}
	s.removeFiles(e.post.AuthorID, u.PostID, unused)
	if len(d.Fields) == 0 {
		_, err = s.SavePost(ctx, e, "")
		return false, err
	}
	s.listsChanged([]string{e.post.AuthorID}, []string{u.PostID})
	return true, nil
}

// UpToDate notes that the platform still has the version that is saved. An
// update that waited is obsolete then, because its author has taken it back,
// unless it has that version itself and only undoes what was edited here.
func (s *Service) UpToDate(ctx context.Context, post string, source connector.Post) error {
	var author string
	var unused []filestore.File
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		var pk int64
		var obsolete bool
		err := tx.QueryRowContext(ctx, `SELECT p.pk,a.id,coalesce(u.source_hash<>p.source_hash,0) FROM posts p JOIN authors a ON a.pk=p.author_id
   LEFT JOIN post_updates u ON u.post_id=p.pk WHERE p.id=?`, post).Scan(&pk, &author, &obsolete)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if obsolete {
			if unused, err = dropUpdate(ctx, tx, pk, nil); err != nil {
				return err
			}
		}
		return relist(ctx, tx, pk, source)
	})
	if err != nil {
		return err
	}
	s.removeFiles(author, post, unused)
	s.listsChanged([]string{author}, []string{post})
	return nil
}

// dropUpdate returns the originals that nothing refers to any more. Those of
// the update that follows are kept.
func dropUpdate(ctx context.Context, tx *sql.Tx, post int64, next []filestore.File) ([]filestore.File, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, "DELETE FROM post_updates WHERE post_id=? RETURNING files", post).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files, unused []filestore.File
	if err := json.Unmarshal(raw, &files); err != nil {
		return nil, err
	}
	kept := map[string]bool{}
	for _, f := range next {
		kept[f.ID] = true
	}
	for _, f := range files {
		if !kept[f.ID] {
			unused = append(unused, f)
		}
	}
	return unused, nil
}

// An update is used up when it is applied. It may have been discarded, or
// replaced by another fetch, since the reader looked at it.
func (e *Edit) takeUpdate(ctx context.Context, tx *sql.Tx) error {
	result, err := tx.ExecContext(ctx, "DELETE FROM post_updates WHERE post_id=? AND id=?", e.post.pk, e.update)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrConflict)
	}
	return nil
}

// A waiting update shares unchanged originals with its post. Once an edit
// removes one of them, the update can't be applied and has to be fetched again.
func (e *Edit) dropOutdated(ctx context.Context, tx *sql.Tx) error {
	if len(e.removed) == 0 {
		return nil
	}
	ids := make([]string, len(e.removed))
	for i, f := range e.removed {
		ids[i] = f.ID
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	var outdated bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM post_updates u,json_each(u.content,'$.Source.Files') f
   WHERE u.post_id=? AND f.key IN (SELECT value FROM json_each(?)))`, e.post.pk, string(raw)).Scan(&outdated)
	if err != nil || !outdated {
		return err
	}
	unused, err := dropUpdate(ctx, tx, e.post.pk, nil)
	e.removed = append(e.removed, unused...)
	return err
}

// UpdateRef says which update the reader has compared with which revision of
// a post. Neither may have changed when it is applied.
type UpdateRef struct {
	PostID   string `json:"postId"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

func (s *Service) ApplyUpdate(ctx context.Context, ref UpdateRef) error {
	u, err := s.WaitingUpdate(ctx, ref.PostID)
	if err != nil {
		return err
	}
	e, _, _, err := s.compare(ctx, u)
	if err != nil {
		return err
	}
	if u.ID != ref.ID || e.post.Revision != ref.Revision {
		return ErrConflict
	}
	_, err = s.SavePost(ctx, e, "")
	return err
}

// DiscardUpdate keeps the post as it is. An update that has taken the place
// of the one the reader looked at stays.
func (s *Service) DiscardUpdate(ctx context.Context, ref UpdateRef) error {
	var author string
	var unused []filestore.File
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		var pk int64
		err := tx.QueryRowContext(ctx, `SELECT p.pk,a.id FROM post_updates u JOIN posts p ON p.pk=u.post_id
   JOIN authors a ON a.pk=p.author_id WHERE p.id=? AND u.id=?`, ref.PostID, ref.ID).Scan(&pk, &author)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		unused, err = dropUpdate(ctx, tx, pk, nil)
		return err
	})
	if err != nil {
		return err
	}
	s.removeFiles(author, ref.PostID, unused)
	s.listsChanged([]string{author}, []string{ref.PostID})
	return nil
}

// PendingUpdate describes an update to the reader who decides about it.
type PendingUpdate struct {
	ID             string      `json:"id"`
	FetchedAt      time.Time   `json:"fetchedAt"`
	RemoteID       string      `json:"remoteId"`
	Changed        bool        `json:"changed"` // on the platform since the last sync, rather than only here
	ModifiedFields []string    `json:"modifiedFields"`
	Post           PostSummary `json:"post"`
	Difference     Difference  `json:"difference"`
}

func (s *Service) pending(u *Update, e *Edit, d Difference) (PendingUpdate, error) {
	p := PendingUpdate{ID: u.ID, FetchedAt: u.FetchedAt, RemoteID: u.Source.Post.ID, ModifiedFields: []string{}, Post: e.before.PostSummary, Difference: d}
	p.Changed = e.before.sourceHash != u.Source.Hash
	var err error
	if e.before.LocalModified && e.before.fingerprint != nil {
		p.ModifiedFields, err = e.before.original().ChangedFrom(*e.before.fingerprint)
	}
	return p, err
}

// Updates lists everything that waits for the reader, in the order it arrived.
func (s *Service) Updates(ctx context.Context) ([]PendingUpdate, error) {
	var waiting []*Update
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, updateSQL+" ORDER BY u.fetched_at,u.id")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			u := &Update{}
			if err := u.scan(rows); err != nil {
				return err
			}
			waiting = append(waiting, u)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	out := make([]PendingUpdate, 0, len(waiting))
	for _, u := range waiting {
		e, d, _, err := s.compare(ctx, u)
		if errors.Is(err, ErrNotFound) {
			continue // deleted in the meantime
		}
		if err != nil {
			return nil, err
		}
		p, err := s.pending(u, e, d)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// UpdateDetail has both versions of a post in full.
type UpdateDetail struct {
	PendingUpdate
	Current  Post        `json:"current"`
	Proposed Post        `json:"proposed"`
	Keys     []KeyChange `json:"keys"`
}

func (s *Service) Update(ctx context.Context, post string) (UpdateDetail, error) {
	var out UpdateDetail
	u, err := s.WaitingUpdate(ctx, post)
	if err != nil {
		return out, err
	}
	e, d, keys, err := s.compare(ctx, u)
	if err != nil {
		return out, err
	}
	if out.PendingUpdate, err = s.pending(u, e, d); err != nil {
		return out, err
	}
	for i, f := range e.post.Files {
		if ref, ok := e.source.Files[f.ID]; ok {
			e.post.Files[i].Name = ref.Name
		}
	}
	for _, p := range []*postRow{&e.before, &e.post} {
		if err := s.prepareLinks(ctx, p); err != nil {
			return out, err
		}
	}
	out.Current, out.Proposed, out.Keys = e.before.Post, e.post.Post, keys
	return out, nil
}
