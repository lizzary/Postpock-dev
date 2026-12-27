package filestore

import (
	"bytes"
	"context"
	"errors"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"postpock/internal/content"
	"postpock/internal/host"
)

const (
	author = "author_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	post   = "post_01ARZ3NDEKTSV4RRFFQ69G5FAW"
)

func tempRoot(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func upload(t *testing.T, name string) File {
	t.Helper()
	f, err := New(name)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestNamesAndPaths(t *testing.T) {
	for _, tc := range []struct{ filename, base, extension string }{
		{"夜景 夏.東京.JpG", "夜景 夏.東京", "JpG"},
		{"archive.tar.gz", "archive.tar", "gz"},
		{"无后缀", "无后缀", ""},
		{".hidden", ".hidden", ""},
	} {
		f := upload(t, tc.filename)
		if !f.Valid() || f.Name != tc.base || f.Extension != tc.extension || f.Filename() != tc.filename {
			t.Fatalf("filename did not round-trip: %+v", f)
		}
		disk := f.ID + strings.TrimPrefix(tc.filename, tc.base)
		if f.Temporary() != "temp/uploads/"+disk {
			t.Errorf("temporary: %q", f.Temporary())
		}
		for id, dir := range map[string]string{post: post, "": "profile"} {
			name, err := f.Path(author, id)
			if err != nil || name != "media/"+author+"/"+dir+"/"+disk {
				t.Errorf("permanent: %q, %v", name, err)
			}
		}
	}
	for _, name := range []string{"", " ", ".", "..", "../file", "a\\b", "x:ads", "x.", "x ", "a\nb", "a\x00b", "\xff", "a?b", "a*", "a|b", strings.Repeat("a", 1025), "a." + strings.Repeat("x", 100)} {
		if _, err := New(name); !errors.Is(err, ErrName) {
			t.Errorf("accepted %q: %v", name, err)
		}
	}
	f := upload(t, "note.txt")
	if _, err := f.Path("../"+author, post); !errors.Is(err, host.ErrPath) {
		t.Errorf("invalid owner: %v", err)
	}
	if _, err := f.Path(author, post+"/.."); !errors.Is(err, host.ErrPath) {
		t.Errorf("invalid post: %v", err)
	}
	for _, bad := range []File{{ID: "../" + f.ID}, {ID: f.ID, Extension: "a/b"}, {ID: f.ID, Extension: "txt:ads"}, {ID: f.ID, Size: -1}} {
		if _, err := bad.Path(author, post); !errors.Is(err, host.ErrPath) {
			t.Errorf("accepted %+v: %v", bad, err)
		}
	}
}

func TestReceiveInstallAndRead(t *testing.T) {
	root := tempRoot(t)
	if err := root.MkdirAll(Uploads, 0700); err != nil {
		t.Fatal(err)
	}
	f := upload(t, "测试.bin")
	dst, err := root.Create(f.Temporary())
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	data := bytes.Repeat([]byte("abCD123"), 300_000)
	if err := f.Receive(t.Context(), dst, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	size := int64(len(data))
	hash, err := content.SampleHash(bytes.NewReader(data), size)
	if err != nil || hash == "" || f.SampleHash != hash || f.CRC32 != crc32.ChecksumIEEE(data) || f.Size != size {
		t.Fatalf("metadata: %+v (%v)", f, err)
	}
	if n, err := dst.Seek(0, io.SeekCurrent); n != 0 || err != nil {
		t.Fatalf("received file offset: %d, %v", n, err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	name, err := f.Path(author, post)
	if err != nil {
		t.Fatal(err)
	}
	if err := Install(root, f.Temporary(), name); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat(f.Temporary()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("temporary still present: %v", err)
	}
	if err := root.WriteFile(f.Temporary(), []byte("duplicate"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Install(root, f.Temporary(), name); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("overwrote original: %v", err)
	}
	src, err := Open(root, name)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	// Windows may defer deletion until an existing reader closes the file.
	// Either way that reader must still receive the complete original.
	if err := Remove(root, name, f.ID); err != nil && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatal(err)
	}
	got, err := io.ReadAll(src)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("original changed, read %d bytes: %v", len(got), err)
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Remove(root, name, f.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("original was not removed: %v", err)
	}
}

func TestOpenRefusesOutsideAndHardLinks(t *testing.T) {
	root := tempRoot(t)
	outside := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, filepath.Join(root.Name(), "linked.txt")); err != nil {
		t.Fatal(err)
	}
	names := []string{"linked.txt", outside, "../private.txt", "."}
	if err := os.Symlink(outside, filepath.Join(root.Name(), "symlink")); err == nil {
		names = append(names, "symlink")
	} else if !errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) {
		t.Fatal(err)
	}
	for _, name := range names {
		if f, err := Open(root, name); err == nil {
			f.Close()
			t.Errorf("opened %q", name)
		}
	}
}

func writeAt(t *testing.T, root *os.Root, name string, date time.Time) {
	t.Helper()
	if err := root.MkdirAll(path.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(name, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.Chtimes(name, date, date); err != nil {
		t.Fatal(err)
	}
}

func TestSweepOnlyExpiredUnreferencedMedia(t *testing.T) {
	root := tempRoot(t)
	before := time.Now().Truncate(time.Second).Add(-24 * time.Hour)
	old := before.Add(-time.Hour)
	dir := "media/" + author + "/" + post + "/"
	undo := "media/" + author + "/post_01ARZ3NDEKTSV4RRFFQ69G5FAX"
	profile := "media/" + author + "/profile/"
	orphan := upload(t, "orphan.jpg")
	active := upload(t, "active.png")
	cache := "cache/thumbs/"
	keep := map[string]bool{active.ID: true, undo: true}

	remove := []string{dir + orphan.DiskName(), profile + upload(t, "cover.jpg").DiskName(), dir + upload(t, "no_extension").DiskName(),
		cache + orphan.ID + "-small.jpg", cache + orphan.ID + "-large.png"}
	preserve := []string{
		dir + active.DiskName(), cache + active.ID + "-medium.png", undo + "/" + upload(t, "pending.png").DiskName(),
		dir + "notes.txt", dir + "file_short.pdf", dir + "file_81ARZ3NDEKTSV4RRFFQ69G5FAV.png",
		dir + orphan.DiskName() + ".bak", dir + orphan.ID + "." + strings.Repeat("x", 100),
		dir + "extra/" + orphan.DiskName(), "media/other/" + post + "/" + orphan.DiskName(),
		"media/" + author + "/other/" + orphan.DiskName(), orphan.Temporary(),
	}
	for _, names := range [][]string{remove, preserve} {
		for _, name := range names {
			writeAt(t, root, name, old)
		}
	}
	for _, stamp := range []time.Time{before, before.Add(time.Second)} {
		name := dir + upload(t, "recent.jpg").DiskName()
		writeAt(t, root, name, stamp)
		preserve = append(preserve, name)
	}
	link := dir + upload(t, "linked.png").DiskName()
	if err := os.Link(filepath.Join(root.Name(), orphan.Temporary()), filepath.Join(root.Name(), link)); err != nil {
		t.Fatal(err)
	}
	preserve = append(preserve, link)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Sweep(ctx, root, keep, before); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	for _, name := range remove {
		if _, err := root.Stat(name); err != nil {
			t.Fatalf("canceled sweep removed %q: %v", name, err)
		}
	}
	if err := Sweep(t.Context(), root, keep, before); err != nil {
		t.Fatal(err)
	}
	for _, name := range remove {
		if _, err := root.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("orphan %q: %v", name, err)
		}
	}
	for _, name := range preserve {
		if data, err := root.ReadFile(name); err != nil || string(data) != "keep" {
			t.Errorf("lost %q: %v", name, err)
		}
	}
}

func TestSweepDoesNotFollowMediaLinks(t *testing.T) {
	root := tempRoot(t)
	before := time.Now().Add(-24 * time.Hour)
	name := post + "/" + upload(t, "safe.txt").DiskName()
	writeAt(t, root, "other/"+name, before.Add(-time.Hour))
	if err := root.Mkdir("media", 0700); err != nil {
		t.Fatal(err)
	}
	alias := "media/" + author
	if err := os.Symlink(filepath.Join(root.Name(), "other"), filepath.Join(root.Name(), alias)); errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) {
		// Creating a junction does not require Windows Developer Mode.
		cmd := exec.CommandContext(t.Context(), "cmd.exe", "/D", "/C", "mklink", "/J", filepath.FromSlash(alias), "other")
		cmd.Dir = root.Name()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("cannot create junction: %v: %s", err, out)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(root.Name(), alias, name)
	if _, err := os.Stat(linked); err != nil {
		t.Fatalf("missing link target: %v", err)
	}
	if err := Sweep(t.Context(), root, nil, before); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(linked); err != nil || string(got) != "keep" {
		t.Fatalf("followed directory link: %q, %v", got, err)
	}
}
