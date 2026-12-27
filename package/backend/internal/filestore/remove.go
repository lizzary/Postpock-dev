package filestore

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"postpock/internal/host"
	"postpock/internal/media"
)

// RemoveDirectory runs only after permanent removal from SQLite. A pending
// undo still needs both the original and its previews.
func RemoveDirectory(root *os.Root, dir string) error {
	parts := strings.Split(dir, "/")
	if len(parts) < 2 || len(parts) > 3 || parts[0] != "media" || !ownerID.MatchString(parts[1]) ||
		len(parts) == 3 && !postID.MatchString(parts[2]) {
		return host.ErrPath
	}
	parent := root
	for _, name := range parts[:len(parts)-1] {
		next, err := openDirectory(parent, name)
		if err != nil {
			return err
		}
		defer next.Close()
		parent = next
	}
	name := parts[len(parts)-1]
	tree, err := openDirectory(parent, name)
	if err != nil {
		return err
	}
	// Previews live outside the media tree. Collect their IDs before removing
	// originals, including files of posts that were still awaiting undo.
	var ids []string
	err = fs.WalkDir(tree.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			if id, ok := orphanCandidate(dir + "/" + path); ok {
				ids = append(ids, id)
			}
		}
		return nil
	})
	err = errors.Join(err, tree.Close(), parent.RemoveAll(name))
	var first error
	for _, id := range ids {
		if removeErr := media.RemoveThumbnails(root, id); removeErr != nil && first == nil {
			first = removeErr
		}
	}
	return errors.Join(err, first)
}

// Reject even a relative link to a different author's media.
func openDirectory(parent *os.Root, name string) (*os.Root, error) {
	fi, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, host.ErrPath
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	actual, err := dir.Stat(".")
	if err == nil && !os.SameFile(fi, actual) {
		err = host.ErrPath
	}
	if err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}
