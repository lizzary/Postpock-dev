// Package models owns the shared installations and the active library's choices.
package models

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"postpock/internal/config"
	"postpock/internal/engine"
	"postpock/internal/events"
	"postpock/internal/gpu"
	"postpock/internal/store"
	"postpock/internal/tasks"
)

var (
	ErrUnknown = errors.New("unknown model")
	ErrBusy    = errors.New("model already installed or its selection changed")
	ErrGone    = errors.New("selected model no longer available")
	ErrMemory  = engine.ErrMemory
	ErrRuntime = engine.ErrRuntime
	ErrGPU     = engine.ErrGPU
)

// Busy is a reason why model files or their directory cannot change right now.
// The web app has an explanation for each.
type Busy string

const (
	Downloading Busy = "modelDownloading" // by this instance
	InUse       Busy = "modelInUse"       // by another instance
	OtherFiles  Busy = "modelFiles"       // in the folder of the model
)

func (b Busy) Error() string { return "model files unavailable: " + string(b) }

type Input = engine.Input

// Spec is an immutable handle. Its serial prevents a late write even after
// switching away and back to the same model during one inference.
type Spec struct {
	ID               string  `json:"id"`
	Kind             string  `json:"kind"`
	Name             string  `json:"name"`
	Dimension        int     `json:"dimension"`
	Threshold        float32 `json:"threshold"`
	PictureThreshold float32 `json:"pictureThreshold,omitempty"`
	serial           uint64
}

type View struct {
	Spec
	Size    int64    `json:"size"`
	Memory  uint64   `json:"memory"` // free bytes needed to load it on the CPU
	State   string   `json:"state"`
	InUse   bool     `json:"inUse"`
	Done    int64    `json:"done"`
	TaskID  string   `json:"taskId,omitempty"`
	Devices []string `json:"devices"`
}

// State is everything the web app shows about the models. FreeBytes is null
// while the drive with the directory cannot be read.
type State struct {
	Directory string  `json:"directory"`
	FreeBytes *uint64 `json:"freeBytes"`
	Models    []View  `json:"models"`
}

type file struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type source struct {
	Repo, Revision string
	Files          []file
}

type installation struct {
	View
	source
}

//go:embed catalog.json
var manifest []byte

func catalog() []installation {
	var sources map[string]source
	if err := json.Unmarshal(manifest, &sources); err != nil {
		panic(err)
	}
	specs := []Spec{
		{ID: "qwen3_06b_int8", Name: "Qwen3-Embedding-0.6B-int8", Kind: "text", Dimension: 1024, Threshold: 0.43},
		{ID: "qwen3_06b", Name: "Qwen3-Embedding-0.6B", Kind: "text", Dimension: 1024, Threshold: 0.43},
		{ID: "qwen3_4b_int8", Name: "Qwen3-Embedding-4B-int8", Kind: "text", Dimension: 1024, Threshold: 0.43},
		{ID: "qwen3_4b", Name: "Qwen3-Embedding-4B", Kind: "text", Dimension: 1024, Threshold: 0.43},
		{ID: "siglip2_224", Name: "SigLIP 2 Base/16-224", Kind: "image", Dimension: 768, Threshold: 0.10, PictureThreshold: 0.70},
		{ID: "siglip2_base", Name: "SigLIP 2 Base", Kind: "image", Dimension: 768, Threshold: 0.08, PictureThreshold: 0.66},
		{ID: "siglip2_large", Name: "SigLIP 2 Large", Kind: "image", Dimension: 1024, Threshold: 0.08, PictureThreshold: 0.77},
		{ID: "fgclip2_base", Name: "FG-CLIP 2 Base", Kind: "image", Dimension: 768, Threshold: 0.13, PictureThreshold: 0.50},
		{ID: "fgclip2_large", Name: "FG-CLIP 2 Large", Kind: "image", Dimension: 1024, Threshold: 0.14, PictureThreshold: 0.70},
		{ID: "fgclip2_so400m", Name: "FG-CLIP 2 So400M", Kind: "image", Dimension: 1152, Threshold: 0.13, PictureThreshold: 0.65},
	}
	var entries []installation
	for _, s := range specs {
		v := View{Spec: s, Memory: engine.MinimumMemory(s.ID), Devices: []string{"cpu", "gpu"}}
		src := sources[s.ID]
		for _, f := range src.Files {
			v.Size += f.Size
		}
		entries = append(entries, installation{v, src})
	}
	return entries
}

