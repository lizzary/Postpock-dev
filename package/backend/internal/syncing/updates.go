package syncing

import (
	"context"
	"errors"
	"maps"

	"postpock/internal/connector"
	"postpock/internal/filestore"
	"postpock/internal/library"
)

// propose downloads everything the new version of a saved post needs, and lets
// it wait for the reader. Applying it later needs neither the platform nor
// the network, and can only bring what the reader has looked at.
func (j *run) propose(ctx context.Context, item article, d connector.Draft, hash string) (string, error) {
	stage := staging{job: j}
	defer stage.cleanup()
	ids, err := stage.resolve(ctx, item, d.Files)
	if err != nil {
		return "", err
	}
	u := library.Update{PostID: item.postID, Added: stage.added, Documents: map[string]*filestore.Document{}}
	u.Post, u.Source = item.content(d, hash, ids)
	maps.Copy(u.Documents, stage.docs)
	replaces := ""
	if w := stage.waiting; w != nil {
		replaces = w.ID
		for _, f := range w.Added {
			if _, used := u.Source.Files[f.ID]; used {
				u.Added = append(u.Added, f)
				u.Documents[f.ID] = w.Documents[f.ID]
			}
		}
	}
	release, err := j.gate.EnterTask(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	if j.deleted(item.AuthorID, item.postID) {
		return "", library.ErrNotFound
	}
	if err = stage.install(item.AuthorID, item.postID); err != nil {
		return "", err
	}
	ready, err := j.lib.StageUpdate(ctx, &u, replaces)
	if err != nil {
		return "", err
	}
	stage.committed = true
	if !ready {
		return "unchanged", nil
	}
	return "ready", nil
}

func (j *run) confirm(ctx context.Context, item article, d connector.Draft) error {
	release, err := j.gate.EnterTask(ctx)
	if err != nil {
		return err
	}
	defer release()
	return j.lib.UpToDate(ctx, item.postID, d.Post)
}

type PendingUpdate struct {
	DatabaseID string `json:"databaseId"`
	library.PendingUpdate
}

// Updates lists what has been fetched and waits for the reader.
func (c Collection) Updates(ctx context.Context) ([]PendingUpdate, error) {
	out := []PendingUpdate{}
	for _, s := range c {
		list, err := s.lib.Updates(ctx)
		if err != nil {
			return nil, err
		}
		for _, u := range list {
			out = append(out, PendingUpdate{s.db.ID, u})
		}
	}
	return out, nil
}

// Applied says what became of the updates a reader has confirmed.
type Applied struct {
	Applied   []string `json:"applied"`
	Conflicts []string `json:"conflicts"` // posts that are not as the reader saw them any more
}

// A selection names every post once.
func checkRefs(refs []library.UpdateRef) error {
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if ref.PostID == "" || ref.ID == "" || seen[ref.PostID] {
			return library.InvalidField("items")
		}
		seen[ref.PostID] = true
	}
	if len(refs) == 0 || len(refs) > 200 {
		return library.InvalidField("items")
	}
	return nil
}

// withUpdate finds the library an update waits in. That it is in none of them
// is nothing unusual: a post can be deleted while the reader compares it.
func (c Collection) withUpdate(run func(*library.Service) error) (*Service, error) {
	for _, s := range c {
		if err := run(s.lib); !errors.Is(err, library.ErrNotFound) {
			return s, err
		}
	}
	return nil, library.ErrNotFound
}

// Apply puts confirmed updates into effect, each in a transaction of its own.
func (c Collection) Apply(ctx context.Context, refs []library.UpdateRef) (Applied, error) {
	out := Applied{Applied: []string{}, Conflicts: []string{}}
	if err := checkRefs(refs); err != nil {
		return out, err
	}
	saved := map[*Service][]string{}
	var failed error
	for _, ref := range refs {
		s, err := c.withUpdate(func(lib *library.Service) error { return lib.ApplyUpdate(ctx, ref) })
		if errors.Is(err, library.ErrConflict) || errors.Is(err, library.ErrNotFound) {
			out.Conflicts = append(out.Conflicts, ref.PostID)
			continue
		}
		if err != nil {
			failed = err
			break
		}
		out.Applied = append(out.Applied, ref.PostID)
		saved[s] = append(saved[s], ref.PostID)
	}
	for s, posts := range saved {
		s.index(ctx, posts)
	}
	return out, failed
}

// Discard keeps the posts as they are.
func (c Collection) Discard(ctx context.Context, refs []library.UpdateRef) error {
	if err := checkRefs(refs); err != nil {
		return err
	}
	for _, ref := range refs {
		_, err := c.withUpdate(func(lib *library.Service) error { return lib.DiscardUpdate(ctx, ref) })
		if err != nil && !errors.Is(err, library.ErrNotFound) {
			return err
		}
	}
	return nil
}
