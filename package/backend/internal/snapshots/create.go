package snapshots

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/oklog/ulid/v2"

	"postpock/internal/host"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

type CreateRequest struct {
	Name      string   `json:"name"`
	AuthorIDs []string `json:"authorIds"`
}

func (s *Service) Create(in CreateRequest, remove func(context.Context) error) (Accepted, error) {
	in.Name = strings.TrimSpace(in.Name)
	if !validName(in.Name) {
		return Accepted{}, library.InvalidField("name")
	}
	seen := map[string]bool{}
	for _, id := range in.AuthorIDs {
		if seen[id] || !strings.HasPrefix(id, "author_") {
			return Accepted{}, library.InvalidField("authorIds")
		}
		seen[id] = true
	}
	return s.submit("create", in.Name, "bytes", func(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
		var after func() error
		if remove != nil {
			after = func() error { return remove(ctx) }
		}
		if err := s.create(ctx, t, in, false, after); err != nil {
			return nil, err
		}
		return tasks.Result{"snapshots": 1}, nil
	})
}

func remember(ctx context.Context, tx *sql.Tx, files objects) error {
	if len(files) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT OR IGNORE INTO snapshot_objects(file_id,object_hash) VALUES(?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for id, h := range files {
		res, err := stmt.ExecContext(ctx, id, h.String())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			var existing string
			if err := tx.QueryRowContext(ctx, "SELECT object_hash FROM snapshot_objects WHERE file_id=?", id).Scan(&existing); err != nil {
				return err
			}
			if existing != h.String() {
				return errCorrupt
			}
		}
	}
	return nil
}

type plan struct {
	base, live catalog
	files      objects
	current    plumbing.Hash
	previous   Snapshot
}

func (s *Service) scan(ctx context.Context) (plan, error) {
	p := plan{files: objects{}}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		if p.base, err = baseline(ctx, tx); err != nil {
			return err
		}
		if p.live, err = working(ctx, tx, p.base); err != nil {
			return err
		}
		list, err := timeline(ctx, tx)
		if err != nil {
			return err
		}
		if len(list) > 0 {
			p.previous = list[0]
		}
		id, err := getState(ctx, tx, "snapshotCurrent")
		if err != nil {
			return err
		}
		for _, x := range list {
			if x.ID == id {
				p.current = x.hash
			}
		}
		rows, err := tx.QueryContext(ctx, "SELECT file_id,object_hash FROM snapshot_objects")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, hash string
			if err := rows.Scan(&id, &hash); err != nil {
				return err
			}
			p.files[id] = plumbing.NewHash(hash)
		}
		return rows.Err()
	})
	return p, err
}

// Deleted authors are library-wide changes. A newly added author outside
// the selection must also be omitted from the saved order and preferences.
func (p *plan) selectAuthors(repo *git.Repository, ids []string) error {
	if ids == nil {
		return nil
	}
	selected, keep := map[string]bool{}, map[string]bool{}
	for _, id := range ids {
		if p.live[id].Kind != "author" {
			return library.InvalidField("authorIds")
		}
		selected[id] = true
	}
	for id, item := range p.live {
		if item.Kind == "author" && (selected[id] || p.base[id].Kind == "author") {
			keep[id] = true
		}
		if item.AuthorID != "" && !selected[item.AuthorID] {
			delete(p.live, id)
		}
	}
	for id, item := range p.base {
		if !keep[item.AuthorID] || selected[item.AuthorID] {
			continue
		}
		if item.Kind == "author" {
			if p.live[item.PlatformID].Kind != "platform" {
				return library.ErrConflict
			}
			r, err := readManifest(repo, plumbing.NewHash(item.hash))
			if err != nil {
				return err
			}
			item.SnapshotRecord = r
		}
		p.live[id] = item
	}
	for _, item := range p.live {
		if item.Kind == "library" || item.Kind == "author" {
			r, err := library.FilterSnapshot(item.SnapshotRecord, keep)
			if err != nil {
				return err
			}
			p.live.add(r)
		}
	}
	return nil
}

func (s *Service) originals(ctx context.Context, t *tasks.Task, repo *git.Repository, p plan) error {
	var total, done int64
	for _, item := range p.live {
		for _, f := range item.Files {
			if h, ok := p.files[f.ID]; ok {
				if err := repo.Storer.HasEncodedObject(h); err == nil {
					continue
				}
				delete(p.files, f.ID)
			}
			total += f.Size
		}
	}
	free, err := host.FreeSpace(s.history)
	if err != nil {
		return err
	}
	if need := uint64(total) + uint64((total+19)/20); need > free {
		t.Report(nil, int64(need-free), nil)
		return tasks.Fail("diskFull", errors.New("insufficient space for snapshot"))
	}
	t.Progress("writing", 0, total)
	for _, item := range p.live {
		for _, f := range item.Files {
			if _, ok := p.files[f.ID]; ok {
				continue
			}
			h, err := s.writeMedia(ctx, item, f, func(n int64) { t.Progress("writing", done+n, total) })
			if err != nil {
				return err
			}
			if err := s.db.Write(ctx, func(tx *sql.Tx) error { return remember(ctx, tx, objects{f.ID: h}) }); err != nil {
				return err
			}
			p.files[f.ID] = h
			done += f.Size
		}
	}
	return nil
}

