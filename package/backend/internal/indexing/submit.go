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
	TaskID      string `json:"taskId,omitempty"`
	Accepted    int    `json:"accepted"`
	Skipped     int    `json:"skipped"`
	Unavailable int    `json:"unavailable"`
}

func (s *Service) Submit(ctx context.Context, in Request) (Accepted, error) {
	return s.submit(ctx, in, false)
}

func (s *Service) Automatic(ctx context.Context, in Request) (Accepted, error) {
	return s.submit(ctx, in, true)
}

// All selected targets are reserved before publishing the task. The reservation
// is transient: interruption never leaves a queued marker in the database.
type target struct {
	id, post, author, kind string
}

type job struct {
	*Service
	selection
	items []target
	force bool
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

func (s *Service) submit(ctx context.Context, in Request, auto bool) (Accepted, error) {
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
	c := s.current()
	rows, err := s.read(ctx, c, fileDetails, where, args...)
	if err != nil {
		return out, err
	}
	j := &job{Service: s, selection: c, force: in.Reindex}
	var images []target
	var owners []tasks.Author
	seen := map[string]bool{}
	add := func(a article, id, kind string, e Entry) {
		switch {
		case e.Status == queued || !in.Reindex && e.Status == indexed || auto && e.Status == failed:
			out.Skipped++
		case c.spec(kind).ID == "":
			out.Unavailable++
		default:
			work := target{id, a.ID, a.AuthorID, kind}
			if kind == "image" {
				images = append(images, work)
			} else {
				j.items = append(j.items, work)
			}
			if !seen[a.AuthorID] {
				seen[a.AuthorID] = true
				owners = append(owners, tasks.Author{ID: a.AuthorID, Name: a.Author})
			}
		}
	}
	for _, a := range rows {
		selected := in.All || posts[a.ID]
		delete(posts, a.ID)
		text := selected
		for _, f := range a.files {
			explicit := files[f.ID]
			delete(files, f.ID)
			if excluded[f.ID] || !explicit && !(selected && enabled(in.Files)) {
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
					out.Unavailable++
				}
			}
		}
		if text && enabled(in.Text) {
			add(a, a.ID, "text", a.Text)
		}
	}
	out.Unavailable += len(posts) + len(files)
	j.items = append(j.items, images...)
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
	out.Accepted = len(j.items)
	if out.Accepted == 0 {
		return out, nil
	}
	out.TaskID, err = s.queue.Submit(tasks.Job{Type: "index", Unit: "items", Total: int64(out.Accepted), Authors: owners,
		Run: j.run, Remove: j.remove, OnCancel: func(error) { j.release() }})
	if err != nil {
		j.release()
		return Accepted{}, err
	}
	s.bus.Publish(events.Change{Topic: events.Index})
	return out, nil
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
