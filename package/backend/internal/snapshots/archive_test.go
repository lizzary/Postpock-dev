package snapshots

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"postpock/internal/host"
)

func archiveRepo(t *testing.T) (string, *git.Repository) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "history")
	repo, err := git.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	return dir, repo
}

func archiveFixture(t *testing.T) (history string, ids []string, media plumbing.Hash) {
	t.Helper()
	history, repo := archiveRepo(t)
	save := func(obj *plumbing.MemoryObject) plumbing.Hash {
		t.Helper()
		h, err := repo.Storer.SetEncodedObject(obj)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	blob := func(b []byte) plumbing.Hash {
		obj := &plumbing.MemoryObject{}
		obj.SetType(plumbing.BlobObject)
		_, _ = obj.Write(b)
		return save(obj)
	}
	tree := func(entries ...object.TreeEntry) plumbing.Hash {
		obj := &plumbing.MemoryObject{}
		if err := (&object.Tree{Entries: entries}).Encode(obj); err != nil {
			t.Fatal(err)
		}
		return save(obj)
	}
	media = blob(bytes.Repeat([]byte("movie"), 1<<17))
	subtree := tree(object.TreeEntry{Name: "sample.mp4", Mode: filemode.Regular, Hash: media})
	var parents []plumbing.Hash
	filename := filepath.Join(t.TempDir(), "snapshot.db")
	for i, msg := range []string{"one", "two", "three"} {
		if err := os.WriteFile(filename, []byte(msg), 0600); err != nil {
			t.Fatal(err)
		}
		db, err := writeDatabase(t.Context(), repo, filename)
		if err != nil {
			t.Fatal(err)
		}
		root := tree(
			object.TreeEntry{Name: "authors", Mode: filemode.Dir, Hash: subtree},
			object.TreeEntry{Name: "snapshot.db", Mode: filemode.Regular, Hash: db},
		)
		sig := object.Signature{Name: "PostPock", Email: "app@example.com", When: time.Unix(1700000000+int64(i), 0)}
		commit := object.Commit{Author: sig, Committer: sig, Message: msg, TreeHash: root, ParentHashes: parents}
		obj := &plumbing.MemoryObject{}
		if err := commit.Encode(obj); err != nil {
			t.Fatal(err)
		}
		h := save(obj)
		parents = []plumbing.Hash{h}
		ids = append(ids, h.String())
	}
	return history, ids, media
}

func inspectArchive(ctx context.Context, filename string) ([]*object.Commit, error) {
	f, ar, err := openArchive(ctx, filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ar.commits(ctx)
}

func TestArchiveSelectionAndRestoreShallowHistory(t *testing.T) {
	history, ids, _ := archiveFixture(t)
	out := t.TempDir()
	file, err := exportArchive(t.Context(), history, out, ids, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	next, err := exportArchive(t.Context(), history, out, ids[1:], nil, nil)
	if err != nil || next == file || filepath.Base(next) != "PostPock (1).ppsnap" {
		t.Fatalf("auto numbering: %q %v", next, err)
	}
	inspected, err := inspectArchive(t.Context(), next)
	if err != nil || len(inspected) != 2 || inspected[0].Hash == inspected[1].Hash {
		t.Fatalf("inspect: %v %v", inspected, err)
	}
	target, repo := archiveRepo(t)
	if _, err := importArchive(t.Context(), target, next, ids[:1], nil); !errors.Is(err, errInvalidArchive) {
		t.Fatalf("missing selection: %v", err)
	}
	var done, total int64
	selected, err := importArchive(t.Context(), target, file, ids[1:], func(n, m int64) { done, total = n, m })
	if err != nil || len(selected) != 2 || done != 8 || total != done {
		t.Fatalf("expected two commits sharing one subtree and one blob: %d, %d/%d, %v", len(selected), done, total, err)
	}
	if _, err := repo.CommitObject(plumbing.NewHash(ids[0])); !errors.Is(err, plumbing.ErrObjectNotFound) {
		t.Fatalf("omitted parent present: %v", err)
	}
	if packs, err := databasePacks(t.Context(), os.DirFS(target)); err != nil || len(packs) != 2 {
		t.Fatalf("wanted two selected database packs, got %d, %v", len(packs), err)
	}
	if err := syncShallow(repo, selected); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(target, "shallow")); err != nil || string(b) != ids[1]+"\n" {
		t.Fatalf("shallow marker: %q, %v", b, err)
	}
	all, err := importArchive(t.Context(), target, file, nil, nil)
	if err != nil || len(all) != 3 {
		t.Fatalf("reimport: %v %v", all, err)
	}
	if packs, err := databasePacks(t.Context(), os.DirFS(target)); err != nil || len(packs) != 3 {
		t.Fatalf("wanted three distinct database packs, got %d, %v", len(packs), err)
	}
	if err := syncShallow(repo, all); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "shallow")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale marker: %v", err)
	}
	if _, err := repo.Head(); !errors.Is(err, plumbing.ErrReferenceNotFound) {
		t.Fatalf("import must not publish refs: %v", err)
	}
}

