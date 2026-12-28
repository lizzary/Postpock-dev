package gpu

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"postpock/internal/engine"
	"postpock/internal/events"
	"postpock/internal/host"
	"postpock/internal/store"
	"postpock/internal/tasks"
)

var ErrUnavailable = engine.ErrGPU

type Preference struct {
	Enabled bool     `json:"enabled"`
	Devices []string `json:"devices"`
}

type Manager struct {
	dir, base string
	engine    *engine.Engine
	queue     *tasks.Scheduler
	bus       *events.Bus

	// Settings and installation commits are serialized. Long downloads and
	// GPU calls never block a status read from the TUI or the event stream.
	mu    sync.Mutex
	db    *store.DB
	state atomic.Pointer[State]
}

func New(dir, base string, e *engine.Engine, queue *tasks.Scheduler, bus *events.Bus) *Manager {
	m := &Manager{dir: dir, base: strings.TrimRight(base, "/"), engine: e, queue: queue, bus: bus}
	s := initial()
	s.Installed = installed(dir) != nil
	m.state.Store(&s)
	return m
}

func (m *Manager) Snapshot() State {
	s := *m.state.Load()
	s.Adapters = slices.Clone(s.Adapters)
	s.Devices = slices.Clone(s.Devices)
	return s
}

func (m *Manager) Names() []string {
	s := m.state.Load()
	if !s.Enabled {
		return nil
	}
	selected, err := s.selected()
	if err != nil {
		return nil
	}
	var names []string
	for _, a := range selected[:min(2, len(selected))] {
		names = append(names, a.Name)
	}
	return names
}

func (s State) available() []Adapter {
	var cards []Adapter
	for _, d := range s.Adapters {
		if d.Available {
			cards = append(cards, d)
		}
	}
	slices.SortFunc(cards, func(a, b Adapter) int {
		if c := cmp.Compare(b.Memory, a.Memory); c != 0 {
			return c
		}
		return cmp.Compare(a.UUID, b.UUID)
	})
	return cards
}

func (s State) selected() ([]Adapter, error) {
	if s.Driver.Status != "passed" || s.CUDA.Status != "passed" || s.CuDNN.Status != "passed" || s.Runtime.Status != "passed" || !s.Installed {
		return nil, fmt.Errorf("%w: verify the driver, CUDA, cuDNN and runtime first", ErrUnavailable)
	}
	if len(s.Devices) == 0 {
		return nil, fmt.Errorf("%w: select at least one device", ErrUnavailable)
	}
	var selected []Adapter
	for _, a := range s.available() {
		if slices.Contains(s.Devices, a.UUID) {
			selected = append(selected, a)
		}
	}
	if len(selected) != len(s.Devices) {
		return nil, fmt.Errorf("%w: unknown or duplicate device", ErrUnavailable)
	}
	return selected, nil
}

func (s State) plan(dir string) map[string]engine.GPUDevice {
	if !s.Enabled {
		return nil
	}
	result := map[string]engine.GPUDevice{}
	cards, err := s.selected()
	if err != nil {
		return result
	}
	for i, kind := range []string{"text", "image"} {
		d := cards[i%len(cards)]
		result[kind] = engine.GPUDevice{UUID: d.UUID, Name: d.Name, Dir: dir, Version: s.Runtime.Version}
	}
	return result
}

// The choice belongs to the library, but the installed runtime is shared.
// A stale preference must fail GPU inference explicitly, never select CPU.
func (m *Manager) Bind(ctx context.Context, db *store.DB) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := Preference{Devices: []string{}}
	if db != nil {
		err := db.Read(ctx, func(tx *sql.Tx) error {
			var raw string
			err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='gpu'").Scan(&raw)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			return json.Unmarshal([]byte(raw), &p)
		})
		if err != nil {
			return fmt.Errorf("read GPU preference: %w", err)
		}
	}
	s := m.Snapshot()
	if p.Enabled && s.Driver.Status == "pending" {
		checked, err := m.check(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.Driver.fail(err)
		} else {
			s = checked
		}
	}
	s.Preference = p
	m.db = db
	m.apply(s)
	return nil
}

func (m *Manager) apply(s State) {
	m.engine.SetGPU(s.plan(m.dir))
	m.state.Store(&s)
}

