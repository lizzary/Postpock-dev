// Package tasks schedules in-memory background work and limits shared CPU resources.
package tasks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
	"golang.org/x/sync/semaphore"

	"postpock/internal/events"
)

const (
	Queued   = "queued"
	Active   = "active"
	Done     = "done"
	Canceled = "canceled"
	Failed   = "failed"

	historyLimit = 200
)

var (
	ErrStopped  = errors.New("task stopped for shutdown or library switch")
	ErrNotFound = errors.New("task not found")
	ErrConflict = errors.New("task is no longer cancelable")
)

type failure struct {
	code string
	data any
	error
}

// Fail exposes a stable code while keeping the underlying error in the log.
func Fail(code string, err error) error { return &failure{code, nil, err} }

// FailWith also exposes what it takes to explain the code, as the data of a
// failed request does. It must not be modified afterwards.
func FailWith(code string, data any, err error) error { return &failure{code, data, err} }

type Result map[string]int64

// Import results follow the submitted paths. No host paths are published,
// only the name of a file that failed: other devices see this task as well.
type ImportResult struct {
	PostID string `json:"postId,omitempty"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type Issue struct {
	AuthorID string `json:"authorId"`
	RemoteID string `json:"remoteId,omitempty"`
	Reason   string `json:"reason"`
}

type Author struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Run takes ownership of the work when a lane opens. If canceled while
// queued, OnCancel runs instead. ErrStopped distinguishes an interrupted
// operation from a user cancellation, which may require different cleanup.
type Job struct {
	DatabaseIDs                                       []string // Additional libraries needed by a joint export.
	OwnerID                                           string   // Optional credential ID, never exposed to web clients.
	ExportMode                                        string
	Type, Platform, AuthorID, Author, Subject, PostID string
	Authors                                           []Author
	Unit                                              string
	Total                                             int64
	Run                                               func(context.Context, *Task) (Result, error)
	OnCancel                                          func(cause error)
	// Remove drops deleted targets. Returning true cancels an empty job.
	Remove func(authors, posts []string) bool
}

type View struct {
	DatabaseID   string         `json:"databaseId,omitempty"`
	DatabaseIDs  []string       `json:"databaseIds,omitempty"`
	OwnerID      string         `json:"-"`
	ExportMode   string         `json:"exportMode,omitempty"`
	ID           string         `json:"id"`
	Type         string         `json:"type"`
	State        string         `json:"state"`
	Stage        string         `json:"stage"`
	Platform     string         `json:"platform,omitempty"`
	AuthorID     string         `json:"authorId,omitempty"`
	Author       string         `json:"author,omitempty"`
	Authors      []Author       `json:"authors,omitempty"`
	PostID       string         `json:"postId,omitempty"`
	Subject      string         `json:"subject,omitempty"`
	Path         string         `json:"path,omitempty"`
	Done         int64          `json:"done"`
	Total        int64          `json:"total"`
	Unit         string         `json:"unit"`
	Queue        int            `json:"queue"`
	Cancelable   bool           `json:"cancelable"`
	Started      *time.Time     `json:"started"`
	Finished     *time.Time     `json:"finished"`
	Result       Result         `json:"result"`
	Issues       []Issue        `json:"issues,omitempty"`
	Imports      []ImportResult `json:"imports,omitempty"`
	ResumeAt     *time.Time     `json:"resumeAt,omitempty"`
	MissingBytes int64          `json:"missingBytes,omitempty"`
	Listed       int            `json:"listed,omitempty"`
	Error        string         `json:"error,omitempty"`
	Message      string         `json:"message,omitempty"`
	Data         any            `json:"data,omitempty"`
}

type Scheduler struct {
	*schedulerState
	databaseID string
	stopped    bool // protected by the shared lock
}

type laneKey struct {
	databaseID string
	name       string
}

type schedulerState struct {
	bus               *events.Bus
	log               *slog.Logger
	compute, document *semaphore.Weighted

	mu      sync.Mutex
	closed  bool
	running map[laneKey]int
	live    []*Task      // submission order, including queued work
	history []completion // completion order, without workers or open files
}

// A completed export retains a factory for independent, resumable readers.
// Dropping the history entry releases the plan without affecting open readers.
type completion struct {
	View
	download func(context.Context) io.ReadSeekCloser
}

type Task struct {
	s         *Scheduler
	view      View
	job       Job
	lane      laneKey
	ctx       context.Context
	cancel    context.CancelCauseFunc
	skipIndex context.CancelFunc
	finished  chan struct{}
	download  func(context.Context) io.ReadSeekCloser
}

func New(parallelism int, bus *events.Bus, log *slog.Logger) *Scheduler {
	s := &Scheduler{schedulerState: &schedulerState{
		bus: bus, log: log, running: make(map[laneKey]int),
		compute:  semaphore.NewWeighted(int64(parallelism)),
		document: semaphore.NewWeighted(1),
	}}
	bus.OnChange(s.dropDeleted)
	return s
}

// ForDatabase scopes cancellation and history to a content library. Platform
// lanes and compute limits are shared across the process.
func (s *Scheduler) ForDatabase(id string) *Scheduler {
	return &Scheduler{schedulerState: s.schedulerState, databaseID: id}
}

func (s *Scheduler) includes(v *View) bool {
	return s.databaseID == "" || s.databaseID == v.DatabaseID || slices.Contains(v.DatabaseIDs, s.databaseID)
}

func (s *Scheduler) dropDeleted(c events.Change) {
	if !c.Deleted {
		return
	}
	s.mu.Lock()
	live := slices.Clone(s.live)
	s.mu.Unlock()
	for _, t := range live {
		if t.view.DatabaseID == c.DatabaseID && t.job.Remove != nil && t.job.Remove(c.AuthorIDs, c.PostIDs) {
			_ = s.Cancel(t.view.ID)
		}
	}
}

func acquire(ctx context.Context, sem *semaphore.Weighted) (func(), error) {
	if err := sem.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	return func() { sem.Release(1) }, nil
}

func (s *Scheduler) Compute(ctx context.Context) (func(), error) {
	return acquire(ctx, s.compute)
}

func (s *Scheduler) Document(ctx context.Context) (func(), error) {
	return acquire(ctx, s.document)
}

func (j Job) usesConnection() bool {
	return j.Type == "sync" || j.Type == "status-check" || j.Type == "update-check"
}

func lane(j Job) (string, int, error) {
	switch j.Type {
	case "ingest", "export":
		return j.Type, 2, nil
	case "import":
		return "ingest", 2, nil
	case "model-download":
		return "download", 2, nil
	case "index":
		return "index", 1, nil
	case "gpu-check", "gpu-install", "gpu-remove":
		return "gpu", 1, nil
	case "snapshot-create", "snapshot-load", "snapshot-export", "snapshot-import":
		return "snapshot", 1, nil
	case "status-check", "update-check", "sync":
		if j.Platform == "" {
			return "", 0, errors.New("platform required for platform task")
		}
		if j.Type == "sync" {
			return "sync:" + j.Platform, 1, nil
		}
		return "check:" + j.Platform, 1, nil
	default:
		return "", 0, fmt.Errorf("unsupported task type %q", j.Type)
	}
}

func (s *Scheduler) Submit(j Job) (string, error) {
	name, limit, err := lane(j)
	if err != nil {
		return "", err
	}
	key := laneKey{s.databaseID, name}
	// All libraries now use one platform account. Keep its concurrency
	// limits independent of how many storage directories are mounted.
	if j.usesConnection() {
		key.databaseID = ""
	}
	s.mu.Lock()
	if s.closed || s.stopped {
		s.mu.Unlock()
		return "", ErrStopped
	}
	id := "task_" + ulid.Make().String()
	ctx, cancel := context.WithCancelCause(context.Background())
	t := &Task{
		s: s, job: j, lane: key, ctx: ctx, cancel: cancel, finished: make(chan struct{}),
		view: View{ID: id, DatabaseID: s.databaseID, DatabaseIDs: slices.Clone(j.DatabaseIDs),
			OwnerID: j.OwnerID, ExportMode: j.ExportMode, Type: j.Type, State: Queued, Cancelable: true,
			Platform: j.Platform, AuthorID: j.AuthorID, Author: j.Author, Subject: j.Subject, PostID: j.PostID,
			Authors: slices.Clone(j.Authors), Unit: j.Unit, Total: j.Total},
	}
	s.live = append(s.live, t)
	if s.running[key] < limit {
		t.start()
	}
	s.mu.Unlock()
	s.changed(false)
	return id, nil
}

// Reserve a place under the scheduler lock before starting the goroutine.
// Queued tasks consume neither a goroutine nor a compute slot.
func (t *Task) start() {
	t.s.running[t.lane]++
	now := time.Now()
	t.view.State, t.view.Started, t.view.Stage = Active, &now, "preparing"
	go t.execute()
}

func (s *Scheduler) changed(progress bool) {
	s.bus.Publish(events.Change{Topic: events.Tasks, DatabaseID: s.databaseID, Progress: progress})
}

func (t *Task) execute() {
	var result Result
	var err error
	defer func() {
		// A worker panic must free its lane. The panic value may be private.
		if recover() != nil {
			err = fmt.Errorf("panic handling task: %s", debug.Stack())
		}
		t.finish(result, err)
	}()
	if t.view.State == Queued {
		if t.job.OnCancel != nil {
			t.job.OnCancel(context.Cause(t.ctx))
		}
		return
	}
	t.s.log.Info("Task started", "taskId", t.view.ID, "type", t.job.Type)
	result, err = t.job.Run(t.ctx, t)
}

func (t *Task) Progress(stage string, done, total int64) {
	t.SyncProgress(stage, done, total, 0, nil)
}

func (t *Task) ReportImport(item ImportResult) {
	t.s.mu.Lock()
	t.view.Imports = append(t.view.Imports, item)
	t.view.Done = int64(len(t.view.Imports))
	t.s.mu.Unlock()
	t.s.changed(true)
}

func (t *Task) SyncProgress(stage string, done, total int64, listed int, resume *time.Time) {
	s := t.s
	s.mu.Lock()
	// Durable operations can still report progress past the cancellation point.
	if t.ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	progress := t.view.Stage == stage
	t.view.Stage, t.view.Done, t.view.Total = stage, done, total
	t.view.Listed, t.view.ResumeAt = listed, copyTime(resume)
	s.mu.Unlock()
	s.changed(progress)
}

// Keep per-item reasons alongside the counters, even when the whole batch fails.
func (t *Task) Report(issues []Issue, missingBytes int64, resume *time.Time) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	t.view.Issues, t.view.MissingBytes, t.view.ResumeAt = slices.Clone(issues), missingBytes, copyTime(resume)
}

// IndexContext changes the meaning of a user cancellation only for an
// upload whose originals are already prepared. Shutdown still cancels the
// parent, leaving its durable submission for recovery.
func (t *Task) IndexContext() context.Context {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	ctx, cancel := context.WithCancel(t.ctx)
	t.skipIndex = cancel
	return ctx
}

// Commit is the point of no return. Cancellation and entry into the
// non-interruptible section compete under the same lock.
func (t *Task) Commit() error {
	s := t.s
	s.mu.Lock()
	if !t.view.Cancelable {
		s.mu.Unlock()
		if err := context.Cause(t.ctx); err != nil {
			return err
		}
		return ErrConflict
	}
	t.view.Stage, t.view.Cancelable = "committing", false
	s.mu.Unlock()
	s.changed(false)
	return nil
}

// SetPath reports the final, collision-free name of a local archive.
func (t *Task) SetPath(path string) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	t.view.Path = path
}

// SetDownload is called by the worker before returning a successful result.
func (t *Task) SetDownload(open func(context.Context) io.ReadSeekCloser) {
	t.download = open
}

func (s *Scheduler) Download(ctx context.Context, id string) (io.ReadSeekCloser, error) {
	s.mu.Lock()
	for _, c := range s.history {
		if c.ID == id && s.includes(&c.View) && c.download != nil {
			s.mu.Unlock()
			return c.download(ctx), nil
		}
	}
	defer s.mu.Unlock()
	for _, t := range s.live {
		if t.view.ID == id && s.includes(&t.view) && t.view.Type == "export" {
			return nil, ErrConflict
		}
	}
	return nil, ErrNotFound
}

func (t *Task) finish(result Result, err error) {
	s := t.s
	s.mu.Lock()
	v := &t.view
	v.Result = maps.Clone(result)
	now := time.Now()
	v.Finished, v.Cancelable = &now, false
	i := slices.Index(s.live, t)
	s.live = slices.Delete(s.live, i, i+1)
	if v.State == Active {
		s.running[t.lane]--
		for _, next := range s.live {
			if next.lane == t.lane && next.view.State == Queued && next.view.Cancelable {
				next.start()
				break
			}
		}
		if s.running[t.lane] == 0 {
			delete(s.running, t.lane)
		}
	}
	switch {
	case t.ctx.Err() != nil:
		v.State = Canceled
	case err != nil:
		v.State, v.Error = Failed, "internal"
		if t.lane.name == "snapshot" {
			v.Message = err.Error()
		}
		var f *failure
		if errors.As(err, &f) {
			v.Error, v.Data = f.code, f.data
		}
	default:
		v.State = Done
	}
	t.cancel(nil)
	if len(s.history) == historyLimit {
		s.history = slices.Delete(s.history, 0, 1)
	}
	c := completion{View: *v}
	if v.State == Done {
		c.download = t.download
	}
	s.history = append(s.history, c)
	s.mu.Unlock()

	if v.State == Failed {
		s.log.Error("Task failed", "taskId", v.ID, "type", v.Type, "code", v.Error, "error", err)
	} else {
		s.log.Info("Task finished", "taskId", v.ID, "type", v.Type, "state", v.State)
	}
	s.changed(false)
	close(t.finished)
}
