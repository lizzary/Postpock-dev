package snapshots

import (
	"archive/zip"
	"bufio"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"postpock/internal/host"
)

const archiveHeads = "refs/heads/snapshots/"

var errInvalidArchive = errors.New("invalid snapshot archive")

// The boundary belongs to the child whose parent is absent. A later import
// can reconnect the history, so rebuild it from all refs, including hidden ones.
func shallowHashes(commits []*object.Commit) []plumbing.Hash {
	present := make(map[plumbing.Hash]bool, len(commits))
	for _, c := range commits {
		present[c.Hash] = true
	}
	var hashes []plumbing.Hash
	for _, c := range commits {
		for _, parent := range c.ParentHashes {
			if !present[parent] {
				hashes = append(hashes, c.Hash)
				break
			}
		}
	}
	plumbing.HashesSort(hashes)
	return hashes
}

func syncShallow(repo *git.Repository, commits []*object.Commit) error {
	hashes := shallowHashes(commits)
	if len(hashes) == 0 {
		// Even an empty shallow file makes Git treat the repository as shallow.
		if storage, ok := repo.Storer.(*filesystem.Storage); ok {
			err := storage.Filesystem().Remove("shallow")
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
	}
	old, err := repo.Storer.Shallow()
	if err == nil && slices.Equal(old, hashes) {
		return nil
	}
	return repo.Storer.SetShallow(hashes)
}

func archiveObjectPath(hash plumbing.Hash) string {
	h := hash.String()
	return "objects/" + h[:2] + "/" + h[2:]
}

// Walk only selected commits and their trees, never their parents. Each
// object is transferred once even when many snapshots share a subtree.
func transferArchive(ctx context.Context, ids []string, progress func(int64, int64),
	copyObject func(plumbing.Hash, plumbing.ObjectType, bool) (*plumbing.MemoryObject, error),
) ([]*object.Commit, error) {
	if len(ids) == 0 {
		return nil, errInvalidArchive
	}
	var pending []plumbing.Hash
	seen := make(map[plumbing.Hash]plumbing.ObjectType)
	add := func(h plumbing.Hash, kind plumbing.ObjectType) error {
		if h.IsZero() {
			return errInvalidArchive
		}
		if prev, ok := seen[h]; ok {
			if prev != kind || kind == plumbing.CommitObject {
				return errInvalidArchive
			}
			return nil
		}
		seen[h] = kind
		pending = append(pending, h)
		return nil
	}
	for _, id := range ids {
		h := plumbing.NewHash(id)
		if h.String() != id || add(h, plumbing.CommitObject) != nil {
			return nil, errInvalidArchive
		}
	}
	var commits []*object.Commit
	roots := make(map[plumbing.Hash]bool)
	databases := make(map[plumbing.Hash]bool)
	for i := 0; i < len(pending); i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h := pending[i]
		obj, err := copyObject(h, seen[h], databases[h])
		if err != nil {
			return nil, fmt.Errorf("transfer Git object %s: %w", h, err)
		}
		switch seen[h] {
		case plumbing.CommitObject:
			c, err := object.DecodeCommit(nil, obj)
			if err != nil || add(c.TreeHash, plumbing.TreeObject) != nil {
				return nil, errInvalidArchive
			}
			commits = append(commits, c)
			roots[c.TreeHash] = true
		case plumbing.TreeObject:
			tree, err := object.DecodeTree(nil, obj)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", errInvalidArchive, err)
			}
			hasDatabase := false
			for _, e := range tree.Entries {
				if !filepath.IsLocal(e.Name) || e.Name == "." || strings.ContainsAny(e.Name, "/\\:") || strings.EqualFold(e.Name, ".git") {
					return nil, errInvalidArchive
				}
				kind := plumbing.BlobObject
				if e.Mode == filemode.Dir {
					kind = plumbing.TreeObject
				} else if e.Mode != filemode.Regular {
					return nil, errInvalidArchive
				}
				if roots[h] && e.Name == "snapshot.db" {
					if hasDatabase || kind != plumbing.BlobObject {
						return nil, errInvalidArchive
					}
					hasDatabase = true
					databases[e.Hash] = true
				}
				if err := add(e.Hash, kind); err != nil {
					return nil, err
				}
			}
			if roots[h] && !hasDatabase {
				return nil, fmt.Errorf("%w: snapshot.db missing from tree %s", errInvalidArchive, h)
			}
		}
		if progress != nil {
			progress(int64(i+1), int64(len(pending)))
		}
	}
	return commits, nil
}

type archiveReader struct {
	ctx context.Context
	io.Reader
}

func (r archiveReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(buf)
}

