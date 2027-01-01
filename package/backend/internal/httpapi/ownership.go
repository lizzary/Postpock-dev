package httpapi

import (
	"context"
	"strings"

	"postpock/internal/ingest"
	"postpock/internal/library"
	"postpock/internal/workspace"
)

// Members are immutable, primary first, and only valid under the request lease.
// A selected database restricts content operations without changing whose
// program-wide preferences or permissions apply.
func (s Services) All() []Services {
	if len(s.Members) > 0 && !s.Selected {
		return s.Members
	}
	s.Members = nil
	return []Services{s}
}

func (s Services) Primary() Services {
	if len(s.Members) > 0 {
		return s.Members[0]
	}
	return s
}

func (s Services) ByID(id string) (Services, error) {
	for _, d := range s.All() {
		if d.ID == id {
			return d, nil
		}
	}
	return Services{}, workspace.ErrOffline
}

func (s Services) Owner(ctx context.Context, kind, id string) (Services, error) {
	owners, err := s.Libraries().Owners(ctx, kind, []string{id})
	if err != nil {
		return Services{}, err
	}
	return s.All()[owners[id]], nil
}

func (s Services) uploadOwner(id string) (Services, error) {
	for _, d := range s.All() {
		if d.Files.HasUpload(id) {
			return d, nil
		}
	}
	return Services{}, library.ErrNotFound
}

func (o *operation) selectDatabase(pattern string, in any) error {
	selected := o.q.Get("databaseId")
	group := o.Members
	if selected != "" {
		target, err := o.ByID(selected)
		if err != nil {
			return err
		}
		o.Services = target
		o.Members = group
		o.Selected = true
	}
	if len(o.All()) < 2 {
		return nil
	}
	var kind string
	id := o.id
	switch {
	case strings.Contains(pattern, "/authors/{id}"):
		kind = "author"
	case strings.Contains(pattern, "/platforms/{id}"):
		kind = "platform"
	case strings.Contains(pattern, "/posts/{id}"), strings.Contains(pattern, "/updates/{id}"):
		kind = "post"
	case strings.Contains(pattern, "/files/{id}"):
		kind = "file"
	case strings.Contains(pattern, "/snapshots/{id}") && id != "working":
		kind = "snapshot"
	case strings.Contains(pattern, "/uploads/{id}"):
		kind = "upload"
	default:
		req, ok := in.(ingest.ImportRequest)
		if !ok {
			return nil
		}
		kind, id = "author", req.AuthorID
	}
	if id == "" {
		return nil
	}
	var target Services
	var err error
	if kind == "upload" {
		target, err = o.uploadOwner(id)
	} else {
		target, err = o.Owner(o, kind, id)
	}
	if err != nil {
		return err
	}
	o.Services = target
	o.Members = group
	return nil
}
