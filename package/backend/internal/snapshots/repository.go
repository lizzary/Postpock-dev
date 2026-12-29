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
		return nil, fmt.Errorf("%w: open snapshot repository: %w", errCorrupt, err)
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

const databaseName = "snapshot.db"

func mediaName(e entry, f filestore.File) string {
	dir := "authors/" + e.AuthorID
	if e.Kind == "author" {
		dir += "/profile"
	} else {
		dir += "/posts/" + e.ID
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

// A Git tree is built bottom-up and reuses unchanged media subtrees.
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
func makeTree(ctx context.Context, repo *git.Repository, filename string, c catalog, files objects) (plumbing.Hash, error) {
	h, err := writeDatabase(ctx, repo, filename)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("pack snapshot.db: %w", err)
	}
	var root treeNode
	root.add(databaseName, h)
	for _, e := range c {
		if err := ctx.Err(); err != nil {
			return plumbing.ZeroHash, err
		}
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
	if size < 0 || blob.Size != size {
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

func (c catalog) records() []library.SnapshotRecord {
	records := make([]library.SnapshotRecord, 0, len(c))
	for _, e := range c {
		if e.Kind != "platform" {
			records = append(records, e.SnapshotRecord)
		}
	}
	return records
}

type snapshotDB struct {
	catalog  catalog
	files    objects
	filename string
}

func (db snapshotDB) close() { _ = os.Remove(db.filename) }

func readCatalog(ctx context.Context, repo *git.Repository, commit plumbing.Hash) (catalog, objects, error) {
	db, err := readSnapshot(ctx, repo, commit)
	if err != nil {
		return nil, nil, err
	}
	defer db.close()
	return db.catalog, db.files, nil
}

func databaseCatalog(ctx context.Context, filename string) (catalog, error) {
	c := catalog{}
	err := library.ReadSnapshot(ctx, filename, func(r library.SnapshotRecord) error { c.add(r); return ctx.Err() })
	return c, err
}

func readSnapshot(ctx context.Context, repo *git.Repository, commit plumbing.Hash) (snapshotDB, error) {
	db, err := openSnapshot(ctx, repo, commit)
	if err != nil {
		return snapshotDB{}, fmt.Errorf("%w: commit %s: %w", errCorrupt, commit, err)
	}
	return db, nil
}

func openSnapshot(ctx context.Context, repo *git.Repository, commit plumbing.Hash) (snapshotDB, error) {
	var db snapshotDB
	co, err := repo.CommitObject(commit)
	if err != nil {
		return db, err
	}
	if co.Hash != commit {
		return db, errCorrupt
	}
	paths, err := treeFiles(ctx, repo, co.TreeHash)
	if err != nil {
		return db, err
	}
	h, ok := paths[databaseName]
	if !ok {
		return db, errors.New("missing snapshot.db")
	}
	delete(paths, databaseName)
	// Stream the verified blob straight to an isolated file, even when the
	// database is much larger than the object cache.
	storage, ok := repo.Storer.(*filesystem.Storage)
	if !ok {
		return db, errors.New("snapshot database requires filesystem storage")
	}
	history := storage.Filesystem().Root()
	root, err := os.OpenRoot(history)
	if err != nil {
		return db, err
	}
	defer root.Close()
	packs, err := databasePacks(ctx, root.FS())
	if err != nil {
		return db, err
	}
	pack, ok := packs[h]
	if !ok {
		return db, fmt.Errorf("missing snapshot.db pack for %s", h)
	}
	tmp, err := os.CreateTemp(filepath.Join(filepath.Dir(history), "temp"), "snapshot_*.db")
	if err != nil {
		return db, err
	}
	db.filename = tmp.Name()
	success := false
	defer func() {
		if !success {
			db.close()
		}
	}()
	err = pack.stream(ctx, root.FS(), io.Discard, tmp)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return db, fmt.Errorf("read snapshot.db: %w", err)
	}
	db.catalog, err = databaseCatalog(ctx, db.filename)
	if err != nil {
		return db, fmt.Errorf("read snapshot.db: %w", err)
	}
	db.files = objects{}
	for _, e := range db.catalog {
		for _, f := range e.Files {
			if err := ctx.Err(); err != nil {
				return db, err
			}
			name := mediaName(e, f)
			id, ok := paths[name]
			if !ok {
				return db, fmt.Errorf("missing original %s", name)
			}
			obj, err := repo.Storer.EncodedObject(plumbing.BlobObject, id)
			if err != nil {
				return db, fmt.Errorf("read original %s: %w", name, err)
			}
			if obj.Size() != f.Size {
				return db, fmt.Errorf("incorrect size for %s", name)
			}
			db.files[f.ID] = id
			delete(paths, name)
		}
	}
	for name := range paths {
		return db, fmt.Errorf("unexpected snapshot file %q", name)
	}
	success = true
	return db, nil
}

// Walk only regular files at the specified paths. No checkout, symlinks,
// submodules, extra files, or names supplied by an archive reach the OS.
func treeFiles(ctx context.Context, repo *git.Repository, tree plumbing.Hash) (map[string]plumbing.Hash, error) {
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
				paths[name] = f.Hash
			default:
				return errCorrupt
			}
		}
		return nil
	}
	if err := walk("", tree, 0); err != nil {
		return nil, err
	}
	return paths, nil
}
