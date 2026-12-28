package host

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlacesAndFolders(t *testing.T) {
	base := t.TempDir()
	p, err := ListPlaces()
	if err != nil || len(p.Drives) == 0 || len(p.Folders) == 0 {
		t.Fatalf("places: %+v %v", p, err)
	}
	entry, err := CreateFolder(base, "文章 100%")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateFolder(base, entry.Name); !errors.Is(err, os.ErrExist) {
		t.Fatalf("duplicate: %v", err)
	}
	for _, f := range []string{"abc.ZIP", "xy.txt", "notes.zip.old", "postpock.db"} {
		if err := os.WriteFile(filepath.Join(entry.Path, f), []byte(f), 0600); err != nil {
			t.Fatal(err)
		}
	}
	list, err := ListFolders(base, nil)
	if err != nil || len(list.Folders) != 1 || !list.Folders[0].Database || list.Database || list.Files == nil {
		t.Fatalf("base: %+v %v", list, err)
	}
	list, err = ListFolders(entry.Path, []string{"zip", ".TXT"})
	if err != nil || !list.Database || len(list.Files) != 2 || list.Files[0].Name != "abc.ZIP" || list.Parent == nil || !strings.EqualFold(base, *list.Parent) {
		t.Fatalf("list: %+v %v", list, err)
	}
	if f := list.Files[0]; f.Size != int64(len(f.Name)) || f.ModifiedAt.IsZero() {
		t.Fatalf("file metadata: %+v", f)
	}
	if _, err := ListFolders(entry.Path, []string{"*"}); !errors.Is(err, ErrPath) {
		t.Fatalf("extension: %v", err)
	}
	root := filepath.VolumeName(base) + `\`
	if dir, err := LocalPath(root); err != nil || !strings.EqualFold(dir, root) {
		t.Fatalf("root: %s %v", dir, err)
	}
}

func TestFolderNames(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{"", ".", "..", "sub/a", `sub\a`, `C:\data`, "sub:stream", "NUL", "nul.txt", "A.", "a ", "\x01", "a*", "a?"} {
		if _, err := CreateFolder(base, name); !errors.Is(err, ErrPath) {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, path := range []string{"", ".", `C:relative`, `\path`, `C:\path:stream`} {
		if _, err := LocalPath(path); !errors.Is(err, ErrPath) {
			t.Errorf("%q: %v", path, err)
		}
	}
	for _, path := range []string{`\\server\share\folder`, `//server/share/folder`, `\\?\UNC\server\share\folder`} {
		if _, err := LocalPath(path); !errors.Is(err, ErrNetwork) {
			t.Errorf("%q: %v", path, err)
		}
	}
}
