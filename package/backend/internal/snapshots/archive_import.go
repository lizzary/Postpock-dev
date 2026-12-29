package snapshots

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/oklog/ulid/v2"

	"postpock/internal/host"
)

type snapshotArchive struct {
	ids     []string
	objects map[plumbing.Hash]*zip.File
	zip     *zip.Reader
	packs   map[plumbing.Hash]databasePack
}

func openArchive(ctx context.Context, filename string) (*os.File, *snapshotArchive, error) {
	if !strings.EqualFold(filepath.Ext(filename), ".ppsnap") || !filepath.IsLocal(filepath.Base(filename)) {
		return nil, nil, host.ErrPath
	}
	dir, err := host.LocalPath(filepath.Dir(filename))
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(filepath.Join(dir, filepath.Base(filename)))
	if err != nil {
		return nil, nil, err
	}
	ar, err := indexArchive(ctx, f)
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, ar, nil
}

// No entry names are used as output paths. Regenerate refs, HEAD and shallow
// from the selected commits, and never install a config supplied by a ZIP.
func indexArchive(ctx context.Context, f *os.File) (*snapshotArchive, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, host.ErrPath
	}
	if _, err := host.LocalFilePath(f); err != nil {
		return nil, err
	}
	r, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidArchive, err)
	}
	ar := &snapshotArchive{objects: make(map[plumbing.Hash]*zip.File), zip: r}
	packFiles := 0
	seen := make(map[string]bool)
	for _, e := range r.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !e.Mode().IsRegular() || seen[e.Name] {
			return nil, errInvalidArchive
		}
		seen[e.Name] = true
		switch {
		case e.Name == "config", e.Name == "HEAD", e.Name == "shallow":
		case strings.HasPrefix(e.Name, "objects/pack/pack-"):
			packFiles++
		case strings.HasPrefix(e.Name, "objects/"):
			h := plumbing.NewHash(strings.ReplaceAll(strings.TrimPrefix(e.Name, "objects/"), "/", ""))
			if h.IsZero() || e.Name != archiveObjectPath(h) {
				return nil, errInvalidArchive
			}
			ar.objects[h] = e
		case strings.HasPrefix(e.Name, archiveHeads):
			id := strings.TrimPrefix(e.Name, archiveHeads)
			if !plumbing.IsHash(id) || e.UncompressedSize64 != 41 {
				return nil, errInvalidArchive
			}
			rc, err := e.Open()
			if err != nil {
				return nil, errInvalidArchive
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil || string(data) != id+"\n" {
				return nil, errInvalidArchive
			}
			ar.ids = append(ar.ids, id)
		default:
			return nil, errInvalidArchive
		}
	}
	if len(ar.ids) == 0 || !seen["HEAD"] || !seen["config"] {
		return nil, errInvalidArchive
	}
	ar.packs, err = databasePacks(ctx, r)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidArchive, err)
	}
	if len(ar.packs) == 0 {
		return nil, fmt.Errorf("%w: missing snapshot.db pack", errInvalidArchive)
	}
	if packFiles != len(ar.packs)*2 {
		return nil, errInvalidArchive
	}
	for hash, p := range ar.packs {
		if ar.objects[hash] != nil || !seen[p.base()+".pack"] || !seen[p.base()+".idx"] {
			return nil, errInvalidArchive
		}
	}
	slices.Sort(ar.ids)
	return ar, nil
}

func (ar *snapshotArchive) copy(ctx context.Context, h plumbing.Hash, kind plumbing.ObjectType, dst io.Writer) (*plumbing.MemoryObject, error) {
	entry := ar.objects[h]
	if entry == nil {
		return nil, fmt.Errorf("%w: missing object %s", errInvalidArchive, h)
	}
	src, err := entry.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidArchive, err)
	}
	defer src.Close()
	obj, err := copyLooseObject(ctx, dst, src, h, kind)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidArchive, err)
	}
	return obj, nil
}

