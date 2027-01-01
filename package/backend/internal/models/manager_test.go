package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"postpock/internal/config"
	"postpock/internal/events"
	"postpock/internal/store"
	"postpock/internal/tasks"
)

func TestPinnedFilesAndTables(t *testing.T) {
	all := catalog()
	var count int
	var bytes int64
	for _, e := range all {
		tables := store.TextVectorTables[:]
		if e.Kind == "image" {
			tables = store.ImageVectorTables[:]
		}
		if !slices.Contains(tables, "vec_"+e.ID) || len(e.Revision) != 40 || len(e.Files) == 0 || e.Memory < 1<<30 {
			t.Fatal(e.ID)
		}
		names := map[string]bool{}
		for _, f := range e.Files {
			if _, err := hex.DecodeString(f.SHA256); err != nil || len(f.SHA256) != 64 || !filepath.IsLocal(f.Path) || names[f.Path] || f.Size <= 0 {
				t.Fatal(e.ID, f)
			}
			names[f.Path] = true
			bytes += f.Size
			count++
		}
	}
	if len(all) != 10 || count != 181 || bytes != 30180604838 {
		t.Fatal(len(all), count, bytes)
	}
}

const sample = "a test file with a stable hash"

func testManager(t *testing.T, dir, base string) *Manager {
	t.Helper()
	bus := new(events.Bus)
	queue := tasks.New(2, bus, slog.New(slog.DiscardHandler))
	cfg, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(c *config.Config) error {
		c.Models.Directory, c.Sources.HuggingFace = dir, base
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	m := New(dir, "", cfg, queue, bus)
	m.entries = m.entries[:2]
	for i := range m.entries {
		e := &m.entries[i]
		e.Size = int64(len(sample))
		e.Files = []file{{Path: "onnx/test.bin", Size: e.Size, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(sample)))}}
		e.inspect(dir)
	}
	t.Cleanup(func() {
		if err := errors.Join(queue.Shutdown(context.Background()), m.Close()); err != nil {
			t.Error(err)
		}
	})
	return m
}

