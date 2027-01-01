package syncing

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connect"
	"postpock/internal/connector"
	"postpock/internal/events"
	"postpock/internal/filestore"
	"postpock/internal/indexing"
	"postpock/internal/library"
	"postpock/internal/settings"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

// Session supplies verified browser pages for one account during a sync job.
type Session interface {
	Context(context.Context) (context.Context, context.CancelFunc)
	Verify(context.Context) error
	RosterID(context.Context, string) (string, error)
	Read(context.Context, func(context.Context, pw.Page) error) error
}

type site struct {
	connector.Platform
	limit connector.Limiter
	open  func(context.Context) (Session, error)
}

type Service struct {
	Index     *indexing.Service
	db        *store.DB
	root      *os.Root
	lib       *library.Service
	processor *filestore.Processor
	*Platforms
	queue *tasks.Scheduler
	gate  *workspace.Gate
	bus   *events.Bus
	log   *slog.Logger
}

// Platforms is shared by all content stores for the lifetime of a primary.
// The browser session and rate-limit cooldown both belong to the account.
type Platforms struct {
	prefs *settings.Service
	sites map[string]*site
}

func NewPlatforms(prefs *settings.Service, connections *connect.Service) *Platforms {
	shared := &Platforms{prefs: prefs, sites: make(map[string]*site)}
	for _, p := range connector.All() {
		id := p.Info().ID
		shared.sites[id] = &site{Platform: p, open: func(ctx context.Context) (Session, error) { return connections.Batch(ctx, id) }}
	}
	return shared
}

// NewSinglePlatform binds a caller-owned session to one connector. The caller
// keeps the session alive until the scheduler has stopped.
func NewSinglePlatform(prefs *settings.Service, p connector.Platform, session Session) *Platforms {
	return &Platforms{prefs: prefs, sites: map[string]*site{
		p.Info().ID: {Platform: p, open: func(context.Context) (Session, error) { return session, nil }},
	}}
}

func New(db *store.DB, lib *library.Service, p *filestore.Processor, platforms *Platforms, gate *workspace.Gate, bus *events.Bus) *Service {
	return &Service{db: db, root: p.Root, lib: lib, processor: p, Platforms: platforms, queue: p.Tasks, gate: gate, bus: bus, log: p.Log}
}

type Scope struct {
	PlatformIDs   []string `json:"platformIds"`
	AuthorIDs     []string `json:"authorIds"`
	SinceLastSync bool     `json:"sinceLastSync"`
	From          *string  `json:"from"`
	To            *string  `json:"to"`
}

type Accepted struct {
	TaskIDs []string `json:"taskIds"`
}

func (s *Service) FetchLists(ctx context.Context, in Scope) (Accepted, error) {
	return Collection{s}.FetchLists(ctx, in)
}

// FetchLists reads what the chosen authors have posted, and nothing of the posts themselves.
func (c Collection) FetchLists(ctx context.Context, in Scope) (Accepted, error) {
	period, err := in.listRange(time.Local)
	if err != nil {
		return Accepted{}, err
	}
	ids := slices.Clone(in.AuthorIDs)
	if len(in.PlatformIDs) > 0 {
		list, err := c.Scope(ctx)
		if err != nil {
			return Accepted{}, err
		}
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			seen[id] = true
		}
		for _, id := range in.PlatformIDs {
			i := slices.IndexFunc(list, func(p Platform) bool { return p.ID == id })
			if i < 0 {
				return Accepted{}, library.InvalidField("platformIds")
			}
			for _, a := range list[i].Authors {
				if !seen[a.ID] {
					ids = append(ids, a.ID)
					seen[a.ID] = true
				}
			}
		}
	}
	if len(ids) == 0 {
		return Accepted{}, library.InvalidField("authorIds")
	}
	return c.submit(ctx, "post-list", ids, nil, period)
}

func (s *Service) Submit(ctx context.Context, items []Selection, update bool) (Accepted, error) {
	return Collection{s}.Submit(ctx, items, update)
}

