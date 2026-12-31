// Package snapshots stores the recoverable contents of a library in a bare
// Git repository. The database is a projection of its refs and the live base.
package snapshots

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"postpock/internal/events"
	"postpock/internal/filestore"
	"postpock/internal/host"
	"postpock/internal/library"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

type Service struct {
	db      *store.DB
	root    *os.Root
	lib     *library.Service
	gate    *workspace.Gate
	tasks   *tasks.Scheduler
	bus     *events.Bus
	history string
	log     *slog.Logger
	mu      sync.Mutex // submission and visibility changes, always inside the workspace gate
	ready   bool       // guarded by mu
	sizeMu  sync.Mutex
	bytes   int64
	// Apart fails if one of the authors is in another library that is open.
	Apart func(ctx context.Context, authors []string) error
}

func New(db *store.DB, root *os.Root, lib *library.Service, gate *workspace.Gate, scheduler *tasks.Scheduler, bus *events.Bus, log *slog.Logger) *Service {
	return &Service{db: db, root: root, lib: lib, gate: gate, tasks: scheduler, bus: bus, history: filepath.Join(root.Name(), "history"), bytes: -1, log: log}
}

type Accepted struct {
	TaskID  string   `json:"taskId"`
	TaskIDs []string `json:"taskIds,omitempty"`
}

func (s *Service) busy() bool {
	for _, v := range s.tasks.List() {
		if v.Finished == nil && strings.HasPrefix(v.Type, "snapshot-") {
			return true
		}
	}
	return false
}

func (s *Service) submit(kind, subject, unit string, run func(context.Context, *tasks.Task) (tasks.Result, error)) (Accepted, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, err := s.tasks.Submit(tasks.Job{Type: "snapshot-" + kind, Subject: subject, Unit: unit, Run: func(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
		result, err := run(ctx, t)
		if err == nil {
			return result, nil
		}
		s.invalidateSize()
		code := "internal"
		var invalid library.InvalidField
		switch {
		case host.DiskFull(err), store.DiskFull(err):
			code = "diskFull"
		case ErrorCode(err) != "":
			code = ErrorCode(err)
		case errors.Is(err, library.ErrNotFound), errors.Is(err, os.ErrNotExist):
			code = "notFound"
		case errors.Is(err, host.ErrPath), errors.Is(err, host.ErrNetwork), errors.As(err, &invalid):
			code = "invalid"
		case errors.Is(err, library.ErrConflict):
			code = "conflict"
		case errors.Is(err, workspace.ErrSwitching):
			code = "switching"
		case errors.Is(err, workspace.ErrBusy):
			code = "busy"
		default:
			return nil, err
		}
		return nil, tasks.FailWith(code, Details(err), err)
	}})
	return Accepted{TaskID: id}, err
}

// ErrorCode is shared by task failures and synchronous snapshot reads.
func ErrorCode(err error) string {
	switch {
	case errors.Is(err, library.ErrSnapshotVersion):
		return "snapshotVersion"
	case errors.Is(err, errInvalidArchive), errors.Is(err, errCorrupt), errors.Is(err, plumbing.ErrObjectNotFound), errors.Is(err, library.ErrSnapshotChecksum):
		return "checksum"
	case errors.As(err, new(*library.SameAuthors)):
		return "sameAuthors"
	}
	return ""
}

// unreadable names the snapshot an error is about. Its commit still tells the
// name and the date when the database in it cannot be opened.
type unreadable struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	error
}

func (e *unreadable) Unwrap() error { return e.error }

func about(co *object.Commit, err error) error {
	x, parseErr := parseCommit(co)
	if parseErr != nil {
		return err
	}
	return &unreadable{x.ID, x.Name, x.CreatedAt, err}
}

// Details adds to ErrorCode what a message for the user needs: which snapshot it
// is about, how its version differs, and whether the files are only off limits.
func Details(err error) any {
	data := make(map[string]any)
	if x, ok := errors.AsType[*unreadable](err); ok {
		data["snapshot"] = x
	}
	if v := store.VersionOf(err); v != nil {
		data["version"] = v
	} else if errors.Is(err, os.ErrPermission) {
		data["reason"] = "access"
	}
	if len(data) == 0 {
		return nil
	}
	return data
}

func validName(v string) bool {
	return strings.TrimSpace(v) != "" && utf8.RuneCountInString(v) <= 200 && strings.IndexFunc(v, unicode.IsControl) < 0
}

func (s *Service) lookup(ctx context.Context, id string) (Snapshot, error) {
	var x Snapshot
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var hash string
		err := tx.QueryRowContext(ctx, "SELECT id,name,commit_hash FROM snapshots WHERE id=? AND NOT hidden", id).Scan(&x.ID, &x.Name, &hash)
		if err == sql.ErrNoRows {
			return library.ErrNotFound
		}
		x.hash = plumbing.NewHash(hash)
		return err
	})
	return x, err
}

