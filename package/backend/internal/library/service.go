// Package library manages the authors, posts and views of one open database.
package library

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"postpock/internal/events"
	"postpock/internal/filestore"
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

// Read gives cross-table queries one consistent snapshot, without exposing
// the writer or the lifetime of the database to search and export callers.
func (s *Service) Read(ctx context.Context, fn func(*sql.Tx) error) error {
	return s.db.Read(ctx, fn)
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
	s.bus.Publish(events.Change{Topic: events.Stats})
}

func (s *Service) checklistChanged(authorIDs, postIDs []string) {
	s.bus.Publish(events.Change{Topic: events.Checklists, AuthorIDs: authorIDs, PostIDs: postIDs})
}

func (s *Service) removeMedia(paths []string) {
	if len(paths) == 0 {
		return
	}
	s.cleanup.Go(func() {
		for _, path := range paths {
			if err := filestore.RemoveDirectory(s.root, path); err != nil && !errors.Is(err, os.ErrNotExist) {
				s.logger.Error("Remove deleted media", "error", err)
			}
		}
	})
}

// Wait drains committed deletions before the workspace releases its lock.
func (s *Service) Wait() { s.cleanup.Wait() }
