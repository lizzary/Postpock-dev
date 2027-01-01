// Package engine owns model sessions and their tokenizers. A model is
// opened on first use and all native calls finish before its files can be removed.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"sync"
	"time"

	"postpock/internal/host"
	"postpock/internal/tasks"
)

var (
	ErrMemory  = errors.New("insufficient memory for model")
	ErrRuntime = errors.New("ONNX Runtime unavailable")
	ErrGPU     = errors.New("GPU unavailable")
)

type Spec struct {
	ID, Kind, Dir string
	Dimension     int
}

type Input struct {
	Text    string
	Image   io.Reader
	Query   bool
	Loading func()
}

type LoadedModel struct {
	ID, Kind, Device string
	LastUsed         time.Time
}

type Engine struct {
	dll     string
	threads int
	queue   *tasks.Scheduler
	idle    time.Duration

	// Each physical device admits one inference at a time. Changing devices
	// waits for current users without blocking reads of the status snapshot.
	mode        sync.RWMutex
	gpu         map[string]GPUDevice
	cpu, second priorityQueue
	slots       map[string]*model
	closed      bool

	status  sync.Mutex
	loaded  map[string]LoadedModel
	version string
}

type model struct {
	Spec
	tokens       *tokenizer
	text, vision *graph
	worker       *worker
	lastUsed     time.Time
	timer        *time.Timer
}

func New(dll string, parallelism int, queue *tasks.Scheduler) *Engine {
	e := &Engine{
		dll: dll, threads: max(1, parallelism/2), queue: queue,
		slots: make(map[string]*model), loaded: make(map[string]LoadedModel),
		idle: 5 * time.Minute,
	}
	// Report the runtime version before first use. Model sessions remain
	// lazy. If the DLL cannot be loaded, load retries and reports the cause.
	if info, err := os.Stat(dll); err == nil && info.Mode().IsRegular() {
		e.version, _ = acquireRuntime(dll)
	}
	return e
}

func (e *Engine) Version() string {
	e.status.Lock()
	defer e.status.Unlock()
	if e.gpu != nil {
		return e.gpu["text"].Version
	}
	return e.version
}

// SetGPU stops every previous session before returning. A nil map selects
// CPU. An empty map means GPU was requested but the device is unavailable.
func (e *Engine) SetGPU(devices map[string]GPUDevice) {
	e.status.Lock()
	unchanged := (e.gpu == nil) == (devices == nil) && maps.Equal(e.gpu, devices)
	e.status.Unlock()
	if unchanged {
		return
	}
	e.mode.Lock()
	defer e.mode.Unlock()
	for kind := range e.slots {
		e.unload(kind)
	}
	e.status.Lock()
	e.gpu = maps.Clone(devices)
	e.status.Unlock()
}

func (e *Engine) turn(kind string) *priorityQueue {
	if kind == "image" && e.gpu["text"].UUID != e.gpu["image"].UUID {
		return &e.second
	}
	return &e.cpu
}

func (e *Engine) Loaded() []LoadedModel {
	e.status.Lock()
	defer e.status.Unlock()
	var out []LoadedModel
	for _, kind := range []string{"text", "image"} {
		if v, ok := e.loaded[kind]; ok {
			out = append(out, v)
		}
	}
	return out
}

func (e *Engine) Encode(ctx context.Context, spec Spec, in Input) ([]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var imageInput feed
	if in.Image != nil {
		var err error
		imageInput, err = e.imageFeed(ctx, spec, in.Image)
		if err != nil {
			return nil, err
		}
	}
	// A concurrent request can already be loading the same model. Report
	// that wait before admission to the device queue.
	if in.Loading != nil {
		e.status.Lock()
		warm := e.loaded[spec.Kind].ID == spec.ID
		e.status.Unlock()
		if !warm {
			in.Loading()
			in.Loading = nil
		}
	}
	var result []float32
	err := e.with(ctx, spec, in.Query, func(m *model) error {
		if m.text == nil && m.worker == nil {
			if in.Loading != nil {
				in.Loading()
			}
			if err := e.load(ctx, m); err != nil {
				return err
			}
		}
		var err error
		switch m.Kind {
		case "text":
			vectors, runErr := m.qwen(ctx, []Input{in}, m.Dimension)
			if runErr != nil {
				return runErr
			}
			result = vectors[0]
		case "image":
			result, err = m.imageEmbedding(ctx, in.Text, imageInput)
		}
		return err
	})
	return result, err
}

// Tokens and Decode do not need a native session. Counts exclude the query
// instruction, end marker and padding so they can be used for chunk boundaries.
func (e *Engine) Tokens(ctx context.Context, spec Spec, text string) ([]int, error) {
	var ids []int
	err := e.with(ctx, spec, false, func(m *model) error {
		ids = m.tokens.Encode(collapse(text))
		return nil
	})
	return ids, err
}

