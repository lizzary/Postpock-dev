package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"postpock/internal/events"
	"postpock/internal/host"
	"postpock/internal/tasks"
)

const marker = "installed.json"

type receipt struct {
	Revision string           `json:"revision"`
	Modified map[string]int64 `json:"modified"`
}

// Models can be moved to another drive by hand, which may round their times.
// FAT keeps them to two seconds.
const timeTolerance = 2 * time.Second

// Do not rehash all weights during startup. The installation record is published
// only after full verification. Missing or changed files require repair.
func (e *installation) inspect(dir string) {
	e.State, e.Done, e.TaskID = "missing", 0, ""
	dest := filepath.Join(dir, e.ID)
	if _, err := os.Stat(dest); err == nil {
		e.State = "incomplete"
		var r receipt
		b, err := os.ReadFile(filepath.Join(dest, marker))
		if err != nil || json.Unmarshal(b, &r) != nil || r.Revision != e.Revision {
			return
		}
		for _, f := range e.Files {
			info, err := os.Stat(filepath.Join(dest, f.Path))
			if err != nil || !info.Mode().IsRegular() || info.Size() != f.Size || info.ModTime().Sub(time.Unix(0, r.Modified[f.Path])).Abs() > timeTolerance {
				return
			}
		}
		e.State, e.Done = "installed", e.Size
	} else if _, err := os.Stat(dest + ".partial"); err == nil {
		e.State = "incomplete"
		for _, f := range e.Files {
			e.Done += localSize(filepath.Join(dest+".partial", f.Path), f.Size)
		}
	}
}

func localSize(path string, maxSize int64) int64 {
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() <= maxSize {
		return info.Size()
	}
	return 0
}

type Accepted struct {
	TaskID string `json:"taskId"`
}

func (m *Manager) Download(ctx context.Context, id string, reset bool) (Accepted, error) {
	defer m.changed()
	m.lease.Lock()
	defer m.lease.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.find(id)
	if e == nil {
		return Accepted{}, ErrUnknown
	}
	lock, err := m.lockForWrite(e)
	if err != nil {
		return Accepted{}, err
	}
	// Another instance may have finished between our last scan and this lock.
	state := e.State
	e.inspect(m.dir)
	if state != e.State {
		m.activate(false)
	}
	if e.State == "installed" && !reset {
		lock.Close()
		return Accepted{}, ErrBusy
	}
	if reset {
		if err := m.remove(ctx, e); err != nil {
			lock.Close()
			return Accepted{}, err
		}
	}
	e.State = "downloading"
	var taskID string
	finish := func() {
		m.mu.Lock()
		if e.TaskID == taskID {
			e.inspect(m.dir)
			lock.Close()
		}
		m.mu.Unlock()
		m.changed()
	}
	taskID, err = m.queue.Submit(tasks.Job{
		Type: "model-download", Subject: e.Name, Unit: "bytes", Total: e.Size,
		OnCancel: func(error) { finish() },
		Run: func(ctx context.Context, t *tasks.Task) (tasks.Result, error) {
			defer finish()
			if err := m.install(ctx, e, t, lock); err != nil {
				if host.DiskFull(err) {
					return nil, tasks.Fail("diskFull", err)
				}
				return nil, err
			}
			return tasks.Result{"bytes": e.Size}, nil
		},
	})
	if err != nil {
		e.inspect(m.dir)
		lock.Close()
		return Accepted{}, err
	}
	e.TaskID = taskID
	return Accepted{taskID}, nil
}

