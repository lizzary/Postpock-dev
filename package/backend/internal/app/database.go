package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"postpock/internal/browser"
	"postpock/internal/config"
	"postpock/internal/connect"
	"postpock/internal/events"
	"postpock/internal/exporting"
	"postpock/internal/filestore"
	"postpock/internal/httpapi"
	"postpock/internal/indexing"
	"postpock/internal/ingest"
	"postpock/internal/library"
	"postpock/internal/media"
	"postpock/internal/models"
	"postpock/internal/settings"
	"postpock/internal/snapshots"
	"postpock/internal/stats"
	"postpock/internal/store"
	"postpock/internal/syncing"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

// Only the gate protects the active connections. Status remains readable
// while a switch is in progress or no library could be opened.
type databases struct {
	gate       *workspace.Gate
	config     *config.Store
	bus        *events.Bus
	log        *slog.Logger
	port       int
	active     *database
	tasks      *tasks.Scheduler
	models     *models.Manager
	programDir string
	closed     bool

	mu      sync.RWMutex
	path    string
	problem error
}

type database struct {
	dir         *workspace.Directory
	db          *store.DB
	library     *library.Service
	settings    *settings.Service
	ingest      *ingest.Service
	exports     *exporting.Service
	connections *connect.Service
	syncer      *syncing.Service
	index       *indexing.Service
	snapshots   *snapshots.Service
	stats       *stats.Service
	models      *models.Manager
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

func (m *databases) Acquire(ctx context.Context) (httpapi.Services, func(), error) {
	release, err := m.gate.Enter(ctx)
	if err != nil {
		return httpapi.Services{}, nil, err
	}
	if m.active == nil {
		release()
		return httpapi.Services{}, nil, workspace.ErrUnavailable
	}
	d := m.active
	return httpapi.Services{Library: d.library, Prefs: d.settings, Files: d.ingest, Exports: d.exports, Connections: d.connections, Sync: d.syncer, Index: d.index, Snapshots: d.snapshots, Stats: d.stats}, release, nil
}

// Only preferences travel to a fresh library. In particular, reminder
// progress and the last completed index belong to the old collection.
type inherited struct {
	values settings.Values
	index  map[string]string
}

func (d *database) preferences(ctx context.Context) (*inherited, error) {
	p := &inherited{values: d.settings.Snapshot(), index: make(map[string]string)}
	err := d.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT key,value FROM settings WHERE key IN ('index','model.text','model.image')")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var key, value string
			if err := rows.Scan(&key, &value); err != nil {
				return err
			}
			p.index[key] = value
		}
		return rows.Err()
	})
	return p, err
}

func (m *databases) open(ctx context.Context, dir *workspace.Directory, inherit *inherited) (*database, error) {
	db, err := store.Open(ctx, dir.File(), m.config.Snapshot().Parallelism())
	if err != nil {
		return nil, err
	}
	var values *settings.Values
	if inherit != nil {
		values = &inherit.values
		err = db.Write(ctx, func(tx *sql.Tx) error {
			for key, value := range inherit.index {
				if _, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?)", key, value); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, errors.Join(err, db.Close())
		}
	}
	s, err := settings.Open(ctx, db, m.bus, values)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	connections, err := connect.New(ctx, db, dir.Root, m.gate, m.bus, browser.New(m.programDir, m.config.Snapshot()), m.log)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	lib := library.New(db, dir.Root, m.bus, m.log)
	processor := &filestore.Processor{Root: dir.Root, Media: media.New(m.programDir), Tasks: m.tasks, Log: m.log}
	files := ingest.New(lib, processor, m.gate)
	syncer := syncing.New(db, lib, processor, s, m.gate, m.bus, connections)
	index := indexing.New(db, dir.Root, m.gate, m.tasks, m.bus, m.models)
	files.Index, syncer.Index = index, index
	d := &database{dir: dir, db: db, library: lib, settings: s, ingest: files, exports: exporting.New(lib, m.tasks, m.gate), connections: connections, syncer: syncer, index: index, models: m.models}
	d.snapshots = snapshots.New(db, dir.Root, lib, m.gate, m.tasks, m.bus, m.log)
	d.stats = stats.New(db, dir.Root, m.bus, d.snapshots.Size)
	if err := m.models.Bind(ctx, db); err != nil {
		return nil, errors.Join(err, d.disconnect())
	}
	return d, nil
}

func (d *database) prepare(ctx context.Context) error {
	if err := d.dir.Prepare(); err != nil {
		return fmt.Errorf("prepare library folders: %w", err)
	}
	if err := d.snapshots.Reconcile(ctx); err != nil {
		return fmt.Errorf("recover snapshots: %w", err)
	}
	return d.library.PurgeExpired(ctx)
}

func (d *database) disconnect() error {
	d.connections.Close()
	d.ingest.Close()
	d.library.Wait()
	return errors.Join(d.models.Bind(context.Background(), nil), d.db.Close())
}

func (m *databases) start(ctx context.Context, path string) (err error) {
	cfg := m.config.Snapshot()
	m.models = models.New(resolve(m.programDir, cfg.Models.Directory), cfg.Sources.HuggingFace, filepath.Join(m.programDir, "dependence", "onnxruntime.dll"), cfg.Parallelism(), m.tasks, m.bus)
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
	m.startIngest(d)
	d.ingest.Activate()
	return nil
}

func (m *databases) startIngest(d *database) {
	if err := d.ingest.Start(context.Background()); err != nil {
		m.log.Error("Read pending submissions", "error", err)
	}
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
	var opening *database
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

		var inherit *inherited
		if old != nil {
			if dir.New {
				inherit, err = old.preferences(ctx)
				if err != nil {
					return errors.Join(err, dir.Close())
				}
			}
			if err := m.tasks.CancelLibrary(context.WithoutCancel(ctx)); err != nil {
				return errors.Join(err, dir.Close())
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
				if reopenErr == nil {
					if reopenErr = restored.snapshots.Reconcile(context.WithoutCancel(ctx)); reopenErr != nil {
						reopenErr = errors.Join(reopenErr, restored.disconnect())
						restored = nil
					}
				}
				m.active = restored
				if reopenErr != nil {
					m.status(old.dir.Path, reopenErr)
					return errors.Join(err, fmt.Errorf("reopen original library: %w", reopenErr), old.dir.Close())
				}
				opening = restored
				m.startIngest(restored)
			}
			return err
		}
		m.active = next
		opening = next
		m.startIngest(next)
		m.status(target, nil)
		if old != nil {
			if err := old.dir.Close(); err != nil {
				m.log.Warn("Release previous database lock", "error", err)
			}
		}
		return nil
	})
	if opening != nil {
		opening.ingest.Activate()
	}
	if err != nil {
		return fmt.Errorf("switch database: %w", err)
	}
	m.bus.Publish(events.Change{Topic: events.Reset})
	return nil
}

func (m *databases) close() error {
	if err := m.tasks.Shutdown(context.Background()); err != nil {
		return err
	}
	return m.gate.Close(func() error {
		m.closed = true
		if m.active == nil {
			return m.models.Close()
		}
		old := m.active
		m.active = nil
		return errors.Join(old.disconnect(), old.dir.Close(), m.models.Close())
	})
}

func (m *databases) maintain(ctx context.Context) {
	services, release, err := m.Acquire(ctx)
	if err != nil {
		return
	}
	defer release()
	services.Files.Expire(time.Now())
	if err := services.Index.CheckRules(ctx, time.Now()); err != nil {
		m.log.Error("Check automatic indexing rules", "error", err)
	}
	if err := services.Library.PurgeExpired(ctx); err != nil {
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