func wait(t *testing.T, m *Manager, id, state string) tasks.View {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		for _, v := range m.queue.List() {
			if v.ID == id && v.Finished != nil {
				if v.State != state {
					t.Fatalf("expected %s, got %+v", state, v)
				}
				return v
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("task timed out: %v", m.queue.List())
	return tasks.View{}
}

func TestInterruptedDownloadAndSelection(t *testing.T) {
	var hits atomic.Int32
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/resolve/") || !strings.HasSuffix(r.URL.Path, "/onnx/test.bin") {
			t.Error(r.URL.Path)
		}
		switch hits.Add(1) {
		case 1:
			w.Header().Set("Content-Length", fmt.Sprint(len(sample)))
			fmt.Fprint(w, sample[:6])
			w.(http.Flusher).Flush()
			close(started)
			<-r.Context().Done()
			return
		case 2:
			if got := r.Header.Get("Range"); got != "bytes=6-" {
				t.Error("resume range", got)
			}
		default:
			if r.Header.Get("Range") != "" {
				t.Error("unexpected partial request")
			}
		}
		http.ServeContent(w, r, "test.bin", time.Time{}, strings.NewReader(sample))
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	db, err := store.Open(t.Context(), filepath.Join(dir, "test.db"), 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := t.Context()
	first := testManager(t, dir, server.URL)
	id, other := first.entries[0].ID, first.entries[1].ID
	a, err := first.Download(ctx, id, false)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("download did not start")
	}
	if _, err := first.Download(ctx, id, true); !errors.Is(err, Downloading) {
		t.Fatal(err)
	}
	if err := first.SetDirectory(ctx, t.TempDir()); !errors.Is(err, Downloading) || first.Directory() != dir || first.config.Snapshot().Models.Directory != dir {
		t.Fatal("switched away from an active download", err)
	}
	peer := testManager(t, dir, server.URL)
	if _, err := peer.Download(ctx, id, true); !errors.Is(err, InUse) {
		t.Fatal("another instance reset an active download", err)
	}
	if err := peer.Delete(ctx, id); !errors.Is(err, InUse) {
		t.Fatal("another instance deleted an active download", err)
	}
	path := filepath.Join(dir, id+".partial", "onnx", "test.bin")
	for until := time.Now().Add(3 * time.Second); localSize(path, 100) != 6; {
		if time.Now().After(until) {
			t.Fatal("missing partial file")
		}
		time.Sleep(time.Millisecond)
	}
	if err := first.queue.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	wait(t, first, a.TaskID, tasks.Canceled)
	m := testManager(t, dir, server.URL)
	if err := m.Bind(ctx, db); err != nil {
		t.Fatal(err)
	}
	if v := m.Snapshot().Models[0]; v.Done != 6 || v.State != "incomplete" || v.InUse {
		t.Fatal(v)
	}
	install := func(id string, reset bool) {
		a, err := m.Download(ctx, id, reset)
		if err != nil {
			t.Fatal(err)
		}
		wait(t, m, a.TaskID, tasks.Done)
	}
	install(id, false)
	before := m.Current("text")
	install(other, false)
	if before.ID != id || m.Current("text") != before {
		t.Fatal(m.Snapshot())
	}
	if err := m.Use(ctx, other); err != nil {
		t.Fatal(err)
	}
	if err := m.Bind(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Bind(ctx, db); err != nil || m.Current("text").ID != other {
		t.Fatal(err, m.Snapshot())
	}
	if err := m.Use(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := m.WithCurrent([]Spec{before}, func() error { t.Fatal("stale write executed"); return nil }); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	install(id, true)
	if hits.Load() != 4 || m.Current("text").ID != id {
		t.Fatal(hits.Load(), m.Snapshot())
	}
	if err := m.Delete(ctx, id); err != nil || m.Current("text").ID != "" || m.Snapshot().Models[0].State != "missing" {
		t.Fatal(err, m.Snapshot())
	}
	path = filepath.Join(dir, other, "onnx", "test.bin")
	if err := os.WriteFile(path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if v := testManager(t, dir, server.URL).Snapshot().Models[1]; v.State != "incomplete" {
		t.Fatal(v)
	}
}

func TestSharedModelDirectory(t *testing.T) {
	ctx := t.Context()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, sample)
	}))
	t.Cleanup(server.Close)
	open := func(dir string) *Manager {
		t.Helper()
		db, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"), 2)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		m := testManager(t, dir, server.URL)
		if err := m.Bind(ctx, db); err != nil {
			t.Fatal(err)
		}
		return m
	}
	install := func(m *Manager, id string) {
		t.Helper()
		a, err := m.Download(ctx, id, false)
		if err != nil {
			t.Fatal(err)
		}
		wait(t, m, a.TaskID, tasks.Done)
	}
	shared, private := t.TempDir(), t.TempDir()
	a, b := open(shared), open(private)
	id, other := a.entries[0].ID, a.entries[1].ID
	install(a, id)
	install(b, id)
	if a.Installed(shared) != 1 || a.Installed(filepath.Dir(shared)) != 0 || a.Installed(filepath.Join(shared, id)) != 0 {
		t.Fatal("installed models counted in the wrong folder")
	}
	old := b.Current("text")
	if err := b.SetDirectory(ctx, shared); err != nil {
		t.Fatal(err)
	}
	current := b.Current("text")
	if current.ID != id || b.native(current).Dir != filepath.Join(shared, id) || !b.Snapshot().Models[0].InUse {
		t.Fatal(b.Snapshot())
	}
	if err := b.WithCurrent([]Spec{old}, func() error { t.Fatal("stale write"); return nil }); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	if err := a.WithCurrent([]Spec{a.Current("text")}, func() error {
		if err := b.WithCurrent([]Spec{current}, func() error { return nil }); err != nil {
			t.Fatal("concurrent read", err)
		}
		if err := b.Delete(ctx, id); !errors.Is(err, InUse) {
			t.Fatal("deleted during another instance's inference", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	install(a, other)
	b.Refresh()
	if b.Snapshot().Models[1].State != "installed" || b.Current("text") != current {
		t.Fatal("peer install interrupted the selected model", b.Snapshot())
	}
	if err := b.Use(ctx, other); err != nil || a.Current("text").ID != id {
		t.Fatal("choices must remain independent", err)
	}
	if err := b.SetDirectory(ctx, private); err != nil || b.Current("text").ID != id {
		t.Fatal("fallback", err, b.Snapshot())
	}
	if err := b.SetDirectory(ctx, shared); err != nil || b.Current("text").ID != other {
		t.Fatal("preferred choice lost", err, b.Snapshot())
	}
	if err := a.Delete(ctx, other); err != nil {
		t.Fatal(err)
	}
	if err := b.Use(ctx, other); !errors.Is(err, ErrGone) {
		t.Fatal("selected a deleted model", err)
	}
	b.Refresh()
	if b.Current("text").ID != id || b.Snapshot().Models[1].State != "missing" {
		t.Fatal("stale selection after external removal", b.Snapshot())
	}
	if err := a.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	b.Refresh()
	if b.Current("text").ID != "" {
		t.Fatal(b.Snapshot())
	}
	install(a, id)
	if _, err := b.Download(ctx, id, false); !errors.Is(err, ErrBusy) {
		t.Fatal("overwrote a peer's installation", err)
	}
	b.Refresh()
	if b.Current("text").ID != id {
		t.Fatal("missed peer installation", b.Snapshot())
	}
}

// Models moved by hand stay usable, even on a drive with coarser times.
func TestMovedModels(t *testing.T) {
	ctx := t.Context()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, sample)
	}))
	t.Cleanup(server.Close)
	from, to := t.TempDir(), t.TempDir()
	m := testManager(t, from, server.URL)
	id := m.entries[0].ID
	a, err := m.Download(ctx, id, false)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, m, a.TaskID, tasks.Done)
	if err := os.Rename(filepath.Join(from, id), filepath.Join(to, id)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(to, id, "onnx", "test.bin")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		shift time.Duration
		state string
		count int
	}{{1900 * time.Millisecond, "installed", 1}, {time.Minute, "incomplete", 0}} {
		moved := info.ModTime().Add(tc.shift)
		if err := os.Chtimes(file, moved, moved); err != nil {
			t.Fatal(err)
		}
		if n := m.Installed(to); n != tc.count {
			t.Fatal("before switching", tc.state, n)
		}
		if err := m.SetDirectory(ctx, to); err != nil || m.Snapshot().Models[0].State != tc.state {
			t.Fatal(err, m.Snapshot())
		}
	}
}

func TestLostModelDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not", "created")
	m := testManager(t, dir, "http://127.0.0.1")
	if s := m.Snapshot(); s.Directory != dir || s.FreeBytes == nil || *s.FreeBytes == 0 || len(s.Models) != 2 {
		t.Fatal(s)
	}
	// A file in its place is as unusable as a missing drive.
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(filepath.Dir(parent), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(parent, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Download(t.Context(), m.entries[0].ID, false); !errors.Is(err, ErrDirectory) {
		t.Fatal(err)
	}
	if err := m.SetDirectory(t.Context(), dir); !errors.Is(err, ErrDirectory) {
		t.Fatal(err)
	}
}

func TestUnrelatedModelFiles(t *testing.T) {
	dir := t.TempDir()
	m := testManager(t, dir, "http://127.0.0.1")
	id := m.entries[0].ID
	for _, name := range []string{id, id + ".partial"} {
		path := filepath.Join(dir, name)
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(path, "notes.txt")
		if err := os.WriteFile(file, []byte(sample), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Download(t.Context(), id, true); !errors.Is(err, OtherFiles) {
			t.Fatal("reset", err)
		}
		if err := m.Delete(t.Context(), id); !errors.Is(err, OtherFiles) {
			t.Fatal("delete", err)
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != sample {
			t.Fatal("unrelated file changed", err)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
}

func TestModelFailureCodes(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		status     int
		data       string
	}{
		{"sha", "checksum", 200, strings.Repeat("x", len(sample))},
		{"truncated", "network", 200, sample[:3]},
		{"status", "network", 503, ""},
		{"range", "network", 206, sample},
		{"space", "diskFull", 200, sample},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.name == "space" {
					t.Error("network before disk check")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.data)
			}))
			defer server.Close()
			m := testManager(t, t.TempDir(), server.URL)
			if tc.name == "space" {
				m.entries[0].Size = 1 << 60
			}
			a, err := m.Download(t.Context(), m.entries[0].ID, false)
			if err != nil {
				t.Fatal(err)
			}
			v := wait(t, m, a.TaskID, tasks.Failed)
			if v.Error != tc.code || m.Snapshot().Models[0].InUse || m.Snapshot().Models[0].State != "incomplete" {
				t.Fatalf("%+v %+v", v, m.Snapshot())
			}
		})
	}
}