func (m *Manager) install(ctx context.Context, e *installation, t *tasks.Task, lock io.Closer) error {
	dest := filepath.Join(m.dir, e.ID)
	partial := dest + ".partial"
	if err := os.MkdirAll(partial, 0700); err != nil {
		return err
	}
	var existing int64
	for _, f := range e.Files {
		existing += localSize(filepath.Join(partial, f.Path), f.Size)
	}
	free, err := host.FreeSpace(partial)
	if err != nil {
		return err
	}
	if need := e.Size - existing; uint64(need) > free {
		t.Report(nil, need-int64(free), nil)
		return tasks.Fail("diskFull", fmt.Errorf("model requires %d more bytes", need-int64(free)))
	}
	record := receipt{e.Revision, make(map[string]int64)}
	var done int64
	for _, f := range e.Files {
		path := filepath.Join(partial, f.Path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		url := m.base + "/" + e.Repo + "/resolve/" + e.Revision + "/" + f.Path
		var last time.Time
		progress := func(n int64) {
			if n != f.Size && time.Since(last) < 200*time.Millisecond {
				return
			}
			last = time.Now()
			m.mu.Lock()
			e.Done = done + n
			m.mu.Unlock()
			t.Progress("downloading", done+n, e.Size)
			m.bus.Publish(events.Change{Topic: events.Models, Progress: true})
		}
		if err := fetch(ctx, url, path, f.Size, progress); err != nil {
			return err
		}
		done += f.Size
		t.Progress("verifying", done, e.Size)
		if err := verify(ctx, path, f); err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		record.Modified[f.Path] = info.ModTime().UnixNano()
	}
	b, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := host.ReplaceFile(filepath.Join(partial, marker), b); err != nil {
		return err
	}
	// The destination may have changed during a long download.
	if err := e.checkFiles(m.dir); err != nil {
		return err
	}
	if err := t.Commit(); err != nil {
		return err
	}
	m.lease.Lock()
	defer m.lease.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := os.Rename(partial, dest); err != nil {
		return err
	}
	// Bind may run as soon as the lease is released. Make the installation
	// visible to that library even if the task has yet to leave the queue.
	e.State, e.Done, e.TaskID = "installed", e.Size, ""
	defer lock.Close()
	if m.Current(e.Kind).ID == "" {
		return m.choose(ctx, e.Kind, e.Spec)
	}
	return nil
}

func fetch(ctx context.Context, address, path string, size int64, progress func(int64)) error {
	offset := localSize(path, size)
	progress(offset)
	if offset == size {
		return nil
	}
	// Allow slow downloads of large models but terminate stalled requests.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	const idle = 90 * time.Second
	timer := time.AfterFunc(idle, cancel)
	defer timer.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		// CDN redirect URLs may contain signatures. Only log the cause.
		if u, ok := errors.AsType[*url.Error](err); ok {
			err = u.Err
		}
		return tasks.Fail("network", fmt.Errorf("download %s: %w", filepath.Base(path), err))
	}
	defer res.Body.Close()
	flags := os.O_WRONLY | os.O_CREATE
	switch res.StatusCode {
	case http.StatusOK:
		// A mirror may ignore Range. Its response replaces the partial file.
		offset = 0
	case http.StatusPartialContent:
		if res.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, size-1, size) {
			return tasks.Fail("network", errors.New("unexpected model byte range"))
		}
		flags |= os.O_APPEND
	default:
		return tasks.Fail("network", fmt.Errorf("download %s: HTTP %d", filepath.Base(path), res.StatusCode))
	}
	out, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return err
	}
	// A hard link in a shared partial directory must not overwrite another file.
	if err := host.CheckSingleLink(out); err != nil {
		return errors.Join(err, out.Close())
	}
	if offset == 0 {
		if err := out.Truncate(0); err != nil {
			return errors.Join(err, out.Close())
		}
	}
	err = copyResponse(ctx, out, res.Body, offset, size, func(n int64) {
		timer.Reset(idle)
		progress(n)
	})
	return errors.Join(err, out.Close())
}

func copyResponse(ctx context.Context, out *os.File, body io.Reader, offset, size int64, progress func(int64)) error {
	buf := make([]byte, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			return tasks.Fail("network", err)
		}
		n, err := body.Read(buf)
		if n > 0 {
			if offset+int64(n) > size {
				return tasks.Fail("checksum", errors.New("model file exceeds expected size"))
			}
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			offset += int64(n)
			progress(offset)
		}
		if err == io.EOF && offset == size {
			return nil
		}
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return tasks.Fail("network", err)
		}
	}
}

func verify(ctx context.Context, path string, f file) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	hash := sha256.New()
	var total int64
	for ctx.Err() == nil {
		n, err := io.CopyN(hash, in, 4<<20)
		total += n
		if err == io.EOF {
			break
		}
		if err != nil {
			in.Close()
			return err
		}
	}
	if err := in.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if total != f.Size || hex.EncodeToString(hash.Sum(nil)) != f.SHA256 {
		// Completed but invalid bytes are not a usable resume point.
		return tasks.Fail("checksum", errors.Join(fmt.Errorf("bad SHA-256 for %s", f.Path), os.Remove(path)))
	}
	return nil
}
