// Package ingest owns unused uploads and durable article submissions for
// one open library. Only the final install and database commit need a gate.
package ingest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"postpock/internal/filestore"
	"postpock/internal/indexing"
	"postpock/internal/library"
	"postpock/internal/media"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

type Service struct {
	Index       *indexing.Service
	root        *os.Root
	lib         *library.Service
	processor   *filestore.Processor
	tasks       *tasks.Scheduler
	gate        *workspace.Gate
	log         *slog.Logger
	ctx         context.Context
	stop        context.CancelFunc
	ready       chan struct{}
	maintenance sync.WaitGroup
	mu          sync.Mutex
	receiving   map[*os.File]string
	available   map[string]upload
	conflicts   map[string]stagedPreview
}

type upload struct {
	file    filestore.File
	expires time.Time
}

func New(lib *library.Service, p *filestore.Processor, gate *workspace.Gate) *Service {
	ctx, stop := context.WithCancel(context.Background())
	return &Service{root: p.Root, lib: lib, processor: p, tasks: p.Tasks, gate: gate, log: p.Log, ctx: ctx, stop: stop, ready: make(chan struct{}), receiving: map[*os.File]string{}, available: map[string]upload{}}
}

// Activate releases recovered jobs once the exclusive switch is complete.
func (s *Service) Activate() { close(s.ready) }

// Close runs with the exclusive gate after the scheduler has drained.
// A slow sender must not hold the directory lock while waiting on the network.
func (s *Service) Close() {
	s.stop()
	s.maintenance.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	for f, name := range s.receiving {
		f.Close()
		s.remove(name)
		delete(s.receiving, f)
	}
}

func (s *Service) remove(name string) {
	if err := s.root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Warn("Remove upload", "error", err)
	}
}

type Uploaded struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	media.Info
	PossibleDuplicate bool `json:"possibleDuplicate"`
}

// The caller releases the request's shared gate before streaming. Both
// registration and publication check this service's lifetime again.
func (s *Service) Upload(ctx context.Context, name string, src io.Reader) (Uploaded, error) {
	file, err := filestore.New(name)
	if err != nil {
		return Uploaded{}, library.InvalidField("name")
	}
	temp := file.Temporary()
	s.mu.Lock()
	if s.ctx.Err() != nil {
		s.mu.Unlock()
		return Uploaded{}, workspace.ErrSwitching
	}
	f, err := s.root.OpenFile(temp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		s.receiving[f] = temp
	}
	s.mu.Unlock()
	if err != nil {
		return Uploaded{}, err
	}
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.receiving[f]; ok {
			f.Close()
			delete(s.receiving, f)
			s.remove(temp)
		}
	}()
	if err = file.Receive(ctx, f, src); err == nil {
		err = s.inspect(ctx, f, &file)
	}
	if s.ctx.Err() != nil {
		return Uploaded{}, workspace.ErrSwitching
	}
	if err != nil {
		return Uploaded{}, err
	}
	release, err := s.gate.Enter(ctx)
	if err != nil {
		return Uploaded{}, err
	}
	defer release()
	if s.ctx.Err() != nil {
		return Uploaded{}, workspace.ErrSwitching
	}
	duplicate, err := s.lib.Duplicate(ctx, file)
	if err != nil {
		return Uploaded{}, err
	}
	if err := f.Close(); err != nil {
		return Uploaded{}, err
	}
	id := uploadID(file)
	s.mu.Lock()
	delete(s.receiving, f)
	s.available[id] = upload{file, time.Now().Add(24 * time.Hour)}
	s.mu.Unlock()
	return Uploaded{ID: id, Name: name, Size: file.Size, Info: file.Info, PossibleDuplicate: duplicate}, nil
}

func (s *Service) inspect(ctx context.Context, src *os.File, f *filestore.File) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	return s.processor.Inspect(ctx, src, f)
}

func (s *Service) HasUpload(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, available := s.available[id]
	_, staged := s.conflicts[id]
	return available || staged
}

func (s *Service) Discard(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.available[id]
	if !ok {
		return library.ErrNotFound
	}
	if err := s.root.Remove(u.file.Temporary()); err != nil {
		return err
	}
	delete(s.available, id)
	return nil
}

