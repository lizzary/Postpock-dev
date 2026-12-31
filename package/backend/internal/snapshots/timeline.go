package snapshots

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/oklog/ulid/v2"

	"postpock"
	"postpock/internal/events"
	"postpock/internal/library"
	"postpock/internal/workspace"
)

// The previous visible item need not be a Git parent. It can change when
// snapshots are hidden, restored or brought in from a different timeline.
type Summary struct {
	Counts
	PreviousID string `json:"previousId,omitempty"`
}

type Snapshot struct {
	DatabaseID  string    `json:"databaseId,omitempty"`
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	CreatedAt   time.Time `json:"createdAt"`
	Source      string    `json:"source"`
	AuthorCount int       `json:"authorCount"`
	PostCount   int       `json:"postCount"`
	Changes     Summary   `json:"changes"`
	Previews    []string  `json:"previews"`
	hash        plumbing.Hash
	hidden      bool
}
type Timeline struct {
	Snapshots      []Snapshot `json:"snapshots"`
	CurrentID      *string    `json:"currentId"`
	Bytes          int64      `json:"bytes"`
	EstimatedBytes int64      `json:"estimatedBytes"`
	Working        Changes    `json:"working"`
}

func state(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO app_state(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}
func getState(ctx context.Context, tx *sql.Tx, key string) (string, error) {
	var v string
	err := tx.QueryRowContext(ctx, "SELECT coalesce((SELECT value FROM app_state WHERE key=?),'')", key).Scan(&v)
	return v, err
}
func timeline(ctx context.Context, tx *sql.Tx) ([]Snapshot, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,name,created_at,source,commit_hash,authors,posts,changes,previews FROM snapshots WHERE NOT hidden ORDER BY created_at DESC,id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Snapshot{}
	for rows.Next() {
		var x Snapshot
		var ms int64
		var hash string
		var changes, previews []byte
		if err := rows.Scan(&x.ID, &x.Name, &ms, &x.Source, &hash, &x.AuthorCount, &x.PostCount, &changes, &previews); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(changes, &x.Changes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(previews, &x.Previews); err != nil {
			return nil, err
		}
		x.CreatedAt = time.UnixMilli(ms)
		x.hash = plumbing.NewHash(hash)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) List(ctx context.Context) (Timeline, error) {
	var out Timeline
	if err := s.ensure(ctx); err != nil {
		return out, err
	}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		if out.Snapshots, err = timeline(ctx, tx); err != nil {
			return err
		}
		id, err := getState(ctx, tx, "snapshotCurrent")
		if err != nil {
			return err
		}
		if id != "" {
			out.CurrentID = &id
		}
		base, err := baseline(ctx, tx)
		if err != nil {
			return err
		}
		live, err := working(ctx, tx)
		if err != nil {
			return err
		}
		out.Working = compare(base, live)
		if len(out.Snapshots) == 0 {
			for _, e := range live {
				for _, f := range e.Files {
					out.EstimatedBytes += f.Size
				}
			}
			out.EstimatedBytes += (out.EstimatedBytes + 19) / 20
		}
		return out.Working.livePosts(ctx, tx)
	})
	if err == nil {
		out.Bytes, err = s.Size(ctx)
	}
	return out, err
}
func (s *Service) Size(ctx context.Context) (int64, error) {
	s.sizeMu.Lock()
	defer s.sizeMu.Unlock()
	if s.bytes >= 0 {
		return s.bytes, nil
	}
	var total int64
	err := fs.WalkDir(s.root.FS(), "history", func(name string, d fs.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	if err == nil {
		s.bytes = total
	}
	return total, err
}
func (s *Service) changed() {
	s.invalidateSize()
	s.bus.Publish(events.Change{Topic: events.Snapshots})
	s.bus.Publish(events.Change{Topic: events.Stats})
}

func (s *Service) invalidateSize() {
	s.sizeMu.Lock()
	s.bytes = -1
	s.sizeMu.Unlock()
}
func (x Snapshot) ref() plumbing.ReferenceName {
	prefix := "refs/heads/"
	if x.hidden {
		prefix += "hidden/"
	}
	if x.Source == "imported" {
		prefix += "imported/"
	} else {
		prefix += "snapshots/"
	}
	return plumbing.ReferenceName(prefix + x.hash.String())
}
func (x Snapshot) save(ctx context.Context, tx *sql.Tx) error {
	changes, _ := json.Marshal(x.Changes)
	previews, _ := json.Marshal(x.Previews)
	_, err := tx.ExecContext(ctx, `INSERT INTO snapshots(id,name,created_at,source,commit_hash,hidden,authors,posts,changes,previews)
 VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET hidden=excluded.hidden,changes=excluded.changes`,
		x.ID, x.Name, x.CreatedAt.UnixMilli(), x.Source, x.hash.String(), x.hidden, x.AuthorCount, x.PostCount, string(changes), string(previews))
	return err
}
func parseCommit(c *object.Commit) (Snapshot, error) {
	var x Snapshot
	if err := json.Unmarshal([]byte(c.Message), &x); err != nil {
		return x, errCorrupt
	}
	id, ok := strings.CutPrefix(x.ID, "snapshot_")
	if _, err := ulid.ParseStrict(id); !ok || err != nil || x.CreatedAt.IsZero() || x.Source != "created" || !validName(x.Name) || x.AuthorCount < 0 || x.PostCount < 0 || len(x.Previews) > 4 {
		return x, errCorrupt
	}
	x.hash = c.Hash
	x.CreatedAt = x.CreatedAt.Local()
	return x, nil
}

func updateHead(repo *git.Repository, list []Snapshot) error {
	for _, x := range list {
		if !x.hidden {
			return repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, x.ref()))
		}
	}
	return nil
}

func byTime(a, b Snapshot) int {
	return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), strings.Compare(b.ID, a.ID))
}

