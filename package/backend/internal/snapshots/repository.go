package snapshots

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/oklog/ulid/v2"

	"postpock/internal/filestore"
	"postpock/internal/host"
	"postpock/internal/library"
)

var errCorrupt = errors.New("invalid snapshot data")

func (s *Service) repository(create bool) (*git.Repository, error) {
	if create {
		if err := s.root.MkdirAll("history", 0700); err != nil {
			return nil, err
		}
	}
	actual, err := host.LocalPath(s.history)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(filepath.Clean(actual), s.history) {
		return nil, host.ErrPath
	}
	storage := filesystem.NewStorageWithOptions(osfs.New(actual, osfs.WithBoundOS()), cache.NewObjectLRUDefault(), filesystem.Options{LargeObjectThreshold: 64 << 10})
	repo, err := git.Open(storage, nil)
	if create && errors.Is(err, git.ErrRepositoryNotExists) {
		entries, e := fs.ReadDir(s.root.FS(), "history")
		if e != nil {
			return nil, e
		}
		if len(entries) != 0 {
			return nil, errCorrupt
		}
		return git.Init(storage, nil)
	}
	return repo, err
}

func manifestName(e entry) string {
	switch e.Kind {
	case "author":
		return "authors/" + e.ID + "/author.json"
	case "post":
		return "authors/" + e.AuthorID + "/posts/" + e.ID + "/post.json"
	default:
		return "library.json"
	}
}
func mediaName(e entry, f filestore.File) string {
	dir := path.Dir(manifestName(e))
	if e.Kind == "author" {
		dir += "/profile"
	}
	return dir + "/" + f.DiskName()
}

type objects map[string]plumbing.Hash // immutable file ID -> Git blob

// go-git normally deflates and buffers loose blobs. Write each original once,
// with standard Git framing. Unfinished files stay in the startup sweep area.
func (s *Service) writeMedia(ctx context.Context, e entry, f filestore.File, progress func(int64)) (plumbing.Hash, error) {
	var zero plumbing.Hash
	name, err := f.Path(e.AuthorID, e.postID())
	if err != nil {
		return zero, err
	}
	src, err := filestore.Open(s.root, name)
	if err != nil {
		return zero, err
	}
	defer src.Close()
	tmp := "temp/snapshot_" + ulid.Make().String()
	dst, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return zero, err
	}
	defer s.root.Remove(tmp)
	defer dst.Close()
	z, err := zlib.NewWriterLevel(dst, zlib.NoCompression)
	if err != nil {
		return zero, err
	}
	h := sha1.New()
	out := io.MultiWriter(z, h)
	if _, err = fmt.Fprintf(out, "blob %d\x00", f.Size); err != nil {
		return zero, err
	}
	crc := crc32.NewIEEE()
	buf := make([]byte, 256<<10)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			if _, err = out.Write(buf[:n]); err != nil {
				return zero, err
			}
			crc.Write(buf[:n])
			total += int64(n)
			progress(total)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return zero, readErr
		}
	}
	if total != f.Size || crc.Sum32() != f.CRC32 {
		return zero, errCorrupt
	}
	if err := z.Close(); err != nil {
		return zero, err
	}
	if err := dst.Sync(); err != nil {
		return zero, err
	}
	if err := dst.Close(); err != nil {
		return zero, err
	}
	id := plumbing.Hash(h.Sum(nil))
	dir := "history/objects/" + id.String()[:2]
	if err := s.root.MkdirAll(dir, 0700); err != nil {
		return zero, err
	}
	dest := dir + "/" + id.String()[2:]
	if _, err := s.root.Lstat(dest); errors.Is(err, os.ErrNotExist) {
		if err := s.root.Rename(tmp, dest); err != nil {
			return zero, err
		}
	} else if err != nil {
		return zero, err
	}
	return id, nil
}

// A Git tree is built bottom-up. Reusing a hash avoids touching unchanged
// manifests and subtrees, including all the originals of unselected authors.
type treeNode struct {
	dirs  map[string]*treeNode
	files []object.TreeEntry
}

func (n *treeNode) add(name string, h plumbing.Hash) {
	dir, rest, ok := strings.Cut(name, "/")
	if !ok {
		n.files = append(n.files, object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: h})
		return
	}
	if n.dirs == nil {
		n.dirs = map[string]*treeNode{}
	}
	if n.dirs[dir] == nil {
		n.dirs[dir] = new(treeNode)
	}
	n.dirs[dir].add(rest, h)
}
func put(repo *git.Repository, obj plumbing.EncodedObject) (plumbing.Hash, error) {
	h := obj.Hash()
	if err := repo.Storer.HasEncodedObject(h); err == nil {
		return h, nil
	}
	return repo.Storer.SetEncodedObject(obj)
}
func (n *treeNode) save(ctx context.Context, repo *git.Repository) (plumbing.Hash, error) {
	if err := ctx.Err(); err != nil {
		return plumbing.ZeroHash, err
	}
	t := object.Tree{Entries: n.files}
	for name, dir := range n.dirs {
		id, err := dir.save(ctx, repo)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		t.Entries = append(t.Entries, object.TreeEntry{Name: name, Mode: filemode.Dir, Hash: id})
	}
	sort.Sort(object.TreeEntrySorter(t.Entries))
	obj := repo.Storer.NewEncodedObject()
	if err := t.Encode(obj); err != nil {
		return plumbing.ZeroHash, err
	}
	return put(repo, obj)
}
func makeTree(ctx context.Context, repo *git.Repository, c catalog, files objects) (plumbing.Hash, error) {
	var root treeNode
	for _, e := range c {
		if err := ctx.Err(); err != nil {
			return plumbing.ZeroHash, err
		}
		if e.Kind == "platform" {
			continue
		}
		h := plumbing.NewHash(e.hash)
		if err := repo.Storer.HasEncodedObject(h); err != nil {
			if len(e.Data) == 0 {
				return plumbing.ZeroHash, errCorrupt
			}
			obj := repo.Storer.NewEncodedObject()
			obj.SetType(plumbing.BlobObject)
			w, err := obj.Writer()
			if err != nil {
				return plumbing.ZeroHash, err
			}
			_, err = w.Write(e.Data)
			if err = errors.Join(err, w.Close()); err != nil {
				return plumbing.ZeroHash, err
			}
			if _, err = repo.Storer.SetEncodedObject(obj); err != nil {
				return plumbing.ZeroHash, err
			}
		}
		root.add(manifestName(e), h)
		for _, f := range e.Files {
			root.add(mediaName(e, f), files[f.ID])
		}
	}
	return root.save(ctx, repo)
}

