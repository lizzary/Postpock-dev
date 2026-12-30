package app

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"postpock/internal/config"
	"postpock/internal/events"
	"postpock/internal/httpapi"
	"postpock/internal/store"
	"postpock/internal/workspace"
)

// Only the primary's mount rows are read. Offline members retain their identity
// so another disk at the same path cannot inherit their references or grants.
type member struct {
	ID, Path string
	db       *database
	problem  error
	retry    bool
}

func (m *databases) Acquire(ctx context.Context) (httpapi.Services, func(), error) {
	leave, err := m.gate.Enter(ctx)
	if err != nil {
		return httpapi.Services{}, nil, err
	}
	if m.active == nil {
		leave()
		return httpapi.Services{}, nil, workspace.ErrUnavailable
	}
	var leases []func()
	release := func() {
		for _, f := range leases {
			f()
		}
		leave()
	}
	var members []httpapi.Services
	for i, entry := range m.members {
		d := entry.db
		if d == nil {
			continue
		}
		done, e := d.gate.Enter(ctx)
		if e == nil {
			if err := d.db.Check(ctx); err != nil {
				done()
				e = workspace.ErrUnavailable
			}
		}
		if e != nil {
			if ctx.Err() != nil {
				release()
				return httpapi.Services{}, nil, ctx.Err()
			}
			if i == 0 {
				if errors.Is(e, workspace.ErrUnavailable) {
					m.status(entry.Path, e)
				}
				release()
				return httpapi.Services{}, nil, e
			}
			continue
		}
		leases = append(leases, done)
		members = append(members, httpapi.Services{ID: entry.ID, Path: entry.Path, DB: d.db,
			Keys: m.active.keys, Library: d.library, Prefs: m.active.settings, Files: d.ingest, Exports: d.exports,
			Connections: d.connections, Sync: d.syncer, Index: d.index, Snapshots: d.snapshots, Stats: d.stats})
	}
	root := members[0]
	root.Members = members
	if _, _, problem := m.Status(); problem != nil {
		m.status(root.Path, nil)
	}
	return root, release, nil
}

func (d *database) mounts(ctx context.Context) ([]member, error) {
	var entries []member
	err := d.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT database_id,value FROM library_refs WHERE kind='mount' ORDER BY position,database_id")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v member
			if err := rows.Scan(&v.ID, &v.Path); err != nil {
				return err
			}
			entries = append(entries, v)
		}
		return rows.Err()
	})
	return entries, err
}