func refreshTimeline(ctx context.Context, tx *sql.Tx, repo *git.Repository) error {
	list, err := timeline(ctx, tx)
	if err != nil {
		return err
	}
	for i, x := range list {
		var previous Snapshot
		if i+1 < len(list) {
			previous = list[i+1]
		}
		if x.Changes.PreviousID == previous.ID {
			continue
		}
		var before catalog
		if previous.ID != "" {
			if before, _, err = readCatalog(ctx, repo, previous.hash); err != nil {
				return err
			}
		}
		after, _, err := readCatalog(ctx, repo, x.hash)
		if err != nil {
			return err
		}
		x.Changes = Summary{compare(before, after).Counts, previous.ID}
		if err = x.save(ctx, tx); err != nil {
			return err
		}
	}
	return updateHead(repo, list)
}

// The first snapshot operation reconciles refs. A failed attempt is
// retryable without reopening the live database.
func (s *Service) ensure(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ready {
		return nil
	}
	if err := s.reconcile(ctx); err != nil {
		return fmt.Errorf("reconcile snapshots: %w", err)
	}
	s.ready = true
	return nil
}

// Imported history may have no anchor at all. Check every referenced
// database (including hidden refs) before changing Git or the projection.
// Creation and import validate the database before publishing its immutable
// commit, so a projection checked by this build can skip known hashes.
func (s *Service) checkVersions(ctx context.Context, repo *git.Repository, commits []*object.Commit, known map[string]bool) error {
	src, err := fs.Sub(s.root.FS(), "history")
	if err != nil {
		return err
	}
	var packs map[plumbing.Hash]databasePack
	checked := make(map[plumbing.Hash]bool)
	check := func(co *object.Commit) error {
		tree, err := repo.TreeObject(co.TreeHash)
		if err != nil {
			return err
		}
		entry, err := tree.FindEntry(databaseName)
		if err != nil {
			return fmt.Errorf("missing snapshot.db: %w", err)
		}
		if checked[entry.Hash] {
			return nil
		}
		pack, ok := packs[entry.Hash]
		if !ok {
			return fmt.Errorf("missing snapshot.db pack for %s", entry.Hash)
		}
		if err := pack.checkVersion(ctx, src, filepath.Join(s.root.Name(), "temp")); err != nil {
			return err
		}
		checked[entry.Hash] = true
		return nil
	}
	for _, co := range commits {
		if known[co.Hash.String()] {
			continue
		}
		if packs == nil {
			packs, err = databasePacks(ctx, src)
			if err != nil {
				return err
			}
		}
		if err := check(co); err != nil {
			return about(co, fmt.Errorf("commit %s: %w", co.Hash, err))
		}
	}
	return nil
}