// Submit saves listed posts that are not in the library yet. With update it
// fetches the latest version of those that are, which then wait for the reader.
func (c Collection) Submit(ctx context.Context, items []Selection, update bool) (Accepted, error) {
	if len(items) == 0 {
		return Accepted{}, library.InvalidField("items")
	}
	kind := "sync"
	if update {
		kind = "update-fetch"
	}
	ids := []string{}
	seen := map[string]map[string]bool{}
	for _, v := range items {
		if seen[v.AuthorID] == nil {
			seen[v.AuthorID] = map[string]bool{}
			ids = append(ids, v.AuthorID)
		}
		if v.AuthorID == "" || v.RemoteID == "" || seen[v.AuthorID][v.RemoteID] || v.Restore && !update {
			return Accepted{}, library.InvalidField("items")
		}
		seen[v.AuthorID][v.RemoteID] = true
	}
	return c.submit(ctx, kind, ids, items, listRange{})
}

// Remember the local post ID so a queued update cannot recreate a deleted article.
func (s *Service) prepare(ctx context.Context, kind string, ids []string, items []Selection, period listRange) ([]*run, error) {
	byID := make(map[string]author)
	groups := make(map[string]*run)
	included := make(map[string]bool)
	var jobs []*run
	// Only create a platform job for authors with work left after filtering.
	include := func(a author) *run {
		j := groups[a.platform]
		if j == nil {
			j = &run{Service: s, site: s.sites[a.platform], kind: kind, period: period, counts: tasks.Result{}}
			groups[a.platform] = j
			jobs = append(jobs, j)
		}
		if !included[a.local] {
			j.authors = append(j.authors, a)
			included[a.local] = true
		}
		return j
	}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			a, err := lookupAuthor(ctx, tx, id)
			if errors.Is(err, library.ErrNotFound) || err == nil && (s.sites[a.platform] == nil || byID[id].local != "") {
				return library.InvalidField("authorIds")
			}
			if err != nil {
				return err
			}
			byID[id] = a
			if kind == "post-list" {
				include(a)
			}
		}
		if len(items) == 0 {
			return nil
		}
		stmt, err := tx.PrepareContext(ctx, itemQuery)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, v := range items {
			a := byID[v.AuthorID]
			w := work{Selection: v}
			if err := w.read(ctx, stmt, a); err != nil {
				return err
			}
			if w.ignored {
				continue
			}
			j := include(a)
			j.items = append(j.items, w)
		}
		return nil
	})
	return jobs, err
}

// Validate the whole request before enqueueing any library or platform.
func (c Collection) submit(ctx context.Context, kind string, ids []string, items []Selection, period listRange) (Accepted, error) {
	owners, err := c.owners(ctx, ids)
	if err != nil {
		return Accepted{}, err
	}
	byID := make(map[*Service][]string)
	byItem := make(map[*Service][]Selection)
	for _, id := range ids {
		s := owners[id]
		byID[s] = append(byID[s], id)
	}
	for _, item := range items {
		s := owners[item.AuthorID]
		byItem[s] = append(byItem[s], item)
	}
	var jobs []*run
	for _, s := range c {
		if len(byID[s]) == 0 {
			continue
		}
		group, err := s.prepare(ctx, kind, byID[s], byItem[s], period)
		if err != nil {
			return Accepted{}, err
		}
		jobs = append(jobs, group...)
	}
	out := Accepted{TaskIDs: []string{}}
	for _, j := range jobs {
		job := tasks.Job{Type: kind, Platform: j.Info().ID, Unit: "posts", Total: int64(len(j.items)), Run: j.start, Remove: j.remove}
		if kind == "post-list" {
			job.Unit, job.Total = "authors", int64(len(j.authors))
		}
		for _, a := range j.authors {
			job.Authors = append(job.Authors, tasks.Author{ID: a.local, Name: a.Name})
		}
		j.total = job.Total
		id, err := j.queue.Submit(job)
		if err != nil {
			return Accepted{}, err
		}
		out.TaskIDs = append(out.TaskIDs, id)
	}
	return out, nil
}

type run struct {
	*Service
	*site
	kind    string
	period  listRange
	authors []author
	items   []work
	session Session
	task    *tasks.Task
	total   int64

	mu                      sync.Mutex
	removed                 map[string]bool
	stage                   string
	done                    int64
	listed, waiting, broken int
	resume                  time.Time
	counts                  tasks.Result
	issues                  []tasks.Issue
	saved                   []string
}

