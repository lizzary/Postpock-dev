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
		if !slices.Contains(tables, "vec_"+e.ID) || len(e.Revision) != 40 || len(e.Files) == 0 {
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
	m := New(dir, base, "", 2, queue, bus)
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
	if _, err := first.Download(ctx, id, true); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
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
	if v := m.List()[0]; v.Done != 6 || v.State != "incomplete" || v.InUse {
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
		t.Fatal(m.List())
	}
	if err := m.Use(ctx, other); err != nil {
		t.Fatal(err)
	}
	if err := m.Bind(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Bind(ctx, db); err != nil || m.Current("text").ID != other {
		t.Fatal(err, m.List())
	}
	if err := m.Use(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := m.WithCurrent([]Spec{before}, func() error { t.Fatal("stale write executed"); return nil }); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	install(id, true)
	if hits.Load() != 4 || m.Current("text").ID != id {
		t.Fatal(hits.Load(), m.List())
	}
	if err := m.Delete(ctx, id); err != nil || m.Current("text").ID != "" || m.List()[0].State != "missing" {
		t.Fatal(err, m.List())
	}
	path = filepath.Join(dir, other, "onnx", "test.bin")
	if err := os.WriteFile(path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if v := testManager(t, dir, server.URL).List()[1]; v.State != "incomplete" {
		t.Fatal(v)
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
			if v.Error != tc.code || m.List()[0].InUse || m.List()[0].State != "incomplete" {
				t.Fatalf("%+v %+v", v, m.List())
			}
		})
	}
}