func (s *Service) Load(ctx context.Context, id string, save bool) (Accepted, error) {
	if err := s.ensure(ctx); err != nil {
		return Accepted{}, err
	}
	x, err := s.lookup(ctx, id)
	if err != nil {
		return Accepted{}, err
	}
	return s.submit("load", x.Name, "files", func(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
		load := func() error {
			x, err := s.lookup(ctx, id)
			if err != nil {
				return err
			}
			repo, err := s.repository(false)
			if err != nil {
				return err
			}
			return s.restore(ctx, repo, x, t)
		}
		var err error
		if save {
			err = s.create(ctx, t, CreateRequest{Name: "Before loading snapshot"}, true, load)
		} else {
			err = s.gate.Switch(ctx, load)
		}
		if err != nil {
			return nil, err
		}
		s.bus.Publish(events.Change{Topic: events.Reset})
		return tasks.Result{"snapshots": 1}, nil
	})
}

// Only an interrupted load needs attention before new edits can start.
// An ordinary startup never opens history. Do not leave a failed replay
// armed to overwrite edits on a subsequent restart.
func (s *Service) RecoverInterrupted(ctx context.Context) {
	var id string
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = getState(ctx, tx, "snapshotLoading")
		return err
	})
	if err != nil {
		s.log.Error("Read interrupted snapshot load", "error", err)
		return
	}
	if id == "" {
		return
	}
	x, err := s.lookup(ctx, id)
	if err == nil {
		var repo *git.Repository
		repo, err = s.repository(false)
		if err == nil {
			err = s.restore(ctx, repo, x, nil)
		}
	}
	if err != nil {
		s.log.Error("Resume interrupted snapshot load", "snapshot", id, "error", errors.Join(err, s.clearLoading(ctx)))
	}
}

func (s *Service) clearLoading(ctx context.Context) error {
	return s.db.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
		_, err := tx.Exec("DELETE FROM app_state WHERE key='snapshotLoading'")
		return err
	})
}

func (s *Service) restore(ctx context.Context, repo *git.Repository, x Snapshot, t *tasks.Task) (result error) {
	if t != nil {
		t.Progress("verifying", 0, 0)
	}
	db, err := readSnapshot(ctx, repo, x.hash)
	if err != nil {
		return err
	}
	defer db.close()
	c, files := db.catalog, db.files
	if err := s.checkFiles(ctx, c); err != nil {
		return err
	}
	if t != nil && s.Apart != nil {
		var authors []string
		for _, e := range c {
			if e.Kind == "author" {
				authors = append(authors, e.ID)
			}
		}
		if err := s.Apart(ctx, authors); err != nil {
			return err
		}
	}
	if t != nil {
		if err := t.CancelOthers(ctx); err != nil {
			return err
		}
		if err := t.Commit(); err != nil {
			return err
		}
		if err := s.db.Write(ctx, func(tx *sql.Tx) error { return state(ctx, tx, "snapshotLoading", x.ID) }); err != nil {
			return err
		}
		// A process exit leaves the marker for startup. A handled failure
		// must not replay over edits made after this request returns.
		defer func() {
			if result != nil {
				result = errors.Join(result, s.clearLoading(ctx))
			}
		}()
	}
	records := c.records()
	progress := func(done, total int64) {
		if t != nil {
			t.Progress("loading", done, total)
		}
	}
	progress(0, int64(len(files)))
	if err := s.lib.RestoreMedia(ctx, records, func(f filestore.File) (io.ReadCloser, error) {
		return openBlob(repo, files[f.ID], f.Size)
	}, progress); err != nil {
		return err
	}
	if err := s.db.RestoreSnapshot(ctx, db.filename, func(tx *sql.Tx) error {
		if err := library.RestoreSnapshot(ctx, tx, records); err != nil {
			return err
		}
		if err := remember(ctx, tx, files); err != nil {
			return err
		}
		if err := setBaseline(ctx, tx, x.ID, c); err != nil {
			return err
		}
		if err := state(ctx, tx, "snapshotAnchor", x.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM app_state WHERE key='snapshotLoading'")
		return err
	}); err != nil {
		return err
	}
	if err := s.lib.SweepSnapshot(ctx); err != nil {
		s.log.Warn("Clean up unused snapshot originals", "error", err)
	}
	return nil
}

// A file ID denotes immutable content even across imported libraries. Do not
// let a foreign record replace a live original or seed the reuse cache for it.
func (s *Service) checkFiles(ctx context.Context, c catalog) error {
	files := map[string]filestore.File{}
	for _, e := range c {
		for _, f := range e.Files {
			files[f.ID] = f
		}
	}
	if len(files) == 0 {
		return nil
	}
	return s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT id,size,coalesce(sample_hash,''),coalesce(crc32,0) FROM files")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var f filestore.File
			if err := rows.Scan(&f.ID, &f.Size, &f.SampleHash, &f.CRC32); err != nil {
				return err
			}
			if target, ok := files[f.ID]; ok && (target.Size != f.Size || target.SampleHash != f.SampleHash || target.CRC32 != f.CRC32) {
				return library.ErrConflict
			}
		}
		return rows.Err()
	})
}
