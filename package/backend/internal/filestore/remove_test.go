package filestore

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"postpock/internal/host"
)

func TestRemoveDirectoryRejectsInvalidTargets(t *testing.T) {
	root := tempRoot(t)
	dir := "media/" + author
	name := dir + "/" + post + "/" + upload(t, "keep.png").DiskName()
	writeAt(t, root, name, time.Now())
	for _, target := range []string{"media", "media/..", dir + "/profile", dir + "/.", dir + "/../" + author, "other/" + author, dir + "/" + post + "/child"} {
		if err := RemoveDirectory(root, target); !errors.Is(err, host.ErrPath) {
			t.Fatalf("%s: %v", target, err)
		}
	}
	if _, err := root.Stat(name); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveDirectoryRejectsAliasedMedia(t *testing.T) {
	root := tempRoot(t)
	id := upload(t, "keep.png")
	other := "author_01ARZ3NDEKTSV4RRFFQ69G5FAX"
	name := "media/" + other + "/" + post + "/" + id.DiskName()
	cache := "cache/thumbs/" + id.ID + "-medium.png"
	for _, p := range []string{name, cache} {
		writeAt(t, root, p, time.Now())
	}
	if err := os.Symlink(filepath.Join(root.Name(), "media", other), filepath.Join(root.Name(), "media", author)); errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) {
		cmd := exec.CommandContext(t.Context(), "cmd.exe", "/D", "/C", "mklink", "/J", author, other)
		cmd.Dir = filepath.Join(root.Name(), "media")
		host.HideWindow(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("cannot create junction: %v: %s", err, out)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root.Name(), "media", author, post, id.DiskName())); err != nil {
		t.Fatalf("missing alias target: %v", err)
	}
	for _, target := range []string{"media/" + author, "media/" + author + "/" + post} {
		if err := RemoveDirectory(root, target); err == nil {
			t.Fatalf("deleted through %s", target)
		}
	}
	for _, p := range []string{name, cache} {
		if _, err := root.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
}