type checkedBlob struct {
	io.ReadCloser
	hash hash.Hash
	want plumbing.Hash
}

func (r *checkedBlob) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.hash.Write(p[:n])
	if err == io.EOF && !bytes.Equal(r.hash.Sum(nil), r.want[:]) {
		err = errCorrupt
	}
	return n, err
}

func openBlob(repo *git.Repository, id plumbing.Hash, size int64) (io.ReadCloser, error) {
	blob, err := repo.BlobObject(id)
	if err != nil {
		return nil, err
	}
	if blob.Size < 0 || size >= 0 && blob.Size != size || size < 0 && blob.Size > 64<<20 {
		return nil, errCorrupt
	}
	return checkedReader(blob, id)
}

func checkedReader(blob *object.Blob, id plumbing.Hash) (io.ReadCloser, error) {
	r, err := blob.Reader()
	if err != nil {
		return nil, err
	}
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", blob.Size)
	return &checkedBlob{r, h, id}, nil
}

func readManifest(repo *git.Repository, h plumbing.Hash) (library.SnapshotRecord, error) {
	r, err := openBlob(repo, h, -1)
	if err != nil {
		return library.SnapshotRecord{}, err
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, (64<<20)+1))
	if err != nil || len(raw) > 64<<20 {
		return library.SnapshotRecord{}, errCorrupt
	}
	return library.ParseSnapshot(raw)
}

func (c catalog) records() []library.SnapshotRecord {
	records := make([]library.SnapshotRecord, 0, len(c))
	for _, e := range c {
		if e.Kind != "platform" {
			records = append(records, e.SnapshotRecord)
		}
	}
	return records
}

// Walk only regular files at the specified paths. No checkout, symlinks,
// submodules, extra files, or names supplied by an archive reach the OS.
func readCatalog(ctx context.Context, repo *git.Repository, commit plumbing.Hash) (catalog, objects, error) {
	co, err := repo.CommitObject(commit)
	if err != nil {
		return nil, nil, err
	}
	if co.Hash != commit {
		return nil, nil, errCorrupt
	}
	c := catalog{}
	paths := map[string]plumbing.Hash{}
	trees := map[plumbing.Hash]bool{}
	var walk func(string, plumbing.Hash, int) error
	walk = func(prefix string, h plumbing.Hash, depth int) error {
		// Each directory contains a distinct author, post or file ID.
		// Reject shared subtrees before a crafted archive amplifies the walk.
		if depth > 4 || trees[h] {
			return errCorrupt
		}
		trees[h] = true
		t, err := repo.TreeObject(h)
		if err != nil {
			return err
		}
		encoded := repo.Storer.NewEncodedObject()
		if len(t.Entries) == 0 || t.Encode(encoded) != nil || encoded.Hash() != h {
			return errCorrupt
		}
		seen := map[string]bool{}
		for _, f := range t.Entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if seen[f.Name] || f.Name == "." || f.Name == ".." || f.Name == "" || strings.ContainsAny(f.Name, "/\\") {
				return errCorrupt
			}
			seen[f.Name] = true
			name := prefix + f.Name
			switch f.Mode {
			case filemode.Dir:
				if err := walk(name+"/", f.Hash, depth+1); err != nil {
					return err
				}
			case filemode.Regular:
				if f.Name == "library.json" || f.Name == "author.json" || f.Name == "post.json" {
					rec, err := readManifest(repo, f.Hash)
					if err != nil {
						return fmt.Errorf("%w: manifest %s: %w", errCorrupt, name, err)
					}
					if _, duplicate := c[rec.ID]; duplicate || manifestName(entry{SnapshotRecord: rec}) != name {
						return errCorrupt
					}
					c.add(rec)
				} else {
					paths[name] = f.Hash
				}
			default:
				return errCorrupt
			}
		}
		return nil
	}
	if err := walk("", co.TreeHash, 0); err != nil {
		return nil, nil, err
	}
	if err := library.ValidateSnapshot(c.records()); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errCorrupt, err)
	}
	files := objects{}
	for _, e := range c {
		for _, f := range e.Files {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			name := mediaName(e, f)
			id, ok := paths[name]
			if !ok {
				return nil, nil, errCorrupt
			}
			obj, err := repo.Storer.EncodedObject(plumbing.BlobObject, id)
			if err != nil || obj.Size() != f.Size {
				return nil, nil, errCorrupt
			}
			files[f.ID] = id
			delete(paths, name)
		}
	}
	if len(paths) > 0 {
		return nil, nil, errCorrupt
	}
	return c, files, nil
}
