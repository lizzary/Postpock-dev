package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/windows"

	"postpock/internal/host"
)

func TestForeignLockIsNotAnEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, lockFile)
	if err := os.WriteFile(path, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if d, err := Reserve(dir); !errors.Is(err, ErrOccupied) {
		if d != nil {
			d.Close()
		}
		t.Fatalf("reserve with unrelated lock: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "unrelated" {
		t.Fatalf("existing lock changed: %q %v", b, err)
	}
}

func TestConcurrentReservations(t *testing.T) {
	dir := t.TempDir()
	const count = 12
	start := make(chan struct{})
	results := make(chan *Directory, count)
	var workers sync.WaitGroup
	for range count {
		workers.Go(func() {
			<-start
			d, err := Reserve(dir)
			var owner *Owner
			if err != nil && !errors.As(err, &owner) && !errors.Is(err, ErrOccupied) {
				t.Errorf("reserve: %v", err)
			}
			results <- d
		})
	}
	close(start)
	workers.Wait()
	close(results)
	var acquired int
	for d := range results {
		if d != nil {
			acquired++
			if err := d.Close(); err != nil {
				t.Error(err)
			}
		}
	}
	if acquired != 1 {
		t.Fatalf("got %d owners", acquired)
	}
	// No database was created. A retry must still see an empty directory.
	d, err := Reserve(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if !d.New {
		t.Error("directory was not empty after aborted initialization")
	}
}

func TestRejectLinkedDatabaseFiles(t *testing.T) {
	for _, name := range []string{lockFile, databaseFile, databaseFile + "-shm", databaseFile + "-wal", databaseFile + "-journal"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if name != databaseFile {
				if err := os.WriteFile(filepath.Join(dir, databaseFile), []byte("db"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			original := filepath.Join(t.TempDir(), "original")
			if err := os.WriteFile(original, []byte("private"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(original, filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			d, err := Reserve(dir)
			if d != nil {
				d.Close()
			}
			if !errors.Is(err, host.ErrPath) {
				t.Fatalf("accepted hard link: %v", err)
			}
			if b, err := os.ReadFile(original); err != nil || string(b) != "private" {
				t.Fatalf("original changed: %q %v", b, err)
			}
		})
	}
}

func TestCleanupRejectsRedirectedDirectories(t *testing.T) {
	for _, name := range []string{"temp", "temp/uploads"} {
		t.Run(name, func(t *testing.T) {
			path := t.TempDir()
			d, err := Reserve(path)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			if err := d.Root.Mkdir("media", 0700); err != nil {
				t.Fatal(err)
			}
			if err := d.Root.WriteFile("media/kept", []byte("media"), 0600); err != nil {
				t.Fatal(err)
			}
			target := "media"
			if name == "temp/uploads" {
				if err := d.Root.Mkdir("temp", 0700); err != nil {
					t.Fatal(err)
				}
				target = "../media"
			}
			if err := d.Root.Symlink(target, name); errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) {
				// Windows without Developer Mode permits junctions but not
				// directory symlinks. Both must be rejected before cleanup.
				cmd := exec.CommandContext(t.Context(), "cmd.exe", "/D", "/C", "mklink", "/J", filepath.FromSlash(name), "media")
				cmd.Dir = path
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Skipf("environment disallows both symlinks and junctions: %v: %s", err, out)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(path, name, "kept")); err != nil {
				t.Fatalf("redirected test directory does not point to media: %v", err)
			}
			if err := d.Prepare(); err == nil {
				t.Error("accepted redirected cleanup root")
			}
			if b, err := d.Root.ReadFile("media/kept"); err != nil || string(b) != "media" {
				t.Fatalf("lost media: %q %v", b, err)
			}
		})
	}
}
