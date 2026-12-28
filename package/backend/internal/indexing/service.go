// Package indexing builds and tracks semantic indexes for one library.
package indexing

import (
	"context"
	"os"
	"sync"

	"postpock/internal/events"
	"postpock/internal/models"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

type Provider interface {
	Current(kind string) models.Spec
	Encode(context.Context, models.Spec, models.Input) ([]float32, error)
	Tokens(context.Context, models.Spec, string) ([]int, error)
	Decode(context.Context, models.Spec, []int) (string, error)
	WithCurrent([]models.Spec, func() error) error
}

type Service struct {
	db     *store.DB
	root   *os.Root
	gate   *workspace.Gate
	queue  *tasks.Scheduler
	bus    *events.Bus
	models Provider
	rules  sync.Mutex

	mu     sync.Mutex
	queued map[string]*job
}

func New(db *store.DB, root *os.Root, gate *workspace.Gate, queue *tasks.Scheduler, bus *events.Bus, models Provider) *Service {
	return &Service{db: db, root: root, gate: gate, queue: queue, bus: bus, models: models, queued: make(map[string]*job)}
}

type Options struct {
	Text  bool `json:"text"`
	Image bool `json:"image"`
	Files bool `json:"files"`
}

func (s *Service) Queued(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queued[id] != nil
}
