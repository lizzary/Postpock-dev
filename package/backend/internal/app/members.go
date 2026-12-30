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
	"postpock/internal/library"
	"postpock/internal/store"
	"postpock/internal/workspace"
)

// Only the primary's mount rows are read. Offline members retain their identity
// so another disk at the same path cannot inherit their references or grants.
type member struct {
	ID, Path string
	db       *database
	problem  error
	retry    bool // asked for by the user, who has to hear why it fails
	create   bool // may start a new library in an empty folder
}

func (m *databases) Acquire(ctx context.Context) (httpapi.Services, func(), error) {
	leave, err := m.gate.Enter(ctx)
	if err != nil {
		return httpapi.Services{}, nil, err
	}
	if m.active == nil {
		_, _, problem := m.Status()
		leave()
		if errors.Is(problem, store.ErrDatabaseVersion) {
			return httpapi.Services{}, nil, problem
		}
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
			Connections: m.connections, Bus: d.bus, Sync: d.syncer, Index: d.index, Snapshots: d.snapshots, Stats: d.stats})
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
	if entry.create {
		if _, err := os.Stat(path); err != nil {
			return nil, err
		}
	}
	existing := entry.ID != "" || primary != nil && !entry.create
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
			return workspace.ErrMounted
		}
		d, openErr := m.load(ctx, e, primary)
		if openErr == nil {
			openErr = apart(ctx, next, d)
			if openErr != nil && !containsDB(m.members, d) {
				openErr = errors.Join(openErr, d.close())
			}
		}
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
			return workspace.ErrCopy
		}
		next = append(next, member{ID: d.db.ID, Path: d.dir.Path, db: d})
	}
	connections := m.connections
	if primary != m.active {
		// Validate the candidate before retiring the previous login. Mounting
		// an attachment never opens, decrypts or updates its saved account.
		connections, err = m.openConnections(ctx, primary)
		if err != nil {
			return err
		}
		defer func() {
			if err != nil {
				connections.Close()
			}
		}()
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
	if primary != m.active {
		m.bindConnections(primary, connections)
	}
	m.active, m.members, m.online = primary, next, make([]bool, len(next))
	var opened []*database
	for i, e := range next {
		m.online[i] = e.db != nil
		if d := e.db; d != nil {
			opened = append(opened, d)
			if d.syncer == nil || d.syncer.Platforms != m.platforms {
				d.bindSync(m.platforms)
			}
			if d == primary {
				d.index.UseRules(nil)
				d.db.Primary.Store(nil)
			} else {
				d.index.UseRules(primary.index)
				d.db.Primary.Store(primary.db)
			}
		}
	}
	m.mu.Lock()
	m.opened = opened
	m.mu.Unlock()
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

// Loading a snapshot of one library into another leaves both with the same
// author IDs. Every request about such an author would be ambiguous.
func apart(ctx context.Context, open []member, d *database) error {
	ids, err := d.library.AuthorIDs(ctx)
	if err != nil {
		return err
	}
	for _, e := range open {
		if e.db == nil {
			continue
		}
		if err := e.db.library.Apart(ctx, ids); err != nil {
			return err
		}
	}
	return nil
}

// A task loading a snapshot holds the gate of its own library. Waiting for the
// gate of the list as well could block both, so read a copy of the list. A
// library that is closed in the meantime no longer matters.
func (m *databases) apartFrom(ctx context.Context, own string, ids []string) error {
	m.mu.RLock()
	open := slices.Clone(m.opened)
	m.mu.RUnlock()
	for _, d := range open {
		var same *library.SameAuthors
		if d.db.ID != own && errors.As(d.library.Apart(ctx, ids), &same) {
			return same
		}
	}
	return ctx.Err()
}

// Handles stay dead after a drive was pulled out, even when it is back at the
// same place, and they would keep the lock of the directory. The entry stays.
func (m *databases) release(i int) {
	d := m.members[i].db
	m.members[i].db = nil
	if i == 0 {
		m.closeConnections()
		m.active = nil
	}
	if d == nil {
		return
	}
	if err := d.close(); err != nil {
		m.log.Warn("Release library", "database", d.db.ID, "error", err)
	}
}

func (m *databases) Switch(ctx context.Context, path string) error {
	return m.Configure(ctx, httpapi.DatabaseChange{Path: path})
}

func (m *databases) Configure(ctx context.Context, c httpapi.DatabaseChange) error {
	kept := false
	err := m.gate.Switch(ctx, func() error {
		if m.closed {
			return workspace.ErrUnavailable
		}
		before := slices.Clone(m.members)
		err := m.change(ctx, c)
		kept = err == nil && containsDB(before, m.active)
		return err
	})
	if err == nil {
		// Whatever a page shows stays valid while its primary was open before:
		// it only reads again. Anything else is another library altogether.
		topic := events.Reset
		if kept {
			topic = events.Databases
		}
		m.bus.Publish(events.Change{Topic: topic})
	}
	return err
}

func (m *databases) change(ctx context.Context, c httpapi.DatabaseChange) error {
	if c.Path != "" {
		return m.choose(ctx, c)
	}
	if len(m.members) == 0 {
		return workspace.ErrUnavailable
	}
	first := m.members[0]
	list := slices.Clone(m.members[1:])
	byID := func(id string) int {
		return slices.IndexFunc(list, func(v member) bool { return v.ID == id && id != "" })
	}
	switch {
	case c.Mount != "":
		// An offline disk can return to its original path. Retry it with
		// its saved ID, without accepting an unrelated replacement.
		i := slices.IndexFunc(list, func(v member) bool { return strings.EqualFold(v.Path, c.Mount) })
		if i < 0 {
			// Windows may also give its drive another letter.
			id, _ := store.Identity(ctx, filepath.Join(c.Mount, "postpock.db"))
			if i = byID(id); i >= 0 && list[i].db != nil && list[i].db.db.Check(ctx) == nil {
				return workspace.ErrCopy
			} else if i >= 0 {
				list[i].Path = c.Mount
			}
		}
		switch {
		case strings.EqualFold(first.Path, c.Mount):
			return workspace.ErrMounted
		case i < 0:
			list = append(list, member{Path: c.Mount, create: c.Create})
		case list[i].db != nil && list[i].db.db.Check(ctx) == nil:
			return workspace.ErrMounted
		default:
			m.release(i + 1)
			list[i].db, list[i].retry = nil, true
		}
	case c.Detach != "":
		i := byID(c.Detach)
		if i < 0 {
			return library.ErrNotFound
		}
		list = slices.Delete(list, i, i+1)
	case c.Promote != "":
		i := byID(c.Promote)
		if i < 0 {
			return library.ErrNotFound
		}
		first, list[i] = list[i], first
		// Without an identity there is nothing to remember a missing library by.
		list = slices.DeleteFunc(list, func(v member) bool { return v.ID == "" })
	default:
		return workspace.ErrOccupied
	}
	return m.configure(ctx, first, list, false)
}

// choose makes the library at a path the primary one, with the attachments
// it was given or else those it had the last time.
func (m *databases) choose(ctx context.Context, c httpapi.DatabaseChange) error {
	first := member{Path: c.Path}
	current := len(m.members) > 0 && strings.EqualFold(c.Path, m.members[0].Path)
	if current {
		// Retrying a library that is missing must never create a
		// replacement on an empty drive.
		first.ID = m.members[0].ID
		if m.active != nil && m.active.db.Check(ctx) != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			m.status(first.Path, workspace.ErrUnavailable)
			if err := m.models.Bind(ctx, nil); err != nil {
				return err
			}
			m.release(0)
		} else if m.active != nil && c.Attachments == nil {
			return workspace.ErrMounted
		}
	}
	var list []member
	if c.Attachments != nil {
		list = make([]member, 0, len(c.Attachments))
		for _, path := range c.Attachments {
			list = append(list, member{Path: path})
		}
	}
	// A library that was copied to another place keeps its identity. To go on
	// with the copy, the one at the old place has to be closed first.
	if moved := m.copyOf(ctx, c.Path); moved >= 0 && !current {
		old := m.members[moved]
		m.release(moved)
		err := m.configure(ctx, first, list, false)
		if err != nil && moved == 0 {
			err = errors.Join(err, m.configure(context.WithoutCancel(ctx), member{ID: old.ID, Path: old.Path}, nil, false))
		} else if err != nil {
			err = errors.Join(err, m.change(context.WithoutCancel(ctx), httpapi.DatabaseChange{Mount: old.Path}))
		}
		return err
	}
	return m.configure(ctx, first, list, false)
}

func (m *databases) copyOf(ctx context.Context, path string) int {
	id, err := store.Identity(ctx, filepath.Join(path, "postpock.db"))
	if err != nil || id == "" {
		return -1
	}
	return slices.IndexFunc(m.members, func(v member) bool { return v.db != nil && v.ID == id && !strings.EqualFold(v.Path, path) })
}

// Nothing tells the program that a drive was pulled out or is back. Compare
// what can be used on every maintenance tick, and announce it when that changes.
func (m *databases) watch(ctx context.Context) {
	release, err := m.gate.Enter(ctx)
	if err != nil {
		return
	}
	defer release()
	changed := false
	for i, e := range m.members {
		now := e.db != nil && e.db.db.Check(ctx) == nil
		if ctx.Err() != nil {
			return
		}
		if now == m.online[i] {
			continue
		}
		m.online[i], changed = now, true
		if i == 0 && now {
			m.status(e.Path, nil)
		} else if i == 0 {
			m.status(e.Path, workspace.ErrUnavailable)
		}
	}
	if changed {
		m.bus.Publish(events.Change{Topic: events.Databases})
	}
}
