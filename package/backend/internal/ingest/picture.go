package ingest

import (
	"context"
	"io"
	"os"
	"strings"
	"time"

	"postpock/internal/filestore"
	"postpock/internal/library"
	"postpock/internal/media"
)

func uploadID(f filestore.File) string { return "upload_" + strings.TrimPrefix(f.ID, "file_") }

type stagedPreview struct {
	upload
	path string
}

// A late edit conflict reopens the editor. Its original tokens may still
// display the staged media, but must never claim or discard those files.
func (s *Service) keepPreviews(b *submission) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conflicts == nil {
		s.conflicts = make(map[string]stagedPreview)
	}
	for _, f := range b.Files {
		if f.Kind != "attachment" {
			s.conflicts[uploadID(f)] = stagedPreview{upload{f, time.Now().Add(24 * time.Hour)}, b.staged(f)}
		}
	}
}

func (s *Service) openPreviewSource(id string) (*os.File, filestore.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.available[id]
	path := u.file.Temporary()
	if !ok {
		staged := s.conflicts[id]
		u, path = staged.upload, staged.path
	}
	if !time.Now().Before(u.expires) || u.file.Kind == "attachment" {
		return nil, filestore.File{}, library.ErrNotFound
	}
	src, err := filestore.Open(s.root, path)
	return src, u.file, err
}

// OpenPreview keeps audio/video seekable. The caller closes a returned file.
func (s *Service) OpenPreview(ctx context.Context, id string) (io.ReadSeeker, string, string, error) {
	src, f, err := s.openPreviewSource(id)
	if err != nil {
		return nil, "", "", err
	}
	if f.Kind == "image" {
		image, mime, err := s.processor.Media.UploadImage(ctx, src, f.Info)
		if image != src || err != nil {
			src.Close()
		}
		return image, f.Filename(), mime, err
	}
	if !media.Inline(f.MIME) {
		src.Close()
		return nil, "", "", media.ErrNoPreview
	}
	return src, f.Filename(), f.MIME, nil
}

// OpenPicture borrows a query image without consuming the upload. The handle
// remains readable if the upload expires or is submitted during inference.
func (s *Service) OpenPicture(ctx context.Context, id string) (*os.File, error) {
	if strings.HasPrefix(id, "upload_") {
		s.mu.Lock()
		defer s.mu.Unlock()
		u, ok := s.available[id]
		if !ok || !time.Now().Before(u.expires) {
			return nil, library.ErrNotFound
		}
		if u.file.Kind != "image" {
			return nil, library.InvalidField("pictureId")
		}
		return filestore.Open(s.root, u.file.Temporary())
	}
	src, f, err := s.lib.OpenFile(ctx, id)
	if err != nil {
		return nil, err
	}
	if f.Kind != "image" {
		src.Close()
		return nil, library.InvalidField("pictureId")
	}
	return src, nil
}