func inspectArchive(ctx context.Context, filename string) ([]*object.Commit, error) {
	f, ar, err := openArchive(ctx, filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	commits := make([]*object.Commit, 0, len(ar.ids))
	for _, id := range ar.ids {
		obj, err := ar.copy(ctx, plumbing.NewHash(id), plumbing.CommitObject, io.Discard)
		if err != nil {
			return nil, err
		}
		c, err := object.DecodeCommit(nil, obj)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errInvalidArchive, err)
		}
		commits = append(commits, c)
	}
	return commits, nil
}

func importArchive(ctx context.Context, history, filename string, ids []string, progress func(int64, int64)) ([]*object.Commit, error) {
	f, ar, err := openArchive(ctx, filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if len(ids) == 0 {
		ids = ar.ids
	}
	for _, id := range ids {
		if _, ok := slices.BinarySearch(ar.ids, id); !ok {
			return nil, errInvalidArchive
		}
	}
	// The library cleans temp on restart. Until verification finishes even
	// incomplete trees and commits remain outside Git's object database.
	root, err := os.OpenRoot(filepath.Dir(history))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	repo, err := root.OpenRoot(filepath.Base(history))
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	local, err := databasePacks(ctx, repo.FS())
	if err != nil {
		return nil, err
	}
	stage := "temp/snapshot-" + ulid.Make().String()
	if err := root.MkdirAll(stage, 0700); err != nil {
		return nil, err
	}
	defer root.RemoveAll(stage)
	var staged []plumbing.Hash
	var pending []databasePack
	visited := 0
	target := func(h plumbing.Hash) string { return filepath.Base(history) + "/" + archiveObjectPath(h) }
	commits, err := transferArchive(ctx, ids, progress, func(h plumbing.Hash, kind plumbing.ObjectType, database bool) (*plumbing.MemoryObject, error) {
		visited++
		if database {
			p, ok := ar.packs[h]
			if !ok {
				return nil, fmt.Errorf("%w: missing snapshot.db pack", errInvalidArchive)
			}
			if existing, ok := local[h]; ok {
				if err := p.copy(ctx, ar.zip, io.Discard); err != nil {
					return nil, err
				}
				return nil, existing.copy(ctx, repo.FS(), io.Discard)
			}
			dst, err := root.OpenFile(stage+"/"+h.String(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return nil, err
			}
			if err = p.copy(ctx, ar.zip, dst); err == nil {
				err = dst.Sync()
			}
			if err = errors.Join(err, dst.Close()); err != nil {
				return nil, err
			}
			pending = append(pending, p)
			return nil, nil
		}
		if info, err := root.Lstat(target(h)); err == nil {
			if !info.Mode().IsRegular() {
				return nil, host.ErrPath
			}
			// A local copy never exempts the incoming object from verification.
			return ar.copy(ctx, h, kind, io.Discard)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		dst, err := root.OpenFile(stage+"/"+h.String(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		obj, err := ar.copy(ctx, h, kind, dst)
		err = errors.Join(err, dst.Close())
		if err == nil {
			staged = append(staged, h)
		}
		return obj, err
	})
	if err != nil {
		return nil, err
	}
	if len(ids) == len(ar.ids) && visited != len(ar.objects)+len(ar.packs) {
		return nil, errInvalidArchive
	}
	if err := repo.MkdirAll("objects/pack", 0700); err != nil {
		return nil, err
	}
	for _, p := range pending {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := p.install(root, stage+"/"+p.blob.String(), filepath.Base(history)+"/"); err != nil {
			return nil, err
		}
	}
	dirs := make(map[string]bool)
	for _, h := range slices.Backward(staged) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dst := target(h)
		if dir := path.Dir(dst); !dirs[dir] {
			if err := root.MkdirAll(dir, 0700); err != nil {
				return nil, err
			}
			dirs[dir] = true
		}
		if err := root.Rename(stage+"/"+h.String(), dst); err != nil {
			return nil, err
		}
	}
	return commits, nil
}
