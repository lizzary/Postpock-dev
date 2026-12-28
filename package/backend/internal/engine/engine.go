// Package engine owns CPU model sessions and their tokenizers. A model is
// opened on first use and all native calls finish before its files can be removed.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"postpock/internal/host"
	"postpock/internal/tasks"
)

var (
	ErrMemory  = errors.New("insufficient memory for model")
	ErrRuntime = errors.New("ONNX Runtime unavailable")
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

	// Native resources and tokenizer state are only touched by the caller
	// that currently owns the CPU turn. Status reads never wait for that turn.
	cpu    priorityQueue
	slots  map[string]*model
	closed bool

	status  sync.Mutex
	loaded  map[string]LoadedModel
	version string
}

type model struct {
	Spec
	tokens       *tokenizer
	text, vision *graph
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
	return e.version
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
	var pixels []float32
	if in.Image != nil {
		var err error
		pixels, err = e.pixels(ctx, spec, in.Image)
		if err != nil {
			return nil, err
		}
	}
	// A concurrent request can already be loading the same model. Report
	// that wait before admission to the CPU queue.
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
		if m.text == nil {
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
			result, err = m.siglip(ctx, in.Text, pixels)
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
	if err := e.cpu.enter(ctx, query); err != nil {
		return err
	}
	defer e.cpu.release()
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.closed {
		return ErrRuntime
	}
	m := e.slots[spec.Kind]
	if m == nil || m.Spec != spec {
		e.unload(spec.Kind)
		tokens, err := openTokenizer(spec)
		if err != nil {
			return fmt.Errorf("%w: open %s tokenizer: %w", ErrRuntime, spec.ID, err)
		}
		m = &model{Spec: spec, tokens: tokens}
		e.slots[spec.Kind] = m
		m.timer = time.AfterFunc(e.idle, func() { e.expire(spec.Kind) })
	}
	defer func() {
		m.lastUsed = time.Now()
		m.timer.Reset(e.idle)
		if m.text != nil {
			e.status.Lock()
			e.loaded[spec.Kind] = LoadedModel{ID: spec.ID, Kind: spec.Kind, Device: "CPU", LastUsed: m.lastUsed}
			e.status.Unlock()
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
}

func (e *Engine) load(ctx context.Context, m *model) error {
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
	if err := m.open(ctx, e.threads); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: load %s: %w", ErrRuntime, m.ID, err)
	}
	return nil
}

func (e *Engine) expire(kind string) {
	_ = e.cpu.enter(context.Background(), false)
	defer e.cpu.release()
	// A timer callback may have been waiting behind actual inference.
	if m := e.slots[kind]; m != nil && time.Since(m.lastUsed) >= e.idle {
		e.unload(kind)
	}
}

func (e *Engine) Unload(kind string) {
	_ = e.cpu.enter(context.Background(), true)
	defer e.cpu.release()
	e.unload(kind)
}

func (e *Engine) unload(kind string) {
	m := e.slots[kind]
	if m == nil {
		return
	}
	m.timer.Stop()
	m.close()
	delete(e.slots, kind)
	e.status.Lock()
	delete(e.loaded, kind)
	e.status.Unlock()
}

func (e *Engine) Close() error {
	_ = e.cpu.enter(context.Background(), true)
	defer e.cpu.release()
	e.closed = true
	for kind := range e.slots {
		e.unload(kind)
	}
	e.status.Lock()
	defer e.status.Unlock()
	if e.version == "" {
		return nil
	}
	e.version = ""
	return releaseRuntime()
}