func TestPackedDatabaseRoundTrip(t *testing.T) {
	history, _ := archiveRepo(t)
	storage := filesystem.NewStorageWithOptions(osfs.New(history, osfs.WithBoundOS()), cache.NewObjectLRUDefault(), filesystem.Options{LargeObjectThreshold: 64 << 10})
	repo, err := git.Open(storage, nil)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "snapshot.db")
	data := bytes.Repeat([]byte("SQLite format 3\x00"), 1<<16)
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	want := plumbing.ComputeHash(plumbing.BlobObject, data)
	for range 2 {
		h, err := writeDatabase(t.Context(), repo, file)
		if err != nil || h != want {
			t.Fatalf("write: %s %v", h, err)
		}
		blob, err := repo.BlobObject(h)
		if err != nil {
			t.Fatal(err)
		}
		r, err := blob.Reader()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(r)
		if err = errors.Join(err, r.Close()); err != nil || !bytes.Equal(got, data) {
			t.Fatalf("read: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(history, archiveObjectPath(want))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("loose database: %v", err)
	}
	packs, err := databasePacks(t.Context(), os.DirFS(history))
	if err != nil || len(packs) != 1 {
		t.Fatalf("pack count %d, err %v", len(packs), err)
	}
	info, err := os.Stat(filepath.Join(history, packs[want].base()+".pack"))
	if err != nil || info.Size() >= int64(len(data)) {
		t.Fatalf("compression: %v %v", info, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := writeDatabase(ctx, repo, file); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	if files, err := os.ReadDir(filepath.Join(history, "objects", "pack")); err != nil || len(files) != 2 {
		t.Fatalf("unexpected pack directory entries: %v %v", files, err)
	}
	if err := os.Truncate(filepath.Join(history, packs[want].base()+".pack"), 24); err != nil {
		t.Fatal(err)
	}
	if _, err := writeDatabase(t.Context(), repo, file); !errors.Is(err, errInvalidArchive) {
		t.Fatalf("reused corrupt database: %v", err)
	}
}

func TestArchiveRejectsCorruptDatabasePack(t *testing.T) {
	history, ids, _ := archiveFixture(t)
	file, err := exportArchive(t.Context(), history, t.TempDir(), ids[:1], nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	packs, err := databasePacks(t.Context(), os.DirFS(history))
	if err != nil {
		t.Fatal(err)
	}
	p := packs[plumbing.ComputeHash(plumbing.BlobObject, []byte("one"))]
	for _, ext := range []string{".pack", ".idx"} {
		name := p.base() + ext
		data, err := os.ReadFile(filepath.Join(history, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range [][]byte{data[:len(data)-1], append(data, 1)} {
			changed := rewriteArchive(t, file, name, bad)
			empty, _ := archiveRepo(t)
			for _, dst := range []string{empty, history} {
				if _, err := importArchive(t.Context(), dst, changed, nil, nil); !errors.Is(err, errInvalidArchive) {
					t.Fatalf("accepted corrupt %s: %v", name, err)
				}
			}
			if packs, err := databasePacks(t.Context(), os.DirFS(empty)); err != nil || len(packs) > 0 {
				t.Fatalf("partial database import: %v %v", packs, err)
			}
		}
	}
}

func TestArchiveGitClone(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable unavailable")
	}
	history, ids, _ := archiveFixture(t)
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	for _, selection := range [][]string{ids, ids[1:], {ids[0], ids[2]}} {
		file, err := exportArchive(t.Context(), history, t.TempDir(), selection, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		archive, err := zip.OpenReader(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(dir, archive); err != nil {
			t.Fatal(err)
		}
		archive.Close()
		run(dir, "fsck", "--strict", "--full")
		actual := strings.Fields(run(dir, "rev-list", "--all"))
		slices.Sort(actual)
		expected := slices.Sorted(slices.Values(selection))
		if !slices.Equal(actual, expected) {
			t.Fatalf("wanted %v commits, got %v", expected, actual)
		}
		clone := filepath.Join(t.TempDir(), "clone")
		run(dir, "clone", "--no-local", "--quiet", dir, clone)
		run(clone, "fsck", "--strict", "--full")
		if data, err := os.ReadFile(filepath.Join(clone, "snapshot.db")); err != nil || string(data) != "three" {
			t.Fatalf("checkout: %q %v", data, err)
		}
	}
}

func rewriteArchive(t *testing.T, src, name string, data []byte) string {
	t.Helper()
	original, err := zip.OpenReader(src)
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	out, err := os.Create(filepath.Join(t.TempDir(), "changed.ppsnap"))
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(out)
	for _, entry := range original.File {
		if entry.Name != name {
			if err := w.Copy(entry); err != nil {
				t.Fatal(err)
			}
		}
	}
	dst, err := w.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dst.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(w.Close(), out.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Name()
}

func TestArchiveRejectsCorruptMediaEvenWhenAlreadyPresent(t *testing.T) {
	history, ids, media := archiveFixture(t)
	file, err := exportArchive(t.Context(), history, t.TempDir(), ids[1:], nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var encoded bytes.Buffer
	z := zlib.NewWriter(&encoded)
	if _, err := io.WriteString(z, "blob 5\x00other"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	changed := rewriteArchive(t, file, archiveObjectPath(media), encoded.Bytes())
	if commits, err := inspectArchive(t.Context(), changed); err != nil || len(commits) != 2 {
		t.Fatalf("inspection should only read commits: %v, %v", commits, err)
	}
	empty, repo := archiveRepo(t)
	for _, dst := range []string{empty, history} {
		if _, err := importArchive(t.Context(), dst, changed, nil, nil); !errors.Is(err, errInvalidArchive) {
			t.Fatalf("accepted substituted object: %v", err)
		}
	}
	if _, err := repo.CommitObject(plumbing.NewHash(ids[1])); !errors.Is(err, plumbing.ErrObjectNotFound) {
		t.Fatalf("partial import: %v", err)
	}
	for _, name := range []string{"../../outside", "hooks/pre-commit", "objects/info/alternates"} {
		if _, err := inspectArchive(t.Context(), rewriteArchive(t, file, name, nil)); !errors.Is(err, errInvalidArchive) {
			t.Fatalf("accepted forbidden ZIP entry %q: %v", name, err)
		}
	}
}

func TestArchiveCanceledOrUnsafeDestination(t *testing.T) {
	history, ids, _ := archiveFixture(t)
	dir := t.TempDir()
	_, err := exportArchive(t.Context(), history, dir, ids, nil, func() error { return context.Canceled })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("commit failure: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("partial export left on disk: %v %v", entries, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "postpock.db"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, subdir := range []string{"temp", "history/objects"} {
		unsafe := filepath.Join(dir, subdir)
		if err := os.MkdirAll(unsafe, 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := exportArchive(t.Context(), history, unsafe, ids, nil, nil); !errors.Is(err, host.ErrPath) {
			t.Fatalf("unsafe export destination: %v", err)
		}
	}
	if _, err := exportArchive(t.Context(), history, dir, ids, nil, nil); err != nil {
		t.Fatalf("safe export destination: %v", err)
	}
}
