package snapshots

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"postpock/internal/host"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

type ArchiveRequest struct {
	Path string   `json:"path"`
	IDs  []string `json:"ids"`
}
type Archived struct {
	Snapshot
	Exists bool `json:"exists"`
}

func (s *Service) Inspect(ctx context.Context, path string) ([]Archived, error) {
	if err := s.ensure(ctx); err != nil {
		return nil, err
	}
	f, ar, err := openArchive(ctx, path)
	if err != nil {
		if errors.Is(err, errInvalidArchive) {
			return nil, fmt.Errorf("%w: %w", library.InvalidField("path"), err)
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, library.ErrNotFound
		}
		if errors.Is(err, host.ErrPath) || errors.Is(err, host.ErrNetwork) {
			return nil, library.InvalidField("path")
		}
		return nil, err
	}
	defer f.Close()
	commits, err := ar.commits(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", library.InvalidField("path"), err)
	}
	// Check the databases without unpacking any original media. Import
	// still verifies the selected content, since the archive can change.
	for _, pack := range ar.packs {
		if err := pack.checkVersion(ctx, ar.zip, filepath.Join(s.root.Name(), "temp")); err != nil {
			return nil, fmt.Errorf("%w: inspect snapshot.db %s: %w", errCorrupt, pack.blob, err)
		}
	}
	out := make([]Archived, 0, len(commits))
	seen := map[string]bool{}
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		for _, co := range commits {
			x, err := parseCommit(co)
			if err != nil {
				return fmt.Errorf("%w: %w", library.InvalidField("path"), err)
			}
			if seen[x.ID] {
				return fmt.Errorf("%w: duplicate snapshot %s", library.InvalidField("path"), x.ID)
			}
			seen[x.ID] = true
			var exists bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM snapshots WHERE commit_hash=? AND NOT hidden)", x.hash.String()).Scan(&exists); err != nil {
				return err
			}
			out = append(out, Archived{x, exists})
		}
		return nil
	})
	slices.SortFunc(out, func(a, b Archived) int { return byTime(a.Snapshot, b.Snapshot) })
	return out, err
}

func (s *Service) Transfer(ctx context.Context, in ArchiveRequest, importing bool) (Accepted, error) {
	if in.Path == "" {
		return Accepted{}, library.InvalidField("path")
	}
	if len(in.IDs) == 0 && (!importing || in.IDs != nil) {
		return Accepted{}, library.InvalidField("ids")
	}
	kind := "export"
	var list []Snapshot
	if importing {
		kind = "import"
		values, err := s.Inspect(ctx, in.Path)
		if err != nil {
			return Accepted{}, err
		}
		for _, v := range values {
			list = append(list, v.Snapshot)
		}
	} else {
		if err := s.ensure(ctx); err != nil {
			return Accepted{}, err
		}
		err := s.db.Read(ctx, func(tx *sql.Tx) error {
			var err error
			list, err = timeline(ctx, tx)
			return err
		})
		if err != nil {
			return Accepted{}, err
		}
	}
	byID := map[string]string{}
	var hashes []string
	for _, x := range list {
		byID[x.ID] = x.hash.String()
		if in.IDs == nil {
			hashes = append(hashes, x.hash.String())
		}
	}
	for _, id := range in.IDs {
		hash, ok := byID[id]
		if !ok {
			return Accepted{}, library.InvalidField("ids")
		}
		hashes = append(hashes, hash)
		delete(byID, id)
	}
	return s.submit(kind, "", "items", func(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
		stage := "packing"
		if importing {
			stage = "importing"
		}
		progress := func(done, total int64) { t.Progress(stage, done, total) }
		if importing {
			defer s.changed()
			if err := s.importSnapshots(ctx, t, in.Path, hashes, progress); err != nil {
				return nil, err
			}
		} else {
			repo, err := s.repository(false)
			if err != nil {
				return nil, err
			}
			for _, hash := range hashes {
				if _, _, err := readCatalog(ctx, repo, plumbing.NewHash(hash)); err != nil {
					return nil, fmt.Errorf("%w: export %s: %w", errCorrupt, hash, err)
				}
			}
			path, err := exportArchive(ctx, s.history, in.Path, hashes, progress, t.Commit)
			if err != nil {
				return nil, err
			}
			t.SetPath(path)
		}
		return tasks.Result{"snapshots": int64(len(hashes))}, nil
	})
}

func (s *Service) importSnapshots(ctx context.Context, t *tasks.Task, path string, hashes []string, progress func(int64, int64)) error {
	repo, err := s.repository(true)
	if err != nil {
		return err
	}
	commits, err := importArchive(ctx, s.history, path, hashes, progress)
	if err != nil {
		return err
	}
	if storage, ok := repo.Storer.(*filesystem.Storage); ok {
		storage.Reindex()
	}
	items := make([]Snapshot, 0, len(commits))
	files := objects{}
	for _, co := range commits {
		x, err := parseCommit(co)
		if err != nil {
			return err
		}
		c, media, err := readCatalog(ctx, repo, x.hash)
		if err != nil {
			return err
		}
		var authors, posts int
		for _, r := range c {
			switch r.Kind {
			case "author":
				authors++
			case "post":
				posts++
			}
		}
		if authors != x.AuthorCount || posts != x.PostCount || !validPreviews(x, c, media) {
			return errCorrupt
		}
		if err := s.checkFiles(ctx, c); err != nil {
			return err
		}
		for id, h := range media {
			if old, ok := files[id]; ok && old != h {
				return errCorrupt
			}
			files[id] = h
		}
		x.Source = "imported"
		items = append(items, x)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := t.Commit(); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := remember(ctx, tx, files); err != nil {
			return err
		}
		var publish, restore []Snapshot
		for _, x := range items {
			var hash, source string
			var hidden bool
			err := tx.QueryRowContext(ctx, "SELECT commit_hash,hidden,source FROM snapshots WHERE id=?", x.ID).Scan(&hash, &hidden, &source)
			switch {
			case err == sql.ErrNoRows:
				publish = append(publish, x)
			case err != nil:
				return err
			case hash != x.hash.String():
				return library.ErrConflict
			case hidden:
				x.Source = source
				restore = append(restore, x)
			}
			if err := x.save(ctx, tx); err != nil {
				return err
			}
		}
		rows, err := tx.QueryContext(ctx, "SELECT commit_hash FROM snapshots")
		if err != nil {
			return err
		}
		defer rows.Close()
		var all []*object.Commit
		for rows.Next() {
			var hash string
			if err := rows.Scan(&hash); err != nil {
				return err
			}
			co, err := repo.CommitObject(plumbing.NewHash(hash))
			if err != nil {
				return err
			}
			all = append(all, co)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := syncShallow(repo, all); err != nil {
			return err
		}
		for _, x := range publish {
			if err := repo.Storer.SetReference(plumbing.NewHashReference(x.ref(), x.hash)); err != nil {
				return err
			}
		}
		for _, x := range restore {
			x.hidden = true
			if err := s.moveRef(x, false); err != nil {
				return err
			}
		}
		// Importing an item which used to be hidden must not silently
		// select it as the working baseline on the next restart.
		current, err := getState(ctx, tx, "snapshotCurrent")
		if err != nil {
			return err
		}
		next, _, err := effectiveBase(ctx, tx)
		if err != nil {
			return err
		}
		if next != current {
			if err := state(ctx, tx, "snapshotAnchor", current); err != nil {
				return err
			}
		}
		return refreshTimeline(ctx, tx, repo)
	})
}
