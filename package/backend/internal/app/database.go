package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"

	"postpock/internal/config"
	"postpock/internal/events"
	"postpock/internal/library"
	"postpock/internal/settings"
	"postpock/internal/store"
	"postpock/internal/workspace"
)

// Only the gate protects the active connections. Status remains readable
// while a switch is in progress or no library could be opened.
type databases struct {
	gate   *workspace.Gate
	config *config.Store
	bus    *events.Bus
	log    *slog.Logger
	port   int
	active *database
	closed bool

	mu      sync.RWMutex
	path    string
	problem error
}

type database struct {
	dir      *workspace.Directory
	db       *store.DB
	library  *library.Service
	settings *settings.Service
}

func (m *databases) Status() (string, uint64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.path, m.gate.Generation(), m.problem
}

func (m *databases) status(path string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.path, m.problem = path, err
}

func (m *databases) Acquire(ctx context.Context) (*library.Service, *settings.Service, func(), error) {
	release, err := m.gate.Enter(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if m.active == nil {
		release()
		return nil, nil, nil, workspace.ErrUnavailable
	}
	return m.active.library, m.active.settings, release, nil
}

func (m *databases) open(ctx context.Context, dir *workspace.Directory, inherit *settings.Values) (*database, error) {
	db, err := store.Open(ctx, dir.File())
	if err != nil {
		return nil, err
	}
	s, err := settings.Open(ctx, db, m.bus, inherit)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	lib := library.New(db, dir.Root, m.bus, m.log)
	return &database{dir, db, lib, s}, nil
}

func (d *database) prepare(ctx context.Context) error {
	if err := d.dir.Prepare(); err != nil {
		return fmt.Errorf("prepare library folders: %w", err)
	}
	return d.library.PurgeExpired(ctx)
}

func (d *database) disconnect() error {
	d.library.Wait()
	return d.db.Close()
}

func (m *databases) start(ctx context.Context, path string) (err error) {
	defer func() { m.status(path, err) }()
	dir, err := workspace.Check(path)
	if err != nil {
		return err
	}
	path = dir
	lock, err := workspace.Reserve(dir)
	if err != nil {
		return err
	}
	d, err := m.open(ctx, lock, nil)
	if err == nil {
		err = d.prepare(ctx)
	}
	if err != nil {
		if d != nil {
			err = errors.Join(err, d.disconnect())
		}
		return errors.Join(err, lock.Close())
	}
	m.active = d
	return nil
}

func (m *databases) listen(port int) error {
	m.port = port
	if m.active == nil {
		return nil
	}
	return m.active.dir.Advertise(port)
}

func (m *databases) Switch(ctx context.Context, path string) error {
	target, err := workspace.Check(path)
	if err != nil {
		return err
	}
	err = m.gate.Switch(ctx, func() error {
		if m.closed {
			return workspace.ErrUnavailable
		}
		old := m.active
		if old != nil && strings.EqualFold(old.dir.Path, target) {
			return workspace.ErrOccupied
		}
		dir, err := workspace.Reserve(target)
		if err != nil {
			return err
		}

		var inherit *settings.Values
		if old != nil {
			if dir.New {
				v := old.settings.Snapshot()
				inherit = &v
			}
			err = old.disconnect()
		}
		var next *database
		if err == nil {
			next, err = m.open(ctx, dir, inherit)
		}
		if err == nil {
			err = next.prepare(ctx)
		}
		if err == nil {
			err = dir.Advertise(m.port)
		}
		if err == nil {
			err = m.config.Update(func(c *config.Config) error {
				c.Database.Path = target
				return ctx.Err()
			})
		}
		if err != nil {
			if next != nil {
				err = errors.Join(err, next.disconnect())
			}
			err = errors.Join(err, dir.Close())
			if old != nil {
				// A disconnected client cannot cancel recovery of the original DB.
				restored, reopenErr := m.open(context.WithoutCancel(ctx), old.dir, nil)
				m.active = restored
				if reopenErr != nil {
					m.status(old.dir.Path, reopenErr)
					return errors.Join(err, fmt.Errorf("reopen original library: %w", reopenErr), old.dir.Close())
				}
			}
			return err
		}
		m.active = next
		m.status(target, nil)
		if old != nil {
			if err := old.dir.Close(); err != nil {
				m.log.Warn("Release previous database lock", "error", err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("switch database: %w", err)
	}
	m.bus.Publish(events.Change{Topic: events.Reset})
	return nil
}

func (m *databases) close() error {
	return m.gate.Close(func() error {
		m.closed = true
		if m.active == nil {
			return nil
		}
		old := m.active
		m.active = nil
		return errors.Join(old.disconnect(), old.dir.Close())
	})
}

func (m *databases) maintain(ctx context.Context) {
	lib, _, release, err := m.Acquire(ctx)
	if err != nil {
		return
	}
	defer release()
	if err := lib.PurgeExpired(ctx); err != nil {
		m.log.Error("Purge expired posts", "error", err)
	}
}

func (m *databases) size() int64 {
	var size int64
	for _, suffix := range []string{"", "-wal", "-shm"} {
		fi, err := m.active.dir.Root.Stat(filepath.Base(m.active.dir.File()) + suffix)
		if err == nil {
			size += fi.Size()
		}
	}
	return size
}
