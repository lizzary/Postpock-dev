package filestore

import (
	"context"
	"errors"
	"hash/crc32"
	"io"
	"log/slog"
	"os"

	"postpock/internal/content"
	"postpock/internal/doctext"
	"postpock/internal/media"
	"postpock/internal/tasks"
)

// Processor shares resource limits and media handling between uploaded and
// downloaded files. The caller decides when to install the prepared original.
type Processor struct {
	Root  *os.Root
	Media *media.Service
	Tasks *tasks.Scheduler
	Log   *slog.Logger
}

type Document struct {
	Text    string
	Reason  string
	Indexed string
}

func (p *Processor) Inspect(ctx context.Context, src *os.File, f *File) error {
	release, err := p.Tasks.Compute(ctx)
	if err != nil {
		return err
	}
	defer release()
	f.Info, err = p.Media.Inspect(ctx, src, f.Filename())
	return err
}

// A resumed download can have a prefix from a previous request. Compute the
// checksum from the completed file, without copying it to another staging area.
func (p *Processor) InspectDownload(ctx context.Context, path string, f *File) error {
	src, err := Open(p.Root, path)
	if err != nil {
		return err
	}
	defer src.Close()
	h := crc32.NewIEEE()
	buf := make([]byte, 128<<10)
	f.Size = 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := src.Read(buf)
		h.Write(buf[:n])
		f.Size += int64(n)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	f.CRC32 = h.Sum32()
	f.SampleHash, err = content.SampleHash(src, f.Size)
	if err != nil {
		return err
	}
	if _, err = src.Seek(0, 0); err != nil {
		return err
	}
	return p.Inspect(ctx, src, f)
}

// Preview runs with a compute slot already held. Profile uploads acquire
// that slot before entering the shared workspace gate.
func (p *Processor) Preview(ctx context.Context, name string, f File) error {
	return p.preview(ctx, name, f, false)
}

func (p *Processor) preview(ctx context.Context, name string, f File, strict bool) error {
	src, err := Open(p.Root, name)
	if err != nil {
		return err
	}
	defer src.Close()
	if err = p.Media.Prepare(ctx, p.Root, src, f.ID, f.Info); err != nil && !errors.Is(err, media.ErrNoPreview) && ctx.Err() == nil {
		if strict {
			return err
		}
		p.Log.Warn("Prepare preview", "fileId", f.ID, "error", err)
	}
	return ctx.Err()
}

func (p *Processor) Prepare(ctx context.Context, path string, f File) (*Document, error) {
	return p.prepare(ctx, path, f, false)
}

func (p *Processor) PrepareImport(ctx context.Context, path string, f File) (*Document, error) {
	return p.prepare(ctx, path, f, true)
}

func (p *Processor) prepare(ctx context.Context, path string, f File, strict bool) (*Document, error) {
	if f.Kind == "image" || f.Kind == "video" {
		release, err := p.Tasks.Compute(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
		return nil, p.preview(ctx, path, f, strict)
	}
	if f.Kind != "attachment" || !doctext.Supported(f.Filename()) {
		return nil, nil
	}
	release, err := p.Tasks.Document(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	src, err := Open(p.Root, path)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	text, reason := doctext.Extract(ctx, src, f.Filename())
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Document{Text: text, Reason: reason, Indexed: content.Normalize(text)}, nil
}