func (s *Service) Expire(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, u := range s.available {
		if !now.Before(u.expires) {
			s.remove(u.file.Temporary())
			delete(s.available, id)
		}
	}
	for id, u := range s.conflicts {
		if !now.Before(u.expires) {
			delete(s.conflicts, id)
		}
	}
}

// A claim removes all referenced uploads together. Failed validation returns
// them to the editor, while a staged submission takes permanent ownership.
func (s *Service) claim(refs []*string) ([]filestore.File, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	claimed := map[string]upload{}
	files := []filestore.File{}
	for _, ref := range refs {
		if ref == nil || !strings.HasPrefix(*ref, "upload_") {
			continue
		}
		u, ok := s.available[*ref]
		if !ok || !time.Now().Before(u.expires) {
			return nil, nil, library.InvalidField("uploadId")
		}
		if _, seen := claimed[*ref]; !seen {
			files = append(files, u.file)
			claimed[*ref] = u
		}
		*ref = u.file.ID
	}
	for id := range claimed {
		delete(s.available, id)
	}
	return files, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for id, u := range claimed {
			s.available[id] = u
		}
	}, nil
}

// Author images have no indexing stage. They share the upload protocol
// and are installed together with the profile update.
func (s *Service) Author(ctx context.Context, id string, in library.AuthorInput) (library.Author, error) {
	create := id == ""
	if create {
		id = "author_" + ulid.Make().String()
	}
	refs := in.Pictures()
	files, restore, err := s.claim([]*string{in.Avatar, in.Header, in.Cover})
	if err != nil {
		return library.Author{}, err
	}
	if !create && len(files) > 0 {
		if _, err := s.lib.Author(ctx, id); err != nil {
			restore()
			return library.Author{}, err
		}
	}
	pictures := map[string]filestore.File{}
	installed := map[string]string{}
	saved := false
	defer func() {
		if saved {
			return
		}
		for _, file := range files {
			if err := media.RemoveThumbnails(s.root, file.ID); err != nil {
				s.log.Warn("Remove unused profile preview", "error", err)
			}
		}
		for dst, temp := range installed {
			if err := s.root.Rename(dst, temp); err != nil {
				s.log.Error("Roll back profile picture", "error", err)
			}
		}
		restore()
	}()
	for _, f := range files {
		found := false
		for role, ref := range refs {
			if ref != nil && *ref == f.ID {
				if found || f.Kind != "image" {
					return library.Author{}, library.InvalidField(role)
				}
				found = true
				pictures[role] = f
			}
		}
		dst, err := f.Path(id, "")
		if err != nil {
			return library.Author{}, err
		}
		if err = s.processor.Preview(ctx, f.Temporary(), f); err != nil {
			return library.Author{}, err
		}
		if err = filestore.Install(s.root, f.Temporary(), dst); err != nil {
			return library.Author{}, err
		}
		installed[dst] = f.Temporary()
	}
	a, err := s.lib.SaveAuthor(ctx, id, create, in, pictures)
	saved = err == nil || errors.Is(err, store.ErrAuthorGrant)
	return a, err
}

func (s *Service) Open(ctx context.Context, id, size string) (*os.File, string, string, error) {
	src, f, err := s.lib.OpenFile(ctx, id)
	if err != nil {
		return nil, "", "", err
	}
	if size == "" {
		return src, f.Filename(), f.MIME, nil
	}
	name, mime, err := s.processor.Media.Thumbnail(ctx, s.root, src, id, f.Info, size)
	if name == "" && err == nil {
		return src, f.Filename(), f.MIME, nil
	}
	src.Close()
	if err != nil {
		return nil, "", "", err
	}
	exists, err := s.lib.FileExists(ctx, id)
	if err != nil {
		return nil, "", "", err
	}
	if !exists {
		if err := media.RemoveThumbnails(s.root, id); err != nil {
			s.log.Warn("Remove obsolete preview", "error", err)
		}
		return nil, "", "", library.ErrNotFound
	}
	thumb, err := filestore.Open(s.root, name)
	if errors.Is(err, os.ErrNotExist) {
		err = library.ErrNotFound
	}
	return thumb, name, mime, err
}
