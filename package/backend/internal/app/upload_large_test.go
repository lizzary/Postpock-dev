package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"postpock/internal/filestore"
	"postpock/internal/host"
)

func checkUploadFiles(t *testing.T, path string, size int64) {
	t.Helper()
	dir := filepath.Join(path, filestore.Uploads)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if size == 0 {
		if len(entries) != 0 {
			t.Fatalf("leftover uploads in %s: %v", dir, entries)
		}
		return
	}
	if len(entries) != 1 {
		t.Fatalf("expected one upload in %s, got %v", dir, entries)
	}
	f, err := os.Stat(filepath.Join(dir, entries[0].Name()))
	if err != nil || !f.Mode().IsRegular() || f.Size() != size {
		t.Fatalf("expected %d bytes, got %v (%v)", size, f, err)
	}
}

// Stop the sender after one block has reached disk. Switching must not
// wait for the next read, or let its tail enter the replacement library.
func TestInterruptedUploadCleanup(t *testing.T) {
	for _, mode := range []string{"cancel", "disconnect", "switch"} {
		t.Run(mode, func(t *testing.T) {
			c := client(t)
			old, _, _ := c.dbs.Status()
			next := filepath.Join(c.ProgramDir, "next")
			const block = 64 << 10
			started, resume := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(resume) })
			tail := &pausedBody{started, resume, strings.NewReader("tail")}
			body := io.MultiReader(strings.NewReader(strings.Repeat("a", block)), tail)
			if mode == "disconnect" {
				body = io.MultiReader(body, iotest.ErrReader(io.ErrUnexpectedEOF))
			}
			ctx, cancel := context.WithCancel(t.Context())
			req := httptest.NewRequestWithContext(ctx, "POST", testOrigin+"/api/uploads?name=partial.bin", body)
			req.Header.Set("Origin", testOrigin)
			rr := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { defer close(done); c.ServeHTTP(rr, req) }()
			defer func() { cancel(); release(); <-done }()
			select {
			case <-done:
				t.Fatalf("upload ended early: %d %s", rr.Code, rr.Body)
			case <-time.After(5 * time.Second):
				t.Fatal("upload stalled before reading the first block")
			case <-started:
			}
			checkUploadFiles(t, old, block)
			switch mode {
			case "cancel":
				cancel()
			case "switch":
				deadline, stop := context.WithTimeout(t.Context(), 5*time.Second)
				defer stop()
				if err := c.dbs.Switch(deadline, next); err != nil {
					t.Fatal(err)
				}
				checkUploadFiles(t, old, 0)
			}
			release()
			<-done
			if rr.Code < 400 || mode == "switch" && (rr.Code != 503 || !strings.Contains(rr.Body.String(), `"switching"`)) {
				t.Fatalf("interrupted upload: %d %s", rr.Code, rr.Body)
			}
			checkUploadFiles(t, old, 0)
			if mode == "switch" {
				checkUploadFiles(t, next, 0)
			}
		})
	}
}

type zeroStream struct{}

func (zeroStream) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// Opt in because this writes and syncs five GiB to the test volume. The
// HTTP client and production server share one process and heap budget.
func TestUploadFiveGiB(t *testing.T) {
	if os.Getenv("POSTPOCK_TEST_LARGE_UPLOAD") != "1" {
		t.Skip("set POSTPOCK_TEST_LARGE_UPLOAD=1 to write a 5 GiB upload")
	}
	const size = 5 << 30
	const budget = 64 << 20
	c := client(t)
	dir, _, _ := c.dbs.Status()
	free, err := host.FreeSpace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if free < size+1<<30 {
		t.Skip("not enough temporary disk space")
	}
	server := httptest.NewUnstartedServer(c)
	server.Config = c.Server()
	server.Start()
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", server.URL+"/api/uploads?name=large.bin", io.LimitReader(zeroStream{}, size))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = strings.TrimPrefix(testOrigin, "http://")
	req.Header.Set("Origin", testOrigin)
	req.ContentLength = size
	runtime.GC()
	var baseline runtime.MemStats
	runtime.ReadMemStats(&baseline)
	started := time.Now()
	type result struct {
		resp *http.Response
		err  error
	}
	done := make(chan result, 1)
	go func() { resp, err := server.Client().Do(req); done <- result{resp, err} }()
	peak := baseline.HeapAlloc
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	var upload result
	for upload.resp == nil && upload.err == nil {
		select {
		case upload = <-done:
		case <-tick.C:
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		peak = max(peak, m.HeapAlloc)
		if peak-baseline.HeapAlloc > budget {
			t.Fatalf("heap grew by %d bytes during a streaming upload", peak-baseline.HeapAlloc)
		}
	}
	if upload.err != nil {
		t.Fatal(upload.err)
	}
	defer upload.resp.Body.Close()
	data, err := io.ReadAll(upload.resp.Body)
	var saved struct {
		ID   string
		Size int64
	}
	if err != nil || upload.resp.StatusCode != 200 || json.Unmarshal(data, &saved) != nil || saved.ID == "" || saved.Size != size {
		t.Fatalf("upload response: %d %.500s (%v)", upload.resp.StatusCode, data, err)
	}
	checkUploadFiles(t, dir, size)
	t.Logf("%d bytes in %s, sampled peak Go heap %.2f MiB, increase %.2f MiB", saved.Size, time.Since(started).Round(time.Millisecond), float64(peak)/(1<<20), float64(peak-baseline.HeapAlloc)/(1<<20))
	c.call(t, "DELETE uploads/"+saved.ID, "", 200)
	checkUploadFiles(t, dir, 0)
}
