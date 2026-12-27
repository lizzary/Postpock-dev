// Package library manages the authors, posts and views of one open database.
package library

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"postpock/internal/events"
	"postpock/internal/store"
)

type Service struct {
	db      *store.DB
	root    *os.Root
	bus     *events.Bus
	now     func() time.Time
	cleanup sync.WaitGroup
	logger  *slog.Logger
}

func New(db *store.DB, root *os.Root, bus *events.Bus, logger *slog.Logger) *Service {
	return &Service{db: db, root: root, bus: bus, now: time.Now, logger: logger}
}

var (
	ErrNotFound = errors.New("resource not found")
	ErrConflict = errors.New("operation conflicts with current state")
	ErrTooLarge = errors.New("post body exceeds 2 MiB")
)

type InvalidField string

func (f InvalidField) Error() string { return "invalid field: " + string(f) }
func invalid(field string) error     { return InvalidField(field) }

func newID(prefix string) string { return prefix + "_" + ulid.Make().String() }

func (s *Service) changed(authorIDs, postIDs []string) {
	s.bus.Publish(events.Change{Topic: events.Library, AuthorIDs: authorIDs, PostIDs: postIDs})
}

// Even a damaged record must never turn a deleted ID into a parent directory.
var mediaPath = regexp.MustCompile(`^media/[a-zA-Z0-9_]+(/[a-zA-Z0-9_]+)?$`)

func (s *Service) removeMedia(paths []string) {
	if len(paths) == 0 {
		return
	}
	s.cleanup.Go(func() {
		for _, path := range paths {
			if err := s.removeDirectory(filepath.ToSlash(path)); err != nil && !errors.Is(err, os.ErrNotExist) {
				s.logger.Error("Remove deleted media", "error", err)
			}
		}
	})
}

func (s *Service) removeDirectory(path string) error {
	if !mediaPath.MatchString(path) {
		return errors.New("invalid media directory")
	}
	// Reject even a relative link to a different author's media. Open each
	// parent as a separate root before removing the final directory.
	root := s.root
	for {
		name, rest, more := strings.Cut(path, "/")
		if !more {
			return root.RemoveAll(name)
		}
		fi, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return errors.New("invalid media parent")
		}
		root, err = root.OpenRoot(name)
		if err != nil {
			return err
		}
		defer root.Close()
		path = rest
	}
}

// Wait drains committed deletions before the workspace releases its lock.
func (s *Service) Wait() { s.cleanup.Wait() }