type Manager struct {
	dir, base string
	config    *config.Store
	queue     *tasks.Scheduler
	bus       *events.Bus
	engine    *engine.Engine
	GPU       *gpu.Manager

	// A write lease waits for in-flight inference and atomic index commits.
	// Progress updates and the start of a search never wait behind a model load.
	lease     sync.RWMutex
	db        *store.DB
	preferred map[string]string
	seq       uint64
	current   atomic.Pointer[map[string]Spec]
	mu        sync.Mutex
	entries   []installation
}

func New(dir, dll string, cfg *config.Store, queue *tasks.Scheduler, bus *events.Bus) *Manager {
	c := cfg.Snapshot()
	m := &Manager{dir: dir, config: cfg, base: strings.TrimRight(c.Sources.HuggingFace, "/"), queue: queue, bus: bus, engine: engine.New(dll, c.Parallelism(), queue), entries: catalog()}
	m.scan()
	return m
}

func (m *Manager) InitGPU(dir, base string) {
	m.GPU = gpu.New(dir, base, m.engine, m.queue, m.bus)
}

func (m *Manager) Runtime() (string, []engine.LoadedModel) {
	return m.engine.Version(), m.engine.Loaded()
}

func (m *Manager) Close() error {
	m.lease.Lock()
	defer m.lease.Unlock()
	return m.engine.Close()
}

func (m *Manager) Current(kind string) Spec {
	if m != nil {
		if current := m.current.Load(); current != nil {
			return (*current)[kind]
		}
	}
	return Spec{}
}

func (m *Manager) Snapshot() State {
	m.mu.Lock()
	s := State{Directory: m.dir, Models: make([]View, len(m.entries))}
	for i, e := range m.entries {
		s.Models[i] = e.View
		s.Models[i].InUse = m.Current(e.Kind).ID == e.ID
	}
	m.mu.Unlock()
	// A drive that has to spin up first must not hold up anything else.
	s.FreeBytes = freeSpace(s.Directory)
	return s
}

func (m *Manager) find(id string) *installation {
	for i := range m.entries {
		if m.entries[i].ID == id {
			return &m.entries[i]
		}
	}
	return nil
}

func (m *Manager) installed(kind, preferred string) Spec {
	var first Spec
	for _, e := range m.entries {
		if e.Kind != kind || e.State != "installed" {
			continue
		}
		if e.ID == preferred {
			return e.Spec
		}
		if first.ID == "" {
			first = e.Spec
		}
	}
	return first
}

// Changing the weights directory does not overwrite a library's preferences.
// Even a matching ID needs a fresh session and serial after a directory change.
func (m *Manager) activate(force bool) {
	selected := map[string]Spec{}
	for _, kind := range []string{"text", "image"} {
		if old := m.Current(kind); old.ID != "" {
			if !force && m.find(old.ID).State == "installed" {
				selected[kind] = old
				continue
			}
			m.engine.Unload(kind)
		}
		if m.db != nil {
			if s := m.installed(kind, m.preferred[kind]); s.ID != "" {
				m.seq++
				s.serial = m.seq
				selected[kind] = s
			}
		}
	}
	m.current.Store(&selected)
}

