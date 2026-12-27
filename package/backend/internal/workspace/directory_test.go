package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectoryLock(t *testing.T) {
	if path := os.Getenv("POSTPOCK_TEST_LOCK"); path != "" {
		dir, err := Reserve(path)
		if err == nil {
			dir.Close()
			t.Fatal("second process acquired the directory")
		}
		var owner *Owner
		if !errors.As(err, &owner) || owner.PID != os.Getppid() || owner.Address != "http://127.0.0.1:6187" {
			t.Fatalf("owner: %v", err)
		}
		return
	}
	path := t.TempDir()
	dir, err := Reserve(path)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := dir.Advertise(6187); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestDirectoryLock$")
	cmd.Env = append(os.Environ(), "POSTPOCK_TEST_LOCK="+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("lock probe: %v: %s", err, out)
	}
}

func TestPrepareRemovesOnlyDisposableData(t *testing.T) {
	path := t.TempDir()
	d, err := Reserve(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.Prepare(); err != nil {
		t.Fatal(err)
	}
	keep := []string{"temp/uploads/kept/submission.json", "temp/uploads/kept/a", "media/author/post/a", "postpock.db"}
	discard := []string{"temp/downloads/a", "temp/sign-in/a", "temp/uploads/unsubmitted/a", "temp/a", "temp/uploads/unused"}
	for _, name := range append(keep, discard...) {
		if err := d.Root.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := d.Root.WriteFile(name, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Prepare(); err != nil {
		t.Fatal(err)
	}
	for _, name := range keep {
		if _, err := d.Root.Stat(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range discard {
		if _, err := d.Root.Stat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := Check(filepath.Join(path, "media", "other", "new")); !errors.Is(err, ErrNested) {
		t.Fatalf("nested: %v", err)
	}
	if p, err := Check(path); err != nil || !strings.EqualFold(p, path) {
		t.Fatalf("check: %s %v", p, err)
	}
}