// The repository is authoritative. Rebuild the SQLite projection even when
// history was copied from another machine or a ref changed before a crash.
func (s *Service) reconcile(ctx context.Context) error {
	repo, err := s.repository(false)
	var all []Snapshot
	var commits []*object.Commit
	if err == nil {
		refs, err := repo.Branches()
		if err != nil {
			return err
		}
		err = refs.ForEach(func(ref *plumbing.Reference) error {
			co, err := repo.CommitObject(ref.Hash())
			if err != nil {
				return err
			}
			x, err := parseCommit(co)
			if err != nil {
				return err
			}
			x.hidden = strings.HasPrefix(ref.Name().Short(), "hidden/")
			if strings.Contains(ref.Name().String(), "/imported/") {
				x.Source = "imported"
			}
			if ref.Name() != x.ref() || ref.Hash() != x.hash {
				return errCorrupt
			}
			all = append(all, x)
			commits = append(commits, co)
			return ctx.Err()
		})
		if err != nil {
			return err
		}
		slices.SortFunc(all, byTime)
	} else if !errors.Is(err, git.ErrRepositoryNotExists) {
		return err
	}
	var anchor string
	known := make(map[string]bool)
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		if repo == nil {
			var existing bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM snapshots)").Scan(&existing); err != nil {
				return err
			}
			if existing {
				return fmt.Errorf("%w: missing snapshot repository", errCorrupt)
			}
			entries, err := fs.ReadDir(s.root.FS(), "history")
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if len(entries) > 0 {
				return fmt.Errorf("%w: unrecognized snapshot repository", errCorrupt)
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT commit_hash FROM snapshots
			WHERE (SELECT value FROM app_state WHERE key='snapshotCheckedWith')=?`, postpock.Version())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var hash string
			if err := rows.Scan(&hash); err != nil {
				return err
			}
			known[hash] = true
		}
		if err := rows.Err(); err != nil {
			return err
		}
		anchor, err = getState(ctx, tx, "snapshotAnchor")
		return err
	})
	if err != nil || repo == nil {
		return err
	}
	var base catalog
	var files objects
	current := ""
	if index := slices.IndexFunc(all, func(x Snapshot) bool { return x.ID == anchor }); index >= 0 {
		for _, x := range all[index:] {
			if x.hidden {
				continue
			}
			current = x.ID
			if base, files, err = readCatalog(ctx, repo, x.hash); err != nil {
				return err
			}
			known[x.hash.String()] = true
			break
		}
	} else if anchor != "" {
		return fmt.Errorf("%w: missing snapshot anchor %s", errCorrupt, anchor)
	}
	if err := s.checkVersions(ctx, repo, commits, known); err != nil {
		return fmt.Errorf("%w: %w", errCorrupt, err)
	}
	if err := syncShallow(repo, commits); err != nil {
		return err
	}
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM snapshots"); err != nil {
			return err
		}
		for _, x := range all {
			if err := x.save(ctx, tx); err != nil {
				return err
			}
		}
		if len(all) > 0 {
			if err := refreshTimeline(ctx, tx, repo); err != nil {
				return err
			}
		}
		if err := remember(ctx, tx, files); err != nil {
			return err
		}
		if err := state(ctx, tx, "snapshotAnchor", anchor); err != nil {
			return err
		}
		if err := state(ctx, tx, "snapshotCheckedWith", postpock.Version()); err != nil {
			return err
		}
		return setBaseline(ctx, tx, current, base)
	})
	return err
}

var ErrLast = errors.New("confirmation required for final snapshot")

// Keep the actual anchor even when it is hidden. The effective baseline is
// the closest visible snapshot at or before it; undo needs no separate stack.
func (s *Service) Visibility(ctx context.Context, id string, hide, confirm bool) (bool, error) {
	if err := s.ensure(ctx); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var x Snapshot
	var count int
	var hash string
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT id,source,commit_hash,hidden,(SELECT count(*) FROM snapshots WHERE NOT hidden) FROM snapshots WHERE id=?`, id).Scan(&x.ID, &x.Source, &hash, &x.hidden, &count)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, library.ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if x.hidden == hide {
		return false, library.ErrConflict
	}
	if hide && count == 1 {
		if s.busy() {
			return false, workspace.ErrBusy
		}
		if !confirm {
			return false, ErrLast
		}
		// Rename before clearing the projection: interruption cannot leave a
		// half-deleted repository in service. The workspace sweeps temp at startup.
		trash := "temp/history-" + ulid.Make().String()
		if err := s.root.Rename("history", trash); err != nil {
			return false, err
		}
		err = s.db.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `DELETE FROM snapshots; DELETE FROM snapshot_baseline; DELETE FROM snapshot_objects; DELETE FROM app_state WHERE key IN ('snapshotAnchor','snapshotCurrent','snapshotLoading','snapshotCheckedWith')`)
			return err
		})
		if err != nil {
			return false, errors.Join(err, s.root.Rename(trash, "history"))
		}
		s.changed()
		return true, s.root.RemoveAll(trash)
	}
	repo, err := s.repository(false)
	if err != nil {
		return false, err
	}
	x.hash = plumbing.NewHash(hash)
	if err := s.moveRef(x, hide); err != nil {
		return false, err
	}
	x.hidden = hide
	if err := s.adjust(ctx, repo, x); err != nil {
		return false, errors.Join(err, s.moveRef(x, !hide))
	}
	s.changed()
	return false, nil
}

