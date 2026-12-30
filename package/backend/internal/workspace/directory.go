package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gofrs/flock"
	"postpock/internal/host"
)

const (
	lockFile     = "postpock.lock"
	databaseFile = "postpock.db"
)

var (
	ErrNested   = errors.New("directory is inside another PostPock database")
	ErrOccupied = errors.New("directory must be empty or contain a PostPock database")
	ErrMounted  = errors.New("this library is already open")
	ErrCopy     = errors.New("a copy of this library is already open")
	ErrClosed   = errors.New("this library is not open")
)

type Owner struct {
	PID     int    `json:"pid"`
	Address string `json:"address"`
}

func (o *Owner) Error() string {
	return fmt.Sprintf("database is already open (PID %d, %s)", o.PID, o.Address)
}

type Directory struct {
	Path        string
	Root        *os.Root
	New         bool
	lock        *flock.Flock
	createdLock bool
}

func (d *Directory) File() string { return filepath.Join(d.Path, databaseFile) }

// Check runs before any directory is created, including missing ancestors.
func Check(path string) (string, error) {
	dir, err := host.LocalPath(path)
	if err != nil {
		return "", err
	}
	for parent := filepath.Dir(dir); parent != dir; parent = filepath.Dir(parent) {
		if host.IsDatabase(parent) {
			return "", ErrNested
		}
		if parent == filepath.Dir(parent) {
			break
		}
	}
	return dir, nil
}

func Reserve(dir string) (*Directory, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, host.ErrPath
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	d := &Directory{Path: dir, Root: root}
	if err := d.acquire(); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

func (d *Directory) regular(name string) (bool, error) {
	fi, err := d.Root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("%s: %w", name, host.ErrPath)
	}
	f, err := d.Root.Open(name)
	if err != nil {
		return false, err
	}
	defer f.Close()
	return true, host.CheckSingleLink(f)
}

func (d *Directory) emptyExceptLock() error {
	entries, err := fs.ReadDir(d.Root.FS(), ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !strings.EqualFold(e.Name(), lockFile) {
			return ErrOccupied
		}
	}
	return nil
}

func (d *Directory) acquire() error {
	existing, err := d.regular(databaseFile)
	if err != nil {
		return err
	}
	if !existing {
		if err := d.emptyExceptLock(); err != nil {
			return err
		}
	}
	// Exclusive creation distinguishes our own lock from an unrelated file
	// in a directory that would otherwise look empty.
	path := filepath.Join(d.Path, lockFile)
	d.lock = flock.New(path, flock.SetFlag(os.O_CREATE|os.O_EXCL|os.O_RDWR))
	locked, err := d.lock.TryLock()
	if errors.Is(err, os.ErrExist) {
		if _, err := d.regular(lockFile); err != nil {
			return err
		}
		d.lock = flock.New(path, flock.SetFlag(os.O_RDONLY))
		locked, err = d.lock.TryLock()
	} else if err == nil && locked {
		d.createdLock = true
	}
	if err != nil {
		return fmt.Errorf("lock database directory: %w", err)
	}
	if !locked {
		return d.owner()
	}

	// Another process may have finished opening or replacing the library
	// between inspection and locking. Recheck before SQLite opens any files.
	present, err := d.regular(databaseFile)
	if err != nil {
		return err
	}
	if existing != present {
		return ErrOccupied
	}
	if !present {
		if !d.createdLock {
			return ErrOccupied
		}
		d.New = true
		return d.emptyExceptLock()
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := d.regular(databaseFile + suffix); err != nil {
			return err
		}
	}
	return nil
}

// On Windows flock locks byte zero. Metadata starts at byte one, which
// other processes may still read while the exclusive lock is held.
func (d *Directory) owner() *Owner {
	var owner Owner
	f, err := d.Root.Open(lockFile)
	if err != nil {
		return &owner
	}
	defer f.Close()
	if json.NewDecoder(io.NewSectionReader(f, 1, 512)).Decode(&owner) != nil {
		return &Owner{}
	}
	port, ok := strings.CutPrefix(owner.Address, "http://127.0.0.1:")
	n, err := strconv.ParseUint(port, 10, 16)
	if !ok || err != nil || n == 0 {
		owner.Address = ""
	}
	return &owner
}

func (d *Directory) Advertise(port int) error {
	f, err := d.Root.OpenFile(lockFile, os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := host.CheckSingleLink(f); err != nil {
		return err
	}
	body, err := json.Marshal(Owner{PID: os.Getpid(), Address: "http://127.0.0.1:" + strconv.Itoa(port)})
	if err != nil {
		return err
	}
	if _, err = f.WriteAt(body, 1); err != nil {
		return err
	}
	return f.Truncate(int64(1 + len(body)))
}

func (d *Directory) Close() error {
	var err error
	if d.lock != nil {
		// A failed initialization must not leave an empty directory occupied
		// by a lock we created. Never remove a pre-existing or replaced file.
		var original os.FileInfo
		if d.createdLock && d.lock.Locked() {
			fi, statErr := d.lock.Stat()
			_, dbErr := d.Root.Lstat(databaseFile)
			if statErr == nil && (fi.Size() == 0 || errors.Is(dbErr, os.ErrNotExist)) {
				original = fi
			}
		}
		err = d.lock.Close()
		if original != nil {
			if fi, e := d.Root.Lstat(lockFile); e == nil && os.SameFile(original, fi) {
				err = errors.Join(err, d.Root.Remove(lockFile))
			}
		}
	}
	return errors.Join(err, d.Root.Close())
}

func ensureDirectory(root *os.Root, name string) error {
	if err := root.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	fi, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s: %w", name, host.ErrPath)
	}
	return nil
}

// Root allows links whose targets stay in the library. Cleanup must be
// confined further: even an alias to the library's own media is unsafe.
func openCleanupRoot(parent *os.Root, name string) (*os.Root, error) {
	if err := ensureDirectory(parent, name); err != nil {
		return nil, err
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	want, err := parent.Lstat(name)
	if err == nil {
		var actual os.FileInfo
		actual, err = dir.Stat(".")
		if err == nil && !os.SameFile(want, actual) {
			err = host.ErrPath
		}
	}
	if err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}

// Prepare only runs after the file has been verified as a PostPock DB.
func (d *Directory) Prepare() error {
	for _, dir := range []string{"media", "cache", "cache/thumbs"} {
		if err := ensureDirectory(d.Root, dir); err != nil {
			return err
		}
	}
	temp, err := openCleanupRoot(d.Root, "temp")
	if err != nil {
		return err
	}
	defer temp.Close()
	uploads, err := openCleanupRoot(temp, "uploads")
	if err != nil {
		return err
	}
	defer uploads.Close()
	for _, dir := range []*os.Root{temp, uploads} {
		entries, err := fs.ReadDir(dir.FS(), ".")
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if dir == temp && strings.EqualFold(name, "uploads") {
				continue
			}
			// Preserve submissions pending ingest across restarts.
			if dir == uploads && entry.IsDir() {
				fi, err := dir.Lstat(filepath.Join(name, "submission.json"))
				if err == nil && fi.Mode().IsRegular() {
					continue
				}
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
			if err := dir.RemoveAll(name); err != nil {
				// A dedicated sign-in window may still own its profile after
				// a crash. Never reuse it or block opening the rest of the library.
				if dir == temp && strings.EqualFold(name, "sign-in") {
					continue
				}
				return err
			}
		}
	}
	for _, name := range []string{"downloads", "sign-in"} {
		if err := ensureDirectory(temp, name); err != nil {
			return err
		}
	}
	return nil
}