func (e *Engine) Decode(ctx context.Context, spec Spec, ids []int) (string, error) {
	var text string
	err := e.with(ctx, spec, false, func(m *model) error {
		text = m.tokens.Decode(ids)
		return nil
	})
	return text, err
}

func (e *Engine) with(ctx context.Context, spec Spec, query bool, use func(*model) error) error {
	e.mode.RLock()
	defer e.mode.RUnlock()
	turn := e.turn(spec.Kind)
	if err := turn.enter(ctx, query); err != nil {
		return err
	}
	defer turn.release()
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.closed {
		return ErrRuntime
	}
	e.status.Lock()
	m := e.slots[spec.Kind]
	e.status.Unlock()
	if m == nil || m.Spec != spec {
		e.unload(spec.Kind)
		tokens, err := openTokenizer(spec)
		if err != nil {
			return fmt.Errorf("%w: open %s tokenizer: %w", ErrRuntime, spec.ID, err)
		}
		m = &model{Spec: spec, tokens: tokens}
		e.status.Lock()
		e.slots[spec.Kind] = m
		e.status.Unlock()
		m.timer = time.AfterFunc(e.idle, func() { e.expire(spec.Kind) })
	}
	defer func() {
		m.lastUsed = time.Now()
		m.timer.Reset(e.idle)
		e.status.Lock()
		defer e.status.Unlock()
		if m.text != nil || m.worker != nil {
			device := "CPU"
			if m.worker != nil {
				device = e.gpu[spec.Kind].Name
			}
			e.loaded[spec.Kind] = LoadedModel{ID: spec.ID, Kind: spec.Kind, Device: device, LastUsed: m.lastUsed}
		} else {
			delete(e.loaded, spec.Kind)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	return use(m)
}

// Includes transient weights during CPU graph conversion, allocator workspace,
// and a reserve for the application. FP16 exports expand to FP32 on CPU.
var minimumMiB = map[string]uint64{
	"qwen3_06b_int8": 1536, "qwen3_06b": 3584,
	"qwen3_4b_int8": 8192, "qwen3_4b": 22016,
	"siglip2_224": 2560, "siglip2_base": 3584, "siglip2_large": 7680,
	"fgclip2_base": 3584, "fgclip2_large": 7680, "fgclip2_so400m": 9728,
}

// MinimumMemory is how many bytes must be free to load a model on the CPU.
func MinimumMemory(id string) uint64 { return minimumMiB[id] << 20 }

func (e *Engine) load(ctx context.Context, m *model) error {
	if e.gpu != nil {
		device, ok := e.gpu[m.Kind]
		if !ok {
			return fmt.Errorf("%w: selected device or runtime missing", ErrGPU)
		}
		var err error
		m.worker, err = launch(ctx, device, m.Spec)
		return err
	}
	available, err := host.AvailableMemory()
	if err != nil {
		return err
	}
	if need := minimumMiB[m.ID]; available>>20 < need {
		return fmt.Errorf("%w: %s needs %d MiB, %d MiB available", ErrMemory, m.ID, need, available>>20)
	}
	if e.Version() == "" {
		version, err := acquireRuntime(e.dll)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrRuntime, err)
		}
		e.status.Lock()
		e.version = version
		e.status.Unlock()
	}
	if err := m.open(ctx, e.threads, false); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: load %s: %w", ErrRuntime, m.ID, err)
	}
	return nil
}

func (e *Engine) expire(kind string) {
	e.mode.RLock()
	defer e.mode.RUnlock()
	turn := e.turn(kind)
	_ = turn.enter(context.Background(), false)
	defer turn.release()
	// A timer callback may have been waiting behind actual inference.
	e.status.Lock()
	m := e.slots[kind]
	e.status.Unlock()
	if m != nil && time.Since(m.lastUsed) >= e.idle {
		e.unload(kind)
	}
}

func (e *Engine) Unload(kind string) {
	e.mode.RLock()
	defer e.mode.RUnlock()
	turn := e.turn(kind)
	_ = turn.enter(context.Background(), true)
	defer turn.release()
	e.unload(kind)
}

func (e *Engine) unload(kind string) {
	e.status.Lock()
	m := e.slots[kind]
	delete(e.slots, kind)
	delete(e.loaded, kind)
	e.status.Unlock()
	if m == nil {
		return
	}
	m.timer.Stop()
	m.close()
}

func (e *Engine) Close() error {
	e.mode.Lock()
	defer e.mode.Unlock()
	e.closed = true
	for kind := range e.slots {
		e.unload(kind)
	}
	e.status.Lock()
	defer e.status.Unlock()
	e.gpu = nil
	if e.version == "" {
		return nil
	}
	e.version = ""
	return releaseRuntime()
}