func (d *database) saveMounts(ctx context.Context, entries []member) error {
	return d.db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM library_refs WHERE kind='mount'"); err != nil {
			return err
		}
		for pos, e := range entries {
			_, err := tx.ExecContext(ctx, "INSERT INTO library_refs(kind,scope,database_id,object_id,value,position) VALUES('mount','',?,'',?,?)", e.ID, e.Path, pos)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (m *databases) load(ctx context.Context, entry member, primary *database) (*database, error) {
	path, err := workspace.Check(entry.Path)
	if err != nil {
		return nil, err
	}
	for _, old := range m.members {
		if strings.EqualFold(old.Path, path) && old.db != nil {
			if entry.ID != "" && entry.ID != old.ID {
				return nil, workspace.ErrOccupied
			}
			if err := old.db.db.Check(ctx); err != nil {
				return nil, err
			}
			return old.db, nil
		}
	}
	existing := primary != nil || entry.ID != ""
	if existing {
		if _, err := os.Lstat(filepath.Join(path, "postpock.db")); err != nil {
			return nil, err
		}
	}
	lock, err := workspace.Reserve(path)
	if err != nil {
		return nil, err
	}
	var inherit *inherited
	if lock.New {
		if existing {
			return nil, errors.Join(workspace.ErrOccupied, lock.Close())
		}
		if m.active != nil && m.active.db.Check(ctx) == nil {
			inherit, err = m.active.preferences(ctx)
			if err != nil {
				return nil, errors.Join(err, lock.Close())
			}
		}
	}
	d, err := m.open(ctx, lock, inherit, primary, entry.ID)
	if err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	if err = d.prepare(ctx); err == nil && m.port != 0 {
		err = lock.Advertise(m.port)
	}
	if err != nil {
		return nil, errors.Join(err, d.close())
	}
	return d, nil
}

func containsDB(list []member, d *database) bool {
	return slices.ContainsFunc(list, func(e member) bool { return e.db == d })
}

// Stage only new directories. A rejected edit never closes a working member.
// A nil attachments list restores the selected primary's saved membership.
// An explicit empty list opens it alone.
func (m *databases) configure(ctx context.Context, first member, attachments []member, startup bool) (err error) {
	var next []member
	defer func() {
		if err != nil {
			for _, e := range next {
				if e.db != nil && !containsDB(m.members, e.db) {
					err = errors.Join(err, e.db.close())
				}
			}
		}
	}()
	primary, err := m.load(ctx, first, nil)
	if err != nil {
		return err
	}
	next = append(next, member{ID: primary.db.ID, Path: primary.dir.Path, db: primary})
	saved, err := primary.mounts(ctx)
	if err != nil {
		return err
	}
	restore := attachments == nil
	if restore {
		attachments = saved
	}
	for _, e := range attachments {
		if slices.ContainsFunc(next, func(v member) bool { return e.ID != "" && e.ID == v.ID || strings.EqualFold(e.Path, v.Path) }) {
			return workspace.ErrOccupied
		}
		d, openErr := m.load(ctx, e, primary)
		if openErr != nil {
			if e.ID == "" || e.retry || ctx.Err() != nil {
				return openErr
			}
			m.log.Warn("Attachment offline", "database", e.ID, "error", openErr)
			next = append(next, member{ID: e.ID, Path: e.Path, problem: openErr})
			continue
		}
		if slices.ContainsFunc(next, func(v member) bool { return v.ID == d.db.ID }) {
			if !containsDB(m.members, d) {
				_ = d.close()
			}
			return workspace.ErrOccupied
		}
		next = append(next, member{ID: d.db.ID, Path: d.dir.Path, db: d})
	}
	if primary != m.active {
		if err = m.models.Bind(ctx, primary.db); err != nil {
			return err
		}
		defer func() {
			if err != nil {
				var old *store.DB
				if m.active != nil {
					old = m.active.db
				}
				err = errors.Join(err, m.models.Bind(context.Background(), old))
			}
		}()
	}
	if !restore {
		if err = primary.saveMounts(ctx, next[1:]); err != nil {
			return err
		}
	}
	// The config mirror is for recovery only. A deliberate cleanup of the
	// primary table must not resurrect old attachments on the next start.
	if !startup || strings.EqualFold(resolve(m.programDir, m.config.Snapshot().Database.Path), first.Path) {
		err = m.config.Update(func(c *config.Config) error {
			if !startup {
				c.Database.Path = primary.dir.Path
			}
			c.Database.ID = primary.db.ID
			c.Database.Attachments = nil
			for _, e := range next[1:] {
				c.Database.Attachments = append(c.Database.Attachments, e.Path)
			}
			return ctx.Err()
		})
		if err != nil {
			if !restore {
				err = errors.Join(err, primary.saveMounts(context.Background(), saved))
			}
			return err
		}
	}
	// Rebind retained services before releasing the previous primary.
	old := m.members
	m.active, m.members = primary, next
	for _, e := range next {
		if d := e.db; d != nil {
			d.syncer.UseSettings(primary.settings)
			if d == primary {
				d.index.UseRules(nil)
				d.db.Primary.Store(nil)
			} else {
				d.index.UseRules(primary.index)
				d.db.Primary.Store(primary.db)
			}
		}
	}
	for _, e := range old {
		if e.db != nil && !containsDB(next, e.db) {
			if closeErr := e.db.close(); closeErr != nil {
				m.log.Warn("Close library", "database", e.ID, "error", closeErr)
			}
		}
	}
	for _, e := range next {
		d := e.db
		if d == nil {
			continue
		}
		if !containsDB(old, d) {
			m.startIngest(d)
			d.ingest.Activate()
		}
	}
	m.status(primary.dir.Path, nil)
	return nil
}

func (m *databases) Switch(ctx context.Context, path string) error {
	return m.Configure(ctx, httpapi.DatabaseChange{Path: path})
}

func (m *databases) Configure(ctx context.Context, c httpapi.DatabaseChange) error {
	err := m.gate.Switch(ctx, func() error {
		if m.closed {
			return workspace.ErrUnavailable
		}
		if c.Path != "" {
			first := member{Path: c.Path}
			// Retrying a failed startup at the same path must never create a
			// replacement library on an empty drive.
			if m.active == nil {
				cfg := m.config.Snapshot()
				if strings.EqualFold(resolve(m.programDir, cfg.Database.Path), c.Path) {
					first.ID = cfg.Database.ID
				}
			} else if strings.EqualFold(c.Path, m.active.dir.Path) && c.Attachments == nil {
				if m.active.db.Check(ctx) == nil {
					return workspace.ErrOccupied
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				first.ID = m.active.db.ID
				// Release stale handles before reacquiring the same directory lock.
				broken := m.active
				m.active = nil
				m.members[0].db = nil
				m.status(first.Path, workspace.ErrUnavailable)
				if err := m.models.Bind(ctx, nil); err != nil {
					m.active = broken
					m.members[0].db = broken
					return err
				}
				if err := broken.close(); err != nil {
					m.log.Warn("Release unavailable primary", "error", err)
				}
			}
			var list []member
			if c.Attachments != nil {
				list = make([]member, 0, len(c.Attachments))
				for _, path := range c.Attachments {
					list = append(list, member{Path: path})
				}
			}
			return m.configure(ctx, first, list, false)
		}
		if m.active == nil {
			return workspace.ErrUnavailable
		}
		first := m.members[0]
		list := slices.Clone(m.members[1:])
		switch {
		case c.Mount != "":
			// An offline disk can return to its original path. Retry it with
			// its saved ID, without accepting an unrelated replacement.
			i := slices.IndexFunc(list, func(v member) bool { return strings.EqualFold(v.Path, c.Mount) })
			if i < 0 {
				list = append(list, member{Path: c.Mount})
			} else if list[i].db == nil {
				list[i].retry = true
			} else {
				return workspace.ErrOccupied
			}
		case c.Detach != "":
			i := slices.IndexFunc(list, func(v member) bool { return v.ID == c.Detach })
			if i < 0 {
				return workspace.ErrOccupied
			}
			list = slices.Delete(list, i, i+1)
		case c.Promote != "":
			i := slices.IndexFunc(list, func(v member) bool { return v.ID == c.Promote })
			if i < 0 {
				return workspace.ErrOccupied
			}
			first, list[i] = list[i], first
		default:
			return workspace.ErrOccupied
		}
		return m.configure(ctx, first, list, false)
	})
	if err == nil {
		m.bus.Publish(events.Change{Topic: events.Reset})
	}
	return err
}
