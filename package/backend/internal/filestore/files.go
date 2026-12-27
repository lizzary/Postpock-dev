// Package filestore confines temporary and permanent media to a library root.
package filestore

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	"postpock/internal/content"
	"postpock/internal/host"
	"postpock/internal/media"
)

const Uploads = "temp/uploads"

var (
	ErrName = errors.New("invalid filename")
	fileID  = regexp.MustCompile(`^file_[0-7][0-9A-HJKMNP-TV-Z]{25}$`)
	ownerID = regexp.MustCompile(`^author_[0-7][0-9A-HJKMNP-TV-Z]{25}$`)
	postID  = regexp.MustCompile(`^post_[0-7][0-9A-HJKMNP-TV-Z]{25}$`)
)

type File struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Extension string `json:"extension"`
	Size      int64  `json:"size"`
	media.Info
	SampleHash string `json:"sampleHash"`
	CRC32      uint32 `json:"crc32"`
}

func New(name string) (File, error) {
	if !utf8.ValidString(name) || strings.TrimSpace(name) == "" || strings.ContainsAny(name, `/\:*?"<>|`) ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || len(name) > 1024 {
		return File{}, ErrName
	}
	ext := path.Ext(name)
	if ext == name {
		ext = ""
	}
	if !validExtension(strings.TrimPrefix(ext, ".")) {
		return File{}, ErrName
	}
	return File{ID: "file_" + ulid.Make().String(), Name: strings.TrimSuffix(name, ext), Extension: strings.TrimPrefix(ext, ".")}, nil
}

func (f File) Filename() string  { return withExtension(f.Name, f.Extension) }
func (f File) DiskName() string  { return withExtension(f.ID, f.Extension) }
func (f File) Temporary() string { return Uploads + "/" + f.DiskName() }

func withExtension(base, ext string) string {
	if ext == "" {
		return base
	}
	return base + "." + ext
}

func validExtension(ext string) bool {
	return len(ext) < 100 && utf8.ValidString(ext) && !strings.HasSuffix(ext, " ") && !strings.ContainsAny(ext, `/\:.*?"<>|`) && strings.IndexFunc(ext, unicode.IsControl) < 0
}

func (f File) Valid() bool {
	return fileID.MatchString(f.ID) && validExtension(f.Extension) && f.Size >= 0
}

func (f File) Path(author, post string) (string, error) {
	if !ownerID.MatchString(author) || post != "" && !postID.MatchString(post) || !f.Valid() {
		return "", host.ErrPath
	}
	if post == "" {
		post = "profile"
	}
	return "media/" + author + "/" + post + "/" + f.DiskName(), nil
}

// Open refuses hard links as well as redirection outside the root.
func Open(root *os.Root, name string) (*os.File, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = host.ErrPath
	}
	if err == nil {
		err = host.CheckSingleLink(f)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Receive computes the CRC in the same pass as the upload. Sampling only
// seeks within the file after its length is known.
func (f *File) Receive(ctx context.Context, dst *os.File, src io.Reader) error {
	h := crc32.NewIEEE()
	buf := make([]byte, 128<<10)
	for {
		n, err := src.Read(buf)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if n > 0 {
			if _, writeErr := dst.Write(buf[:n]); writeErr != nil {
				return writeErr
			}
			h.Write(buf[:n])
			f.Size += int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if err := dst.Sync(); err != nil {
		return err
	}
	f.CRC32 = h.Sum32()
	var err error
	f.SampleHash, err = content.SampleHash(dst, f.Size)
	if err != nil {
		return err
	}
	_, err = dst.Seek(0, 0)
	return err
}

// Install moves one file. A crash may leave some members of a submission
// in media and others still staged. Never replace an existing original.
func Install(root *os.Root, from, to string) error {
	if err := root.MkdirAll(path.Dir(to), 0700); err != nil {
		return err
	}
	if _, err := root.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return fs.ErrExist
		}
		return err
	}
	return root.Rename(from, to)
}

func Remove(root *os.Root, filename, id string) error {
	err := root.Remove(filename)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return errors.Join(err, media.RemoveThumbnails(root, id))
}

func orphanCandidate(name string) (string, bool) {
	parts := strings.Split(name, "/")
	if len(parts) != 4 || parts[0] != "media" || !ownerID.MatchString(parts[1]) || parts[2] != "profile" && !postID.MatchString(parts[2]) {
		return "", false
	}
	id, ext, ok := strings.Cut(parts[3], ".")
	return id, fileID.MatchString(id) && (!ok || ext != "" && validExtension(ext))
}

// Sweep checks only names produced by this service. A candidate must be
// older than the grace period and absent from both live and pending data.
func Sweep(ctx context.Context, root *os.Root, keep map[string]bool, before time.Time) error {
	var first error
	err := fs.WalkDir(root.FS(), "media", func(name string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) && first == nil {
				first = err
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		id, ok := orphanCandidate(name)
		if !ok || keep[id] || keep[path.Dir(name)] {
			return nil
		}
		stat, err := d.Info()
		if err == nil && stat.ModTime().Before(before) {
			src, openErr := Open(root, name)
			if openErr != nil {
				return nil
			}
			src.Close()
			err = Remove(root, name, id)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) && first == nil {
			first = fmt.Errorf("sweep %s: %w", name, err)
		}
		return nil
	})
	return errors.Join(err, first)
}
