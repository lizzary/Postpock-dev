package zipstream

import (
	"errors"
	"io"
	"io/fs"
	"sort"
	"sync"
)

// Reader opens originals lazily and keeps at most one open at a time.
// Each request gets its own cursor. A multipart response may be closed
// while net/http is still copying its last part on another goroutine.
type Reader struct {
	a         *Archive
	open      func(string) (io.ReadSeekCloser, error)
	mu        sync.Mutex
	pos       int64
	buf       record
	file      io.ReadSeekCloser
	remaining int64
	err       error
}

func (a *Archive) Reader(open func(string) (io.ReadSeekCloser, error)) *Reader {
	return &Reader{a: a, open: open}
}

func (r *Reader) closeFile() error {
	if r.file == nil {
		return nil
	}
	err := r.file.Close()
	r.file = nil
	return err
}

func (r *Reader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.open = nil
	return errors.Join(r.err, r.closeFile())
}

func (r *Reader) Seek(off int64, whence int) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		off += r.pos
	case io.SeekEnd:
		off += r.a.Size()
	default:
		return r.pos, fs.ErrInvalid
	}
	if off < 0 {
		return r.pos, fs.ErrInvalid
	}
	if err := r.closeFile(); err != nil {
		return r.pos, err
	}
	r.pos = off
	return off, nil
}

func (r *Reader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.open == nil {
		return 0, fs.ErrClosed
	}
	if r.err != nil {
		return 0, r.err
	}
	if r.pos >= r.a.Size() {
		return 0, io.EOF
	}
	n, err := r.read(p)
	r.pos += int64(n)
	r.err = err
	return n, err
}

func (r *Reader) read(p []byte) (int, error) {
	if r.file != nil {
		return r.payload(p)
	}
	a, pos := r.a, r.pos
	if pos >= a.end {
		return copy(p, a.trailer[pos-a.end:]), nil
	}
	if pos >= a.directory {
		pos -= a.directory
		i := sort.Search(len(a.offsets), func(i int) bool { return a.offsets[i].central > pos }) - 1
		r.buf = a.header(r.buf[:0], i, true)
		return copy(p, r.buf[pos-a.offsets[i].central:]), nil
	}
	i := sort.Search(len(a.offsets), func(i int) bool { return a.offsets[i].local > pos }) - 1
	e := a.entries[i]
	r.buf = a.header(r.buf[:0], i, false)
	rel := pos - a.offsets[i].local
	start := rel - int64(len(r.buf))
	if start < 0 && (e.Size > 0 || e.Data != nil || e.IsDir()) {
		return copy(p, r.buf[rel:]), nil
	}
	if e.Data != nil {
		return copy(p, e.Data[start:]), nil
	}
	f, err := r.open(e.FileID)
	if err != nil {
		return 0, err
	}
	if e.Size == 0 {
		// Even an empty original must still exist.
		return copy(p, r.buf[rel:]), f.Close()
	}
	r.file, r.remaining = f, e.Size-start
	if start != 0 {
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return 0, err
		}
	}
	return r.payload(p)
}

func (r *Reader) payload(p []byte) (int, error) {
	n, err := r.file.Read(p[:min(int64(len(p)), r.remaining)])
	r.remaining -= int64(n)
	if err == io.EOF {
		if r.remaining != 0 {
			return n, io.ErrUnexpectedEOF
		}
		err = nil
	}
	if r.remaining == 0 {
		err = errors.Join(err, r.closeFile())
	}
	return n, err
}