// Refs are loose files. Renaming keeps a single authoritative entry even
// if the process stops before the SQLite projection can be updated.
func (s *Service) moveRef(x Snapshot, hidden bool) error {
	old := "history/" + x.ref().String()
	x.hidden = hidden
	next := "history/" + x.ref().String()
	if err := s.root.MkdirAll(path.Dir(next), 0700); err != nil {
		return err
	}
	return s.root.Rename(old, next)
}

func effectiveBase(ctx context.Context, tx *sql.Tx) (string, string, error) {
	var next, hash string
	err := tx.QueryRowContext(ctx, `SELECT s.id,s.commit_hash FROM snapshots s JOIN snapshots a ON a.id=(SELECT value FROM app_state WHERE key='snapshotAnchor')
		WHERE NOT s.hidden AND (s.created_at,s.id)<=(a.created_at,a.id) ORDER BY s.created_at DESC,s.id DESC LIMIT 1`).Scan(&next, &hash)
	if err == sql.ErrNoRows {
		err = nil
	}
	return next, hash, err
}

func (s *Service) adjust(ctx context.Context, repo *git.Repository, x Snapshot) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE snapshots SET hidden=? WHERE id=?", x.hidden, x.ID); err != nil {
			return err
		}
		if err := refreshTimeline(ctx, tx, repo); err != nil {
			return err
		}
		current, err := getState(ctx, tx, "snapshotCurrent")
		if err != nil {
			return err
		}
		next, hash, err := effectiveBase(ctx, tx)
		if err != nil {
			return err
		}
		if next == current {
			return nil
		}
		var base catalog
		if next != "" {
			var files objects
			base, files, err = readCatalog(ctx, repo, plumbing.NewHash(hash))
			if err != nil {
				return err
			}
			if err = remember(ctx, tx, files); err != nil {
				return err
			}
		}
		return setBaseline(ctx, tx, next, base)
	})
}