func newSnapshot(name string, p plan, changes Counts) Snapshot {
	x := Snapshot{ID: "snapshot_" + ulid.Make().String(), Name: name, CreatedAt: time.Now().Truncate(time.Millisecond), Source: "created", Changes: Summary{changes, p.previous.ID}, Previews: []string{}}
	for _, id := range slices.Sorted(maps.Keys(p.live)) {
		item := p.live[id]
		switch item.Kind {
		case "author":
			x.AuthorCount++
		case "post":
			x.PostCount++
		}
		for _, f := range item.Files {
			if f.Kind == "image" && len(x.Previews) < 4 {
				x.Previews = append(x.Previews, f.ID)
			}
		}
	}
	return x
}

func (s *Service) create(ctx context.Context, t *tasks.Task, in CreateRequest, loading bool, after func() error) error {
	exclusive := s.gate.Publish
	if loading {
		exclusive = s.gate.Switch
	}
	retry := errors.New("snapshot inputs changed")
	for {
		rev := s.bus.Revision()
		t.Progress("scanning", 0, 0)
		p, err := s.scan(ctx)
		if err != nil {
			return err
		}
		var repo *git.Repository
		if len(p.base) > 0 {
			repo, err = s.repository(false)
			if err != nil {
				return err
			}
		}
		if err = p.selectAuthors(repo, in.AuthorIDs); err != nil {
			return err
		}
		if in.AuthorIDs != nil {
			var headers []library.SnapshotRecord
			for _, e := range p.live {
				if e.Kind == "library" || e.Kind == "author" {
					headers = append(headers, e.SnapshotRecord)
				}
			}
			if err := library.ValidateSnapshot(headers); err != nil {
				return err
			}
		}
		delta := compare(p.base, p.live).Counts
		if delta == (Counts{}) {
			if !loading {
				return tasks.Fail("nothing", errors.New("no changes to save"))
			}
			err = exclusive(ctx, func() error {
				if s.bus.Revision() != rev {
					return retry
				}
				return after()
			})
			if err == retry {
				continue
			}
			return err
		}
		if repo == nil {
			repo, err = s.repository(true)
			if err != nil {
				return err
			}
		}
		if err = s.originals(ctx, t, repo, p); err != nil {
			if errors.Is(err, os.ErrNotExist) && s.bus.Revision() != rev {
				continue
			}
			return err
		}
		tree, err := makeTree(ctx, repo, p.live, p.files)
		if err != nil {
			return err
		}
		if !p.previous.hash.IsZero() && p.previous.hash != p.current {
			previous, _, err := readCatalog(ctx, repo, p.previous.hash)
			if err != nil {
				return err
			}
			delta = compare(previous, p.live).Counts
		}
		x := newSnapshot(in.Name, p, delta)
		err = exclusive(ctx, func() error {
			if rev != s.bus.Revision() {
				return retry
			}
			if !loading {
				if err := t.Commit(); err != nil {
					return err
				}
			}
			if err := s.publish(context.WithoutCancel(ctx), repo, x, tree, p); err != nil {
				return err
			}
			s.changed()
			if after != nil {
				return after()
			}
			return nil
		})
		if err != retry {
			return err
		}
	}
}

func (s *Service) publish(ctx context.Context, repo *git.Repository, x Snapshot, tree plumbing.Hash, p plan) error {
	data, err := json.Marshal(x)
	if err != nil {
		return err
	}
	sign := object.Signature{Name: "PostPock", Email: "postpock@localhost", When: x.CreatedAt}
	commit := object.Commit{Author: sign, Committer: sign, Message: string(data) + "\n", TreeHash: tree}
	if !p.current.IsZero() {
		commit.ParentHashes = []plumbing.Hash{p.current}
	}
	obj := repo.Storer.NewEncodedObject()
	if err = commit.Encode(obj); err != nil {
		return err
	}
	x.hash, err = repo.Storer.SetEncodedObject(obj)
	if err != nil {
		return err
	}
	head, err := repo.Storer.Reference(plumbing.HEAD)
	if err != nil {
		return err
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference(x.ref(), x.hash)); err != nil {
		return err
	}
	if err := updateHead(repo, []Snapshot{x}); err != nil {
		return errors.Join(err, repo.Storer.RemoveReference(x.ref()))
	}
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := x.save(ctx, tx); err != nil {
			return err
		}
		if err := state(ctx, tx, "snapshotAnchor", x.ID); err != nil {
			return err
		}
		return updateBaseline(ctx, tx, x.ID, p.base, p.live)
	})
	if err != nil {
		return errors.Join(err, repo.Storer.SetReference(head), repo.Storer.RemoveReference(x.ref()))
	}
	return nil
}