// Transfer the original zlib stream, but hash the uncompressed Git object.
// Only trees and commits are buffered. A bounded header protects inspection
// from malformed objects claiming arbitrary sizes or omitting the delimiter.
func copyLooseObject(ctx context.Context, dst io.Writer, src io.Reader, h plumbing.Hash, kind plumbing.ObjectType) (*plumbing.MemoryObject, error) {
	raw := bufio.NewReader(io.TeeReader(archiveReader{ctx, src}, dst))
	z, err := zlib.NewReader(raw)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	body := bufio.NewReaderSize(z, 64)
	header, err := body.ReadSlice(0)
	if err != nil {
		return nil, errors.Join(errInvalidArchive, err)
	}
	length, ok := strings.CutPrefix(string(header[:len(header)-1]), kind.String()+" ")
	size, err := strconv.ParseInt(length, 10, 64)
	if !ok || err != nil || size < 0 || length != strconv.FormatInt(size, 10) {
		return nil, errInvalidArchive
	}
	var obj *plumbing.MemoryObject
	hasher := plumbing.NewHasher(kind, size)
	var out io.Writer = hasher
	if kind != plumbing.BlobObject {
		// Inspection retains commit metadata for the whole timeline. A
		// commit contains just a name, a timestamp and a short summary.
		if size > 64<<20 || kind == plumbing.CommitObject && size > 64<<10 {
			return nil, errInvalidArchive
		}
		obj = &plumbing.MemoryObject{}
		obj.SetType(kind)
		out = io.MultiWriter(obj, hasher)
	}
	n, err := io.Copy(out, io.LimitReader(archiveReader{ctx, body}, size))
	if err != nil {
		return nil, err
	}
	if n != size || hasher.Sum() != h {
		return nil, errInvalidArchive
	}
	// Require both checksums (zlib and ZIP) and reject trailing payloads.
	if _, err = body.ReadByte(); err != io.EOF {
		return nil, errors.Join(errInvalidArchive, err)
	}
	if _, err = raw.ReadByte(); err != io.EOF {
		return nil, errors.Join(errInvalidArchive, err)
	}
	return obj, nil
}

func writeArchiveRefs(w *zip.Writer, commits []*object.Commit) error {
	files := map[string]string{"config": "[core]\n\trepositoryformatversion = 0\n\tbare = true\n"}
	head := commits[0]
	for _, c := range commits {
		files[archiveHeads+c.Hash.String()] = c.Hash.String() + "\n"
		if c.Committer.When.After(head.Committer.When) {
			head = c
		}
	}
	files["HEAD"] = "ref: " + archiveHeads + head.Hash.String() + "\n"
	var shallow strings.Builder
	for _, h := range shallowHashes(commits) {
		fmt.Fprintln(&shallow, h)
	}
	if shallow.Len() > 0 {
		files["shallow"] = shallow.String()
	}
	for name, text := range files {
		entry, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		if _, err = io.WriteString(entry, text); err != nil {
			return err
		}
	}
	return nil
}

func newArchiveFile(dir string) (*os.File, error) {
	dir, err := host.LocalPath(dir)
	if err != nil {
		return nil, err
	}
	// Never place a backup where startup or deleting the last snapshot
	// can remove it as part of the application's own housekeeping.
	for p := dir; p != filepath.Dir(p); p = filepath.Dir(p) {
		name := filepath.Base(p)
		if (strings.EqualFold(name, "history") || strings.EqualFold(name, "temp")) && host.IsDatabase(filepath.Dir(p)) {
			return nil, host.ErrPath
		}
	}
	name := "PostPock.ppsnap"
	for i := 1; ; i++ {
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if !errors.Is(err, os.ErrExist) {
			return f, err
		}
		name = fmt.Sprintf("PostPock (%d).ppsnap", i)
	}
}

func exportArchive(ctx context.Context, history, dir string, ids []string, progress func(int64, int64), commit func() error) (string, error) {
	root, err := os.OpenRoot(history)
	if err != nil {
		return "", err
	}
	defer root.Close()
	packs, err := databasePacks(ctx, root.FS())
	if err != nil {
		return "", err
	}
	f, err := newArchiveFile(dir)
	if err != nil {
		return "", err
	}
	w := zip.NewWriter(f)
	commits, err := transferArchive(ctx, ids, progress, func(h plumbing.Hash, kind plumbing.ObjectType, database bool) (*plumbing.MemoryObject, error) {
		if database {
			p, ok := packs[h]
			if !ok {
				return nil, fmt.Errorf("%w: missing snapshot.db pack", errInvalidArchive)
			}
			dst, err := w.CreateHeader(&zip.FileHeader{Name: p.base() + ".pack", Method: zip.Store})
			if err != nil {
				return nil, err
			}
			if err := p.copy(ctx, root.FS(), dst); err != nil {
				return nil, err
			}
			idx, err := p.index()
			if err != nil {
				return nil, err
			}
			dst, err = w.CreateHeader(&zip.FileHeader{Name: p.base() + ".idx", Method: zip.Store})
			if err != nil {
				return nil, err
			}
			_, err = dst.Write(idx)
			return nil, err
		}
		name := archiveObjectPath(h)
		src, err := root.Open(name)
		if err != nil {
			return nil, err
		}
		defer src.Close()
		dst, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return nil, err
		}
		return copyLooseObject(ctx, dst, src, h, kind)
	})
	if err == nil {
		err = writeArchiveRefs(w, commits)
	}
	if err == nil {
		err = w.Close()
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil && commit != nil {
		err = commit()
	}
	if err != nil {
		return "", errors.Join(err, os.Remove(f.Name()))
	}
	return f.Name(), nil
}
