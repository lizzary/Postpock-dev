// Package indexing builds and tracks semantic indexes for one library.
package indexing

import (
	"context"
	"os"
	"sync"
	"sync/atomic"

	"postpock/internal/events"
	"postpock/internal/media"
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
	db      *store.DB
	root    *os.Root
	gate    *workspace.Gate
	queue   *tasks.Scheduler
	bus     *events.Bus
	models  Provider
	frames  func(context.Context, *os.File, media.Info, *int64) ([]byte, []byte, error)
	rules   sync.Mutex
	looked  *look // protected by rules
	primary atomic.Pointer[Service]

	mu     sync.Mutex
	queued map[workKey]*job
}

func New(db *store.DB, root *os.Root, gate *workspace.Gate, queue *tasks.Scheduler, bus *events.Bus, models Provider) *Service {
	return &Service{db: db, root: root, gate: gate, queue: queue, bus: bus, models: models, queued: make(map[workKey]*job), frames: media.New("").VideoFrame}
}

func (s *Service) UseMedia(m *media.Service) { s.frames = m.VideoFrame }

// UseRules binds the source of user preferences. The queue, index entries
// and reminder progress always belong to the service's own library.
func (s *Service) UseRules(primary *Service) {
	if primary == s {
		primary = nil
	}
	s.primary.Store(primary)
}

func (s *Service) ruleOwner() *Service {
	if primary := s.primary.Load(); primary != nil {
		return primary
	}
	return s
}

type Options struct {
	Text  bool `json:"text"`
	Image bool `json:"image"`
	Files bool `json:"files"`
}

func (s *Service) Queued(id string) bool {
	text, image := s.queues(id)
	return text || image
}