// Bind runs when opening a library, after old jobs have drained. Downloads
// stay alive and install into whichever library is active when they finish.
func (m *Manager) Bind(ctx context.Context, db *store.DB) error {
	m.lease.Lock()
	defer m.lease.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	preferred := map[string]string{}
	if db != nil {
		err := db.Write(ctx, func(tx *sql.Tx) error {
			for _, kind := range []string{"text", "image"} {
				var id string
				err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", "model."+kind).Scan(&id)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				if s := m.installed(kind, id); id == "" && s.ID != "" {
					id = s.ID
					if err := saveChoice(ctx, tx, kind, id); err != nil {
						return err
					}
				}
				preferred[kind] = id
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("load model choices: %w", err)
		}
	}
	if m.GPU != nil {
		if err := m.GPU.Bind(ctx, db); err != nil {
			return err
		}
	}
	m.db, m.preferred = db, preferred
	m.activate(true)
	return nil
}

func saveChoice(ctx context.Context, tx *sql.Tx, kind, id string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", "model."+kind, id)
	return err
}

func (m *Manager) choose(ctx context.Context, kind string, s Spec) error {
	if m.db == nil || m.Current(kind).ID == s.ID && m.preferred[kind] == s.ID {
		return nil
	}
	if err := m.db.Write(ctx, func(tx *sql.Tx) error { return saveChoice(ctx, tx, kind, s.ID) }); err != nil {
		return err
	}
	m.preferred[kind] = s.ID
	m.engine.Unload(kind)
	selected := map[string]Spec{"text": m.Current("text"), "image": m.Current("image")}
	if s.ID != "" {
		m.seq++
		s.serial = m.seq
	}
	selected[kind] = s
	m.current.Store(&selected)
	return nil
}

func (m *Manager) changed() {
	m.bus.Publish(events.Change{Topic: events.Models})
	m.bus.Publish(events.Change{Topic: events.Index})
}

func (m *Manager) Use(ctx context.Context, id string) error {
	before := m.current.Load()
	defer func() {
		if before != m.current.Load() {
			m.changed()
		}
	}()
	m.lease.Lock()
	defer m.lease.Unlock()
	if before != m.current.Load() {
		return ErrBusy
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.find(id)
	if e == nil {
		return ErrUnknown
	}
	if e.State == "downloading" || m.db == nil {
		return ErrGone
	}
	lock, err := m.lockForRead(id)
	if err != nil {
		return err
	}
	defer lock.Close()
	e.inspect(m.dir)
	if e.State != "installed" {
		m.activate(false)
		return ErrGone
	}
	return m.choose(ctx, e.Kind, e.Spec)
}

func (m *Manager) Delete(ctx context.Context, id string) error {
	defer m.changed()
	m.lease.Lock()
	defer m.lease.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.find(id)
	if e == nil {
		return ErrUnknown
	}
	lock, err := m.lockForWrite(e)
	if err != nil {
		return err
	}
	defer lock.Close()
	return m.remove(ctx, e)
}

func (m *Manager) remove(ctx context.Context, e *installation) error {
	if m.Current(e.Kind).ID == e.ID {
		if err := m.choose(ctx, e.Kind, Spec{}); err != nil {
			return err
		}
	}
	// IDs only come from the compiled catalog, never from URL path fragments.
	defer e.inspect(m.dir)
	for _, name := range []string{e.ID, e.ID + ".partial"} {
		if err := os.RemoveAll(filepath.Join(m.dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) WithCurrent(specs []Spec, write func() error) error {
	m.lease.RLock()
	defer m.lease.RUnlock()
	for _, s := range specs {
		if s.ID == "" || m.Current(s.Kind) != s {
			return ErrGone
		}
		lock, err := m.lockForRead(s.ID)
		if err != nil {
			return err
		}
		defer lock.Close()
	}
	return write()
}

func (m *Manager) native(s Spec) engine.Spec {
	return engine.Spec{ID: s.ID, Kind: s.Kind, Dimension: s.Dimension, Dir: filepath.Join(m.dir, s.ID)}
}

func (m *Manager) Encode(ctx context.Context, s Spec, in Input) (v []float32, err error) {
	err = m.WithCurrent([]Spec{s}, func() error { v, err = m.engine.Encode(ctx, m.native(s), in); return err })
	return
}

func (m *Manager) Tokens(ctx context.Context, s Spec, text string) (v []int, err error) {
	err = m.WithCurrent([]Spec{s}, func() error { v, err = m.engine.Tokens(ctx, m.native(s), text); return err })
	return
}

func (m *Manager) Decode(ctx context.Context, s Spec, ids []int) (v string, err error) {
	err = m.WithCurrent([]Spec{s}, func() error { v, err = m.engine.Decode(ctx, m.native(s), ids); return err })
	return
}
