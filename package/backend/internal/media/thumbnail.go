package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/oklog/ulid/v2"
)

var ErrNoPreview = errors.New("no preview available")

var sizes = map[string]int{"small": 400, "medium": 800, "large": 1600}

func (s *Service) picture(ctx context.Context, f *os.File, info Info) (picture, error) {
	switch info.Kind {
	case "image":
		p, err := decodeImage(ctx, f)
		if err != nil {
			if ctx.Err() != nil {
				return picture{}, ctx.Err()
			}
			return picture{}, ErrNoPreview
		}
		return p, nil
	case "video":
		frame, err := s.frame(ctx, f, info)
		return picture{src: frame}, err
	}
	return picture{}, ErrNoPreview
}

// Prepare renders both initial sizes from a single decode or frame extraction.
func (s *Service) Prepare(ctx context.Context, root *os.Root, f *os.File, id string, info Info) error {
	if info.Kind != "image" && info.Kind != "video" {
		return nil
	}
	load := sync.OnceValues(func() (picture, error) { return s.picture(ctx, f, info) })
	for _, size := range []string{"small", "medium"} {
		if _, _, err := s.thumbnail(ctx, root, f, id, info, size, load); err != nil {
			return err
		}
	}
	return nil
}

// Thumbnail returns a path relative to root. An empty path with no error
// means the caller can serve the original open file as-is.
func (s *Service) Thumbnail(ctx context.Context, root *os.Root, f *os.File, id string, info Info, size string) (string, string, error) {
	return s.thumbnail(ctx, root, f, id, info, size, func() (picture, error) { return s.picture(ctx, f, info) })
}

type preview struct {
	path, mime string
}

// Uploads can be discarded while decoding. Only buffer the bounded result,
// never add unclaimed images to the permanent library's thumbnail cache.
func (s *Service) UploadImage(ctx context.Context, src *os.File, info Info) (io.ReadSeeker, string, error) {
	edge := sizes["large"]
	if Inline(info.MIME) && max(info.Width, info.Height) <= edge && !animated(src, info.MIME) {
		return src, info.MIME, nil
	}
	p, err := s.picture(ctx, src, info)
	if err != nil {
		return nil, "", err
	}
	img := p.resize(edge)
	var out bytes.Buffer
	mime := "image/png"
	if img.Opaque() {
		mime = "image/jpeg"
	}
	if err := encodePreview(&out, img, mime); err != nil {
		return nil, "", err
	}
	return bytes.NewReader(out.Bytes()), mime, ctx.Err()
}

func encodePreview(dst io.Writer, img image.Image, mime string) error {
	if mime == "image/png" {
		return png.Encode(dst, img)
	}
	return jpeg.Encode(dst, img, &jpeg.Options{Quality: 88})
}

func (s *Service) thumbnail(ctx context.Context, root *os.Root, f *os.File, id string, info Info, size string, load func() (picture, error)) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	edge := sizes[size]
	if edge == 0 || !filepath.IsLocal(id) || filepath.Base(id) != id || (info.Kind != "image" && info.Kind != "video") {
		return "", "", ErrNoPreview
	}
	if info.Kind == "image" && info.Width > 0 && info.Height > 0 && max(info.Width, info.Height) <= edge &&
		Inline(info.MIME) && !animated(f, info.MIME) {
		return "", info.MIME, nil
	}
	base := "cache/thumbs/" + id + "-" + size
	result, err, _ := s.previews.Do(root.Name()+"\x00"+base, func() (any, error) {
		jpg := preview{base + ".jpg", "image/jpeg"}
		png := preview{base + ".png", "image/png"}
		for _, cached := range []preview{jpg, png} {
			fi, err := root.Lstat(cached.path)
			if err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
				return cached, nil
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		p, err := load()
		if err != nil {
			return nil, err
		}
		img := p.resize(edge)
		out := jpg
		if source, ok := p.src.(interface{ Opaque() bool }); !ok || !source.Opaque() {
			out = png
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return out, out.save(root, img)
	})
	if err != nil {
		return "", "", err
	}
	out := result.(preview)
	return out.path, out.mime, ctx.Err()
}

func animated(f *os.File, mime string) bool {
	switch mime {
	case "image/gif":
		return true
	case "image/png", "image/webp":
		return metadata(f, strings.TrimPrefix(mime, "image/")).animated
	}
	return false
}

func (p preview) save(root *os.Root, img image.Image) error {
	// Never publish a partially encoded thumbnail. Startup cleans temp after
	// an interrupted write, and the next request can regenerate this size.
	name := "temp/" + ulid.Make().String() + ".thumb"
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(name)
	err = encodePreview(f, img, p.mime)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := root.MkdirAll("cache/thumbs", 0700); err != nil {
		return err
	}
	return root.Rename(name, p.path)
}

func RemoveThumbnails(root *os.Root, id string) error {
	if !filepath.IsLocal(id) || filepath.Base(id) != id {
		return os.ErrInvalid
	}
	var result error
	for size := range sizes {
		for _, ext := range []string{".jpg", ".png"} {
			if err := root.Remove("cache/thumbs/" + id + "-" + size + ext); err != nil && !errors.Is(err, os.ErrNotExist) {
				result = errors.Join(result, err)
			}
		}
	}
	return result
}
