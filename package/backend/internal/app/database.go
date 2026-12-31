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

	"postpock/internal/access"
	"postpock/internal/browser"
	"postpock/internal/config"
	"postpock/internal/connect"
	"postpock/internal/events"
	"postpock/internal/exporting"
	"postpock/internal/filestore"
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
	gate        *workspace.Gate
	config      *config.Store
	bus         *events.Bus
	log         *slog.Logger
	port        int
	active      *database
	connections *connect.Service // only the primary owns platform sessions
	platforms   *syncing.Platforms
	members     []member
	online      []bool // which members could be used at the last look
	tasks       *tasks.Scheduler
	models      *models.Manager
	programDir  string
	closed      bool

	mu      sync.RWMutex
	path    string
	problem error
	opened  []*database
}

type database struct {
	keys      *access.Keys
	dir       *workspace.Directory
	db        *store.DB
	library   *library.Service
	settings  *settings.Service
	ingest    *ingest.Service
	exports   *exporting.Service
	bus       *events.Bus
	processor *filestore.Processor
	syncer    *syncing.Service
	index     *indexing.Service
	snapshots *snapshots.Service
	stats     *stats.Service
	gate      *workspace.Gate
	tasks     *tasks.Scheduler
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

// Only preferences travel to a fresh library. In particular, reminder
// progress and the last completed index belong to the old collection.
type inherited struct {
	values settings.Values
	index  map[string]string
}

func (d *database) preferences(ctx context.Context) (*inherited, error) {
	p := &inherited{values: d.settings.Snapshot(), index: make(map[string]string)}
	err := d.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT key,value FROM settings WHERE key IN ('index','model.text','model.image','gpu','mcp.enabled')")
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

func (m *databases) open(ctx context.Context, dir *workspace.Directory, inherit *inherited, primary *database, expected string) (*database, error) {
	db, err := store.Open(ctx, dir.File(), m.config.Snapshot().Parallelism())
	if err != nil {
		return nil, err
	}
	if expected != "" && db.ID != expected {
		return nil, errors.Join(store.ErrInvalidDatabase, db.Close())
	}
	// Reject a second physical copy before constructing a scoped scheduler:
	// closing that copy must never cancel jobs of the live original.
	for _, entry := range m.members {
		if entry.db != nil && entry.ID == db.ID {
			return nil, errors.Join(workspace.ErrCopy, db.Close())
		}
	}
	if primary != nil {
		db.Primary.Store(primary.db)
	}
	gate := m.gate.Member(func() bool {
		p := db.Primary.Load()
		return db.Available() && (p == nil || p.Available())
	})
	queue, bus := m.tasks.ForDatabase(db.ID), m.bus.ForDatabase(db.ID)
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
	s, err := settings.Open(ctx, db, bus, values)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	lib := library.New(db, dir.Root, bus, m.log)
	processor := &filestore.Processor{Root: dir.Root, Media: media.New(m.programDir), Tasks: queue, Log: m.log}
	files := ingest.New(lib, processor, gate)
	index := indexing.New(db, dir.Root, gate, queue, bus, m.models)
	index.UseMedia(processor.Media)
	files.Index = index
	d := &database{dir: dir, db: db, library: lib, settings: s, ingest: files, exports: exporting.New(lib, queue, gate), bus: bus, processor: processor, index: index, gate: gate, tasks: queue}
	d.snapshots = snapshots.New(db, dir.Root, lib, gate, queue, bus, m.log)
	d.snapshots.Apart = func(ctx context.Context, authors []string) error { return m.apartFrom(ctx, db.ID, authors) }
	d.keys = access.NewKeys(db, bus)
	d.stats = stats.New(db, dir.Root, bus, func(ctx context.Context) (int64, error) {
		n, err := d.snapshots.Size(ctx)
		if err != nil && ctx.Err() == nil {
			m.log.Warn("Measure snapshot storage", "error", err)
			return 0, nil
		}
		return n, err
	})
	return d, nil
}

func (m *databases) openConnections(ctx context.Context, d *database) (*connect.Service, error) {
	return connect.New(ctx, d.db, d.dir.Root, d.gate, d.bus, browser.New(m.programDir, m.config.Snapshot()), m.log)
}

// Drain only jobs that could still use the outgoing account. A queued
// selection must never silently run under a different primary's login.
func (m *databases) closeConnections() {
	if m.connections == nil {
		return
	}
	m.tasks.CancelSync()
	m.connections.Close()
	m.connections, m.platforms = nil, nil
}

func (m *databases) bindConnections(primary *database, connections *connect.Service) {
	m.closeConnections()
	m.connections = connections
	m.platforms = syncing.NewPlatforms(primary.settings, connections)
}

func (d *database) bindSync(platforms *syncing.Platforms) {
	d.syncer = syncing.New(d.db, d.library, d.processor, platforms, d.gate, d.bus)
	d.syncer.Index = d.index
}

func (d *database) prepare(ctx context.Context) error {
	if err := d.dir.Prepare(); err != nil {
		return fmt.Errorf("prepare library folders: %w", err)
	}
	d.snapshots.RecoverInterrupted(ctx)
	return d.library.PurgeExpired(ctx)
}

func (d *database) close() error {
	if err := d.tasks.CancelLibrary(context.Background()); err != nil {
		return err
	}
	return d.gate.Close(func() error {
		d.ingest.Close()
		d.library.Wait()
		return errors.Join(d.db.Close(), d.dir.Close())
	})
}

func (m *databases) start(ctx context.Context, path string) (err error) {
	cfg := m.config.Snapshot()
	m.models = models.New(resolve(m.programDir, cfg.Models.Directory), cfg.Sources.HuggingFace, filepath.Join(m.programDir, "dependence", "onnxruntime.dll"), cfg.Parallelism(), m.tasks, m.bus)
	m.models.InitGPU(filepath.Join(m.programDir, "dependence", "gpu"), cfg.Sources.NuGet)
	expected := ""
	if strings.EqualFold(resolve(m.programDir, cfg.Database.Path), path) {
		expected = cfg.Database.ID
	}
	err = m.configure(ctx, member{Path: path, ID: expected}, nil, true)
	if err != nil {
		// Nothing is open, but the libraries that belong together stay
		// known, so that another one of them can become the primary.
		m.status(path, err)
		m.members = []member{{ID: expected, Path: path, problem: err}}
		if expected != "" {
			for _, path := range cfg.Database.Attachments {
				id, problem := store.Identity(ctx, filepath.Join(path, "postpock.db"))
				if problem == nil {
					problem = workspace.ErrClosed
				}
				m.members = append(m.members, member{ID: id, Path: path, problem: problem})
			}
		}
		m.online = make([]bool, len(m.members))
	}
	return err
}

func (m *databases) startIngest(d *database) {
	if err := d.ingest.Start(context.Background()); err != nil {
		m.log.Error("Read pending submissions", "error", err)
	}
}

func (m *databases) listen(port int) error {
	m.port = port
	for i, entry := range m.members {
		if d := entry.db; d != nil {
			if err := d.dir.Advertise(port); err != nil {
				if i == 0 {
					return err
				}
				m.log.Warn("Publish attachment address", "error", err)
			}
		}
	}
	return nil
}

func (m *databases) close(beforeClose func()) error {
	if err := m.tasks.Shutdown(context.Background()); err != nil {
		return err
	}
	return m.gate.Close(func() error {
		m.closed = true
		m.closeConnections()
		m.active = nil
		err := m.models.Close()
		beforeClose()
		for _, entry := range m.members {
			if entry.db != nil {
				err = errors.Join(err, entry.db.close())
			}
		}
		m.members = nil
		return err
	})
}

func (m *databases) maintain(ctx context.Context) {
	m.watch(ctx)
	m.checkRules(ctx)
	services, release, err := m.Acquire(ctx)
	if err != nil {
		return
	}
	defer release()
	for _, services := range services.All() {
		services.Files.Expire(time.Now())
		if err := services.Library.PurgeExpired(ctx); err != nil {
			m.log.Error("Purge expired posts", "error", err)
		}
	}
}

// Besides the maintenance tick, which the rule about time needs, this follows
// every change: automatic indexing starts as soon as there are enough posts.
func (m *databases) checkRules(ctx context.Context) {
	services, release, err := m.Acquire(ctx)
	if err != nil {
		return
	}
	defer release()
	for _, services := range services.All() {
		if err := services.Index.CheckRules(ctx, time.Now()); err != nil {
			m.log.Error("Check automatic indexing rules", "error", err)
		}
	}
}
