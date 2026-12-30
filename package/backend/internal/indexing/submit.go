package indexing

import (
	"context"
	"encoding/json"
	"slices"

	"postpock/internal/events"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

type Request struct {
	All            bool     `json:"all"`
	PostIDs        []string `json:"postIds"`
	FileIDs        []string `json:"fileIds"`
	ExcludeFileIDs []string `json:"excludeFileIds"`
	Text           *bool    `json:"text"`
	Image          *bool    `json:"image"`
	Files          *bool    `json:"files"`
	Reindex        bool     `json:"reindex"`
}

type Accepted struct {
	TaskID      string   `json:"taskId,omitempty"`
	TaskIDs     []string `json:"taskIds,omitempty"`
	Accepted    int      `json:"accepted"`
	Skipped     int      `json:"skipped"`
	Unavailable int      `json:"unavailable"`
}

func (s *Service) Submit(ctx context.Context, in Request) (Accepted, error) {
	return Collection{s}.Submit(ctx, in)
}

func (s *Service) Automatic(ctx context.Context, in Request) (Accepted, error) {
	return Collection{s}.submit(ctx, in, true)
}

func (c Collection) Submit(ctx context.Context, in Request) (Accepted, error) {
	return c.submit(ctx, in, false)
}

// All selected targets are reserved before publishing the task. The reservation
// is transient: interruption never leaves a queued marker in the database.
type target struct {
	id, post, author, kind string
}

type job struct {
	*Service
	selection
	items  []target
	owners []tasks.Author
	force  bool
}

func enabled(b *bool) bool { return b == nil || *b }

func idSet(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || out[id] {
			return nil
		}
		out[id] = true
	}
	return out
}

type batch struct {
	in                     Request
	auto                   bool
	posts, files, excluded map[string]bool
	result                 Accepted
}

// An explicit ID starts out unaccounted for. Its first match claims it,
// and a second match would make the write ambiguous.
func (b *batch) claim(ids map[string]bool, id string) (bool, error) {
	pending, requested := ids[id]
	if !requested {
		return false, nil
	}
	if !pending {
		return false, library.ErrConflict
	}
	ids[id] = false
	b.result.Unavailable--
	return true, nil
}

// Resolve explicit IDs in batches before starting any worker. A missing
// target counts once for the entire request. An ambiguous target requires
// the caller to select its database.
func (c Collection) submit(ctx context.Context, in Request, auto bool) (Accepted, error) {
	var out Accepted
	posts, files, excluded := idSet(in.PostIDs), idSet(in.FileIDs), idSet(in.ExcludeFileIDs)
	if posts == nil || files == nil || excluded == nil || in.All == (len(posts)+len(files) > 0) {
		return out, library.InvalidField("selection")
	}
	for id := range files {
		if excluded[id] {
			return out, library.InvalidField("excludeFileIds")
		}
	}
	if !enabled(in.Text) && !enabled(in.Image) {
		return out, library.InvalidField("text")
	}
	var where string
	var args []any
	if !in.All {
		where = `WHERE p.pk IN (SELECT pk FROM posts WHERE id IN (SELECT value FROM json_each(?))
         UNION SELECT post_id FROM files WHERE id IN (SELECT value FROM json_each(?)))`
		for _, ids := range [][]string{in.PostIDs, in.FileIDs} {
			data, err := json.Marshal(ids)
			if err != nil {
				return out, err
			}
			args = append(args, string(data))
		}
	}
	var jobs []*job
	b := batch{in: in, auto: auto, posts: posts, files: files, excluded: excluded}
	b.result.Unavailable = len(posts) + len(files)
	for _, s := range c {
		j := &job{Service: s, selection: s.current(), force: in.Reindex}
		rows, err := s.read(ctx, j.selection, fileDetails, where, args...)
		if err != nil {
			return Accepted{}, err
		}
		if err := b.plan(j, rows); err != nil {
			return Accepted{}, err
		}
		if len(j.items) > 0 {
			jobs = append(jobs, j)
		}
	}
	out = b.result
	for _, j := range jobs {
		id, err := j.enqueue(&out)
		if err != nil {
			return out, err
		}
		if id != "" {
			if out.TaskID == "" {
				out.TaskID = id
			}
			if len(c) > 1 {
				out.TaskIDs = append(out.TaskIDs, id)
			}
		}
	}
	return out, nil
}

func (b *batch) plan(j *job, rows []article) error {
	in := b.in
	var images []target
	seen := map[string]bool{}
	add := func(a article, id, kind string, e Entry) {
		switch {
		case e.Status == queued || !in.Reindex && e.Status == indexed || b.auto && e.Status == failed:
			b.result.Skipped++
		case j.spec(kind).ID == "":
			b.result.Unavailable++
		default:
			work := target{id, a.ID, a.AuthorID, kind}
			if kind == "image" {
				images = append(images, work)
			} else {
				j.items = append(j.items, work)
			}
			if !seen[a.AuthorID] {
				seen[a.AuthorID] = true
				j.owners = append(j.owners, tasks.Author{ID: a.AuthorID, Name: a.Author})
			}
		}
	}
	for _, a := range rows {
		requested, err := b.claim(b.posts, a.ID)
		if err != nil {
			return err
		}
		selected := in.All || requested
		text := selected
		for _, f := range a.files {
			explicit, err := b.claim(b.files, f.ID)
			if err != nil {
				return err
			}
			if b.excluded[f.ID] || !explicit && !(selected && enabled(in.Files)) {
				continue
			}
			if explicit && f.Noted {
				text = true
			}
			switch f.Index {
			case "image":
				if enabled(in.Image) {
					add(a, f.ID, f.Index, f.Entry)
				}
			case "text":
				if enabled(in.Text) {
					add(a, f.ID, f.Index, f.Entry)
				}
			default:
				if explicit && !f.Noted {
					b.result.Unavailable++
				}
			}
		}
		if text && enabled(in.Text) {
			add(a, a.ID, "text", a.Text)
		}
	}
	j.items = append(j.items, images...)
	return nil
}

func (j *job) enqueue(out *Accepted) (string, error) {
	s := j.Service
	s.mu.Lock()
	j.items = slices.DeleteFunc(j.items, func(t target) bool {
		if s.queued[t.id] != nil {
			out.Skipped++
			return true
		}
		s.queued[t.id] = j
		return false
	})
	s.mu.Unlock()
	if len(j.items) == 0 {
		return "", nil
	}
	id, err := s.queue.Submit(tasks.Job{Type: "index", Unit: "items", Total: int64(len(j.items)), Authors: j.owners,
		Run: j.run, Remove: j.remove, OnCancel: func(error) { j.release() }})
	if err != nil {
		j.release()
		return "", err
	}
	out.Accepted += len(j.items)
	s.bus.Publish(events.Change{Topic: events.Index})
	return id, nil
}

func (j *job) remove(authors, posts []string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	empty := true
	for _, t := range j.items {
		if j.queued[t.id] != j {
			continue
		}
		if slices.Contains(posts, t.post) || slices.Contains(authors, t.author) {
			delete(j.queued, t.id)
		} else {
			empty = false
		}
	}
	return empty
}

func (j *job) release() {
	j.mu.Lock()
	for _, t := range j.items {
		if j.queued[t.id] == j {
			delete(j.queued, t.id)
		}
	}
	j.mu.Unlock()
	j.bus.Publish(events.Change{Topic: events.Index})
}

func (j *job) owns(id string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.queued[id] == j
}