func (j *run) remove(authors, posts []string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.removed == nil {
		j.removed = map[string]bool{}
	}
	for _, id := range authors {
		j.removed[id] = true
	}
	for _, id := range posts {
		j.removed[id] = true
	}
	if j.kind == "post-list" {
		for _, a := range j.authors {
			if !j.removed[a.local] {
				return false
			}
		}
	} else {
		for _, w := range j.items {
			if !j.removed[w.AuthorID] && !j.removed[w.postID] {
				return false
			}
		}
	}
	return true
}

func (j *run) deleted(authorID, postID string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.removed[authorID] || j.removed[postID]
}

func (j *run) start(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
	j.task = t
	j.progress("connecting", 0)
	for _, key := range map[string][]string{
		"sync":         {"saved", "skipped", "failed"},
		"post-list":    {"posts", "synced", "unsynced", "updated", "unavailable", "ignored", "failed"},
		"update-fetch": {"ready", "unchanged", "hidden", "missing", "failed"},
	}[j.kind] {
		j.counts[key] = 0
	}
	ctx = connector.WithWaitReporter(ctx, j.waitingFor)
	err := j.execute(ctx)
	if len(j.saved) != 0 && ctx.Err() == nil {
		if release, gateErr := j.gate.EnterTask(ctx); gateErr == nil {
			j.index(ctx, j.saved)
			release()
		}
	}
	var resume *time.Time
	var missing int64
	if rate, ok := errors.AsType[*connector.RateLimitError](err); ok {
		resume = &rate.ResumeAt
	}
	if disk, ok := errors.AsType[*connector.DiskFullError](err); ok {
		missing = disk.Missing
	}
	t.Report(j.issues, missing, resume)
	if err != nil {
		return j.counts, tasks.Fail(reason(err), err)
	}
	return j.counts, nil
}

func (j *run) execute(ctx context.Context) error {
	b, err := j.open(ctx)
	if err != nil {
		return err
	}
	j.session = b
	ctx, stop := b.Context(ctx)
	defer stop()
	err = retry(ctx, func() error {
		if err := j.limit.Wait(ctx); err != nil {
			return err
		}
		return b.Verify(ctx)
	}, nil)
	if err != nil {
		return err
	}
	if j.kind == "post-list" {
		return j.fetchLists(ctx)
	}
	return j.process(ctx)
}

// Index what has just arrived, if the settings ask for it. The caller holds
// the library's gate. A failure does not undo what was saved.
func (s *Service) index(ctx context.Context, posts []string) {
	if s.Index == nil || len(posts) == 0 {
		return
	}
	if err := s.Index.Synced(ctx, posts); err != nil && ctx.Err() == nil {
		s.log.Warn("Submit saved articles for indexing", "error", err)
	}
}

func (j *run) progress(stage string, listed int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.stage, j.listed = stage, listed
	j.report()
}

func (j *run) waitingFor(at time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if at.IsZero() {
		j.waiting--
	} else {
		j.waiting++
		if at.After(j.resume) {
			j.resume = at
		}
	}
	j.report()
}

func (j *run) report() {
	if j.waiting > 0 {
		j.task.SyncProgress("waiting", j.done, j.total, j.listed, &j.resume)
		return
	}
	j.task.SyncProgress(j.stage, j.done, j.total, j.listed, nil)
}

func (j *run) read(ctx context.Context, read func(context.Context, pw.Page) error) error {
	return retry(ctx, func() error {
		if err := j.limit.Wait(ctx); err != nil {
			return err
		}
		return j.session.Read(ctx, read)
	}, nil)
}

func retry(ctx context.Context, attempt func() error, partial func() bool) error {
	for n := 0; ; n++ {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		err := attempt()
		if n == 2 || !(errors.Is(err, connector.ErrNetwork) || errors.Is(err, connector.ErrChecksum)) {
			return err
		}
		delay := time.Second << n
		// An interrupted transfer may be several GiB in. Allow a network outage
		// of at least 30 seconds before giving up the existing prefix.
		if partial != nil && partial() {
			delay *= 10
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(delay):
		}
	}
}
