package models

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/gofrs/flock"

	"postpock/internal/config"
	"postpock/internal/host"
	"postpock/internal/workspace"
)

var ErrDirectory = errors.New("cannot use model directory")

func (m *Manager) Directory() string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dir
}

// SetDirectory switches the existing manager so every open library follows
// the change. Download jobs retain their installation until they finish.
func (m *Manager) SetDirectory(ctx context.Context, path string) error {
	dir, err := workspace.Check(path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrDirectory, err)
	}
	if host.IsDatabase(dir) {
		return fmt.Errorf("%w: %w", ErrDirectory, workspace.ErrNested)
	}
	changed := false
	defer func() {
		if changed {
			m.changed()
		}
	}()
	m.lease.Lock()
	defer m.lease.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	same := strings.EqualFold(m.dir, dir)
	for _, e := range m.entries {
		if !same && e.State == "downloading" {
			return ErrBusy
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("%w: %w", ErrDirectory, err)
	}
	if err := m.config.Update(func(c *config.Config) error {
		c.Models.Directory = dir
		return ctx.Err()
	}); err != nil {
		return err
	}
	if !same {
		m.dir = dir
	}
	changed = m.scan() || !same
	if changed {
		m.activate(!same)
	}
	return nil
}

// A second PostPock process can install or remove weights. Skip a maintenance
// pass during inference instead of making request handling wait for a load.
func (m *Manager) Refresh() {
	if !m.lease.TryLock() {
		return
	}
	m.mu.Lock()
	changed := m.scan()
	if changed {
		m.activate(false)
	}
	m.mu.Unlock()
	m.lease.Unlock()
	if changed {
		m.changed()
	}
}

func (m *Manager) scan() bool {
	changed := false
	for i := range m.entries {
		e := &m.entries[i]
		if e.State == "downloading" {
			continue
		}
		state, done := e.State, e.Done
		e.inspect(m.dir)
		changed = changed || state != e.State || done != e.Done
	}
	return changed
}

// Keep the lock beside both the final and partial directories, so renames
// and resets cannot invalidate another instance's lock.
func (m *Manager) fileLock(id string) *flock.Flock {
	return flock.New(filepath.Join(m.dir, id+".lock"))
}

func (m *Manager) lockForRead(id string) (*flock.Flock, error) {
	lock := m.fileLock(id)
	ok, err := lock.TryRLock()
	if err != nil || !ok {
		return nil, ErrGone
	}
	if _, err := os.Stat(filepath.Join(m.dir, id, marker)); err != nil {
		lock.Close()
		return nil, ErrGone
	}
	return lock, nil
}

func (m *Manager) lockForWrite(e *installation) (*flock.Flock, error) {
	if e.State == "downloading" {
		return nil, ErrBusy
	}
	if err := os.MkdirAll(m.dir, 0700); err != nil {
		return nil, err
	}
	lock := m.fileLock(e.ID)
	ok, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrBusy
	}
	if err := e.checkFiles(m.dir); err != nil {
		lock.Close()
		return nil, err
	}
	return lock, nil
}

// A user-selected parent may contain unrelated data under a catalog ID.
// Never reset or replace such a directory, or follow links in a partial tree.
func (e *installation) checkFiles(dir string) error {
	allowed := map[string]fs.FileMode{".": fs.ModeDir, marker: 0}
	for _, f := range e.Files {
		allowed[filepath.FromSlash(f.Path)] = 0
		for parent := filepath.Dir(f.Path); parent != "."; parent = filepath.Dir(parent) {
			allowed[parent] = fs.ModeDir
		}
	}
	for _, subdir := range []string{e.ID, e.ID + ".partial"} {
		root := filepath.Join(dir, subdir)
		err := filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
			if name == root && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, name)
			if err != nil {
				return err
			}
			want, ok := allowed[rel]
			if !ok || d.Type() != want {
				return fmt.Errorf("%w: unexpected entry %q", ErrBusy, name)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
