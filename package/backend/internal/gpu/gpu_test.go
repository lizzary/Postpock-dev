package gpu

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"postpock/internal/engine"
	"postpock/internal/events"
	"postpock/internal/store"
	"postpock/internal/tasks"
)

func TestMain(m *testing.M) {
	if IsWorker() {
		os.Exit(RunWorker())
	}
	os.Exit(m.Run())
}

func setup(t *testing.T, base string) *Manager {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(t.Context(), filepath.Join(dir, "test.db"), 2)
	if err != nil {
		t.Fatal(err)
	}
	bus := &events.Bus{}
	queue := tasks.New(2, bus, slog.Default())
	e := engine.New("", 2, queue)
	m := New(filepath.Join(dir, "dependence", "gpu"), base, e, queue, bus)
	t.Cleanup(func() {
		if err := errors.Join(queue.Shutdown(context.Background()), e.Close(), db.Close()); err != nil {
			t.Error(err)
		}
	})
	if err := m.Bind(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	return m
}

func run(t *testing.T, m *Manager, kind string) State {
	t.Helper()
	id, err := m.Start(kind)
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); {
		for _, task := range m.queue.List() {
			if task.ID == id && task.Finished != nil {
				if task.State != tasks.Done {
					t.Fatalf("%+v %+v", task, m.Snapshot())
				}
				return m.Snapshot()
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out", m.queue.List())
	return State{}
}

func TestMissingDriverAndCanceledProbe(t *testing.T) {
	s := inspect(t.TempDir(), nil)
	if s.Driver.Status != "failed" || !strings.Contains(s.Driver.Reason, "nvcuda.dll") || s.CUDA.Status != "pending" {
		t.Fatal(s)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := probe(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// Only these child environments change. Do not rename system DLLs or
// disable actual devices on the user's machine for negative checks.
func TestMissingGPUComponents(t *testing.T) {
	if os.Getenv("POSTPOCK_GPU_ARCHIVE") == "" {
		t.Skip("requires the hardware acceptance environment")
	}
	t.Run("devices", func(t *testing.T) {
		t.Setenv("CUDA_VISIBLE_DEVICES", "-1")
		s, err := probe(t.Context())
		if err != nil || s.Driver.Status != "failed" || s.Driver.Reason == "" || s.CUDA.Status != "pending" {
			t.Fatal(s, err)
		}
		t.Log(s.Driver)
	})
	t.Run("cuda", func(t *testing.T) {
		t.Setenv("PATH", "")
		s, err := probe(t.Context())
		if err != nil || s.Driver.Status != "passed" || s.CUDA.Status != "failed" || s.CUDA.Reason == "" || s.CuDNN.Status != "pending" {
			t.Fatal(s, err)
		}
		t.Log(s.CUDA)
	})
	t.Run("cudnn", func(t *testing.T) {
		dirs := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool {
			_, err := os.Stat(filepath.Join(dir, "cudnn64_9.dll"))
			return err == nil
		})
		t.Setenv("PATH", strings.Join(dirs, ";"))
		s, err := probe(t.Context())
		if err != nil || s.CUDA.Status != "passed" || s.CuDNN.Status != "failed" || s.CuDNN.Reason == "" || s.Runtime.Status != "pending" {
			t.Fatal(s, err)
		}
		t.Log(s.CuDNN)
	})
}

func TestGPUCheck(t *testing.T) {
	m := setup(t, "")
	if _, err := m.Start("gpu-install"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := m.Use(t.Context(), Preference{Enabled: true}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	s := run(t, m, "gpu-check")
	t.Logf("%+v", s)
	for _, step := range []Step{s.Driver, s.CUDA, s.CuDNN, s.Runtime} {
		if step.Status == "failed" {
			if step.Reason == "" || step.Required == "" {
				t.Fatal(step)
			}
			break
		}
		if step.Status != "passed" {
			t.Fatal(step)
		}
	}
	if s.Installed || s.Enabled {
		t.Fatal(s)
	}
	s = run(t, m, "gpu-remove")
	if s.Installed || s.Enabled {
		t.Fatal(s)
	}
}

func TestDeviceSelection(t *testing.T) {
	m := setup(t, "")
	s := initial()
	s.CUDAMajor = 13
	s.CuDNN.pass("9.20.0")
	s.Driver.pass("13.0")
	s.CUDA.pass("13.0")
	s.Runtime.pass(packages[13].version)
	s.Installed = true
	for i, n := range []uint64{10, 100, 50, 200} {
		s.Adapters = append(s.Adapters, Adapter{UUID: fmt.Sprintf("gpu-%d", i), Name: fmt.Sprint(n), Available: n != 200, Memory: n})
	}
	if err := os.MkdirAll(m.dir, 0700); err != nil {
		t.Fatal(err)
	}
	r := receipt{CUDA: 13, Hash: packages[13].hash, Verified: []string{"gpu-0", "gpu-1", "gpu-2"}, Files: map[string]stamp{}}
	for _, name := range runtimeFiles {
		path := filepath.Join(m.dir, name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		r.Files[name] = stamp{info.Size(), info.ModTime().UnixNano()}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.dir, "installed.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	m.state.Store(&s)
	for _, bad := range [][]string{{}, {"gpu-3"}, {"gpu-1", "gpu-1"}, {"missing"}} {
		if err := m.Use(t.Context(), Preference{true, bad}); !errors.Is(err, ErrUnavailable) {
			t.Fatal(bad, err)
		}
	}
	if err := m.Use(t.Context(), Preference{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Names(), []string{"100"}) || m.Snapshot().plan(m.dir)["image"].UUID != "gpu-1" {
		t.Fatal(m.Snapshot())
	}
	ids := []string{"gpu-0", "gpu-2", "gpu-1"}
	if err := m.Use(t.Context(), Preference{true, ids}); err != nil {
		t.Fatal(err)
	}
	ids[0] = "mutated"
	db := m.db
	if err := m.Bind(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if m.Snapshot().Enabled {
		t.Fatal("GPU selection leaked into another library")
	}
	if err := m.Bind(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Names(), []string{"100", "50"}) {
		t.Fatal(m.Names())
	}
	got := m.Snapshot()
	slices.Reverse(got.Adapters)
	plan := got.plan(m.dir)
	if plan["text"].UUID != "gpu-1" || plan["image"].UUID != "gpu-2" {
		t.Fatal(plan)
	}
	if err := os.Remove(filepath.Join(m.dir, runtimeFiles[0])); err != nil {
		t.Fatal(err)
	}
	if err := m.Use(t.Context(), Preference{Enabled: true}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	got = run(t, m, "gpu-remove")
	if got.Enabled || got.Installed || len(m.Names()) > 0 {
		t.Fatal(got)
	}
}

func TestPinnedDownload(t *testing.T) {
	const data = "the signed distribution"
	dist := distribution{"1.27.0", fmt.Sprintf("%x", sha256.Sum256([]byte(data))), int64(len(data))}
	for _, body := range []string{"smaller", data + "extra", strings.ToUpper(data), data} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/microsoft.ml.onnxruntime.gpu.windows/1.27.0/microsoft.ml.onnxruntime.gpu.windows.1.27.0.nupkg" {
				t.Error(r.URL.Path)
			}
			fmt.Fprint(w, body)
		}))
		f, err := os.CreateTemp(t.TempDir(), "runtime")
		if err != nil {
			t.Fatal(err)
		}
		err = dist.fetch(t.Context(), server.URL, f, func(int64) {})
		f.Close()
		server.Close()
		if (body == data) != (err == nil) {
			t.Fatalf("%q: %v", body, err)
		}
	}
}

// Serve the original fixed-version NuGet archive locally; never alter
// dependencies in the installation or require network access during tests.
func TestGPUInstallation(t *testing.T) {
	archive := os.Getenv("POSTPOCK_GPU_ARCHIVE")
	if archive == "" {
		t.Skip("set POSTPOCK_GPU_ARCHIVE to the matching Windows NuGet package")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, archive) }))
	defer server.Close()
	m := setup(t, server.URL)
	if s := run(t, m, "gpu-check"); s.CuDNN.Status != "passed" {
		t.Fatalf("%+v", s)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	defer func() { close(stop); <-done }()
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				m.Snapshot()
				m.Names()
			}
		}
	}()
	for i := range 2 {
		s := run(t, m, "gpu-install")
		t.Logf("install %d: %+v", i, s)
		if !s.Installed || len(s.available()) < 1 || s.Runtime.Status != "passed" {
			t.Fatal(s)
		}
		if err := m.Use(t.Context(), Preference{Enabled: true}); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			missing := m.Snapshot().plan(m.dir)["text"]
			missing.UUID = "GPU-00000000-0000-0000-0000-000000000000"
			if err := engine.VerifyGPU(t.Context(), missing); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("missing adapter fell back to a different device: %v", err)
			}
		}
		if s = run(t, m, "gpu-check"); s.Runtime.Status != "passed" || !s.Enabled {
			t.Fatal(s)
		}
		if base := os.Getenv("POSTPOCK_MODELS"); base != "" {
			spec := engine.Spec{ID: "qwen3_06b_int8", Kind: "text", Dimension: 1024, Dir: filepath.Join(base, "qwen3-embedding-0.6b-int8")}
			v, err := m.engine.Encode(t.Context(), spec, engine.Input{Text: "一段测试文字"})
			if err != nil || len(v) != 1024 || len(m.engine.Loaded()) != 1 {
				t.Fatal(len(v), err)
			}
			run(t, m, "gpu-check")
			if len(m.engine.Loaded()) != 1 {
				t.Fatal("checking the environment unloaded a healthy model")
			}
		}
		if i == 1 {
			if s = run(t, m, "gpu-install"); !s.Enabled || !s.Installed || len(m.engine.Loaded()) != 0 {
				t.Fatal("hot replacement", s)
			}
		}
		s = run(t, m, "gpu-remove")
		if s.Installed || s.Enabled || len(m.engine.Loaded()) != 0 {
			t.Fatal(s)
		}
		if _, err := os.Stat(m.dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
}