func (m *Manager) save(ctx context.Context, p Preference) error {
	if m.db == nil {
		return fmt.Errorf("%w: no active library", ErrUnavailable)
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return m.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES('gpu',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(b))
		return err
	})
}

func (m *Manager) Use(ctx context.Context, p Preference) error {
	defer m.changed()
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.Snapshot()
	explicit := len(p.Devices) > 0
	if p.Devices == nil {
		if cards := s.available(); p.Enabled && len(cards) > 0 {
			p.Devices = []string{cards[0].UUID}
		} else {
			p.Devices = s.Devices
		}
	}
	s.Preference = Preference{Enabled: p.Enabled, Devices: slices.Clone(p.Devices)}
	if p.Enabled || explicit {
		if _, err := s.selected(); err != nil {
			return err
		}
		if r := installed(m.dir); r == nil || r.CUDA != s.CUDAMajor {
			return fmt.Errorf("%w: runtime files missing or changed", ErrUnavailable)
		}
	}
	if err := m.save(ctx, s.Preference); err != nil {
		return err
	}
	m.apply(s)
	return nil
}

func (m *Manager) changed() {
	m.bus.Publish(events.Change{Topic: events.GPU})
}

func (m *Manager) Start(kind string) (string, error) {
	job := tasks.Job{Type: kind}
	switch kind {
	case "gpu-install":
		s := m.state.Load()
		if s.CuDNN.Status != "passed" {
			return "", fmt.Errorf("%w: environment check required", ErrUnavailable)
		}
		job.Unit, job.Total = "bytes", s.DownloadBytes
	case "gpu-check", "gpu-remove":
	default:
		return "", fmt.Errorf("unknown GPU task %q", kind)
	}
	job.Run = func(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
		defer m.changed()
		var err error
		switch kind {
		case "gpu-check":
			t.Progress("checking", 0, 0)
			var s State
			s, err = m.check(ctx)
			if err == nil {
				m.mu.Lock()
				s.Preference = m.Snapshot().Preference
				m.apply(s)
				m.mu.Unlock()
				return tasks.Result{"available": int64(len(s.available()))}, nil
			}
		case "gpu-install":
			err = m.install(ctx, t)
		case "gpu-remove":
			err = m.remove(ctx, t)
		}
		if err != nil {
			if host.DiskFull(err) {
				return nil, tasks.Fail("diskFull", err)
			}
			if errors.Is(err, ErrUnavailable) || kind == "gpu-check" {
				return nil, tasks.Fail("gpuUnavailable", err)
			}
			return nil, err
		}
		return tasks.Result{}, nil
	}
	return m.queue.Submit(job)
}

func (m *Manager) check(ctx context.Context) (State, error) {
	s, err := probe(ctx)
	if err != nil {
		return s, err
	}
	record := installed(m.dir)
	s.Installed = record != nil
	if s.CuDNN.Status != "passed" {
		return s, nil
	}
	if record == nil || record.CUDA != s.CUDAMajor {
		s.Runtime.fail(errors.New("install the matching GPU runtime"))
		return s, nil
	}
	for i := range s.Adapters {
		a := &s.Adapters[i]
		if a.Reason != "" {
			continue
		}
		a.Available = slices.Contains(record.Verified, a.UUID)
		if !a.Available {
			a.Reason = "reinstall runtime to verify this adapter"
		}
	}
	if len(s.available()) == 0 {
		s.Runtime.fail(errors.New("no verified adapters present"))
	} else {
		s.Runtime.pass(s.Runtime.Required)
	}
	return s, nil
}

func (m *Manager) remove(ctx context.Context, t *tasks.Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := t.Commit(); err != nil {
		return err
	}
	s := m.Snapshot()
	s.Preference = Preference{Devices: []string{}}
	if err := m.save(ctx, s.Preference); err != nil {
		return err
	}
	m.engine.SetGPU(nil)
	if err := os.RemoveAll(m.dir); err != nil {
		m.state.Store(&s)
		return err
	}
	s.Installed = false
	s.Runtime.Version = ""
	if s.CuDNN.Status == "passed" {
		s.Runtime.fail(errors.New("GPU runtime not installed"))
	}
	for i := range s.Adapters {
		s.Adapters[i].Available = false
	}
	m.state.Store(&s)
	return nil
}
