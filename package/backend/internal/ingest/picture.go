package ingest

import (
	"context"
	"os"
	"strings"
	"time"

	"postpock/internal/filestore"
	"postpock/internal/library"
)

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
