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

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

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
	for i, msg := range []string{"one", "two", "three"} {
		root := tree(
			object.TreeEntry{Name: "authors", Mode: filemode.Dir, Hash: subtree},
			object.TreeEntry{Name: "library.json", Mode: filemode.Regular, Hash: blob([]byte(msg))},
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
		if data, err := os.ReadFile(filepath.Join(clone, "library.json")); err != nil || string(data) != "three" {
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
