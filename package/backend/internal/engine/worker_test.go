package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if IsWorker() {
		os.Exit(RunWorker())
	}
	os.Exit(m.Run())
}

func TestUnavailableGPU(t *testing.T) {
	dir := t.TempDir()
	bad := GPUDevice{UUID: "GPU-test", Dir: dir, Name: "missing GPU", Version: "1.26.0"}
	if err := VerifyGPU(t.Context(), bad); !errors.Is(err, ErrGPU) {
		t.Fatal(err)
	}
	e := New("", 1, nil)
	defer e.Close()
	e.SetGPU(map[string]GPUDevice{})
	if err := e.load(t.Context(), &model{Spec: Spec{Kind: "text"}}); !errors.Is(err, ErrGPU) {
		t.Fatalf("missing card fell back to CPU: %v", err)
	}
	e.SetGPU(map[string]GPUDevice{"text": bad, "image": bad})
	if e.turn("text") != e.turn("image") {
		t.Fatal("one card must serialize")
	}
	b := bad
	b.UUID = "GPU-second"
	e.SetGPU(map[string]GPUDevice{"text": bad, "image": b})
	if e.turn("text") == e.turn("image") {
		t.Fatal("distinct cards must be independent")
	}
	if err := e.load(t.Context(), &model{Spec: Spec{Kind: "text"}}); !errors.Is(err, ErrGPU) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := VerifyGPU(ctx, bad); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestGPUModels(t *testing.T) {
	dir := os.Getenv("POSTPOCK_GPU_RUNTIME")
	if dir == "" {
		t.Skip("set POSTPOCK_GPU_RUNTIME, POSTPOCK_GPU_UUID, POSTPOCK_GPU_VERSION for hardware acceptance")
	}
	base := offlineDir(t)
	e := offlineEngine(t)
	device := GPUDevice{UUID: os.Getenv("POSTPOCK_GPU_UUID"), Dir: dir, Version: os.Getenv("POSTPOCK_GPU_VERSION"), Name: "NVIDIA"}
	if err := VerifyGPU(t.Context(), device); err != nil {
		t.Fatal(err)
	}
	for _, spec := range offline {
		t.Run(spec.ID, func(t *testing.T) {
			spec.Dir = filepath.Join(base, spec.Dir)
			measure := func() ([]float32, time.Duration) {
				t.Helper()
				in := Input{Text: "As the end of the day approaches, 街灯照亮雪地。", Query: true}
				if _, err := e.Encode(t.Context(), spec, in); err != nil {
					t.Fatal(err)
				}
				var times [5]time.Duration
				var v []float32
				for i := range times {
					start := time.Now()
					var err error
					v, err = e.Encode(t.Context(), spec, in)
					times[i] = time.Since(start)
					if err != nil || len(v) != spec.Dimension {
						t.Fatal(len(v), err)
					}
				}
				slices.Sort(times[:])
				return v, times[len(times)/2]
			}
			e.SetGPU(nil)
			cpu, a := measure()
			var reference [][]float32
			if spec.fgclip2() {
				reference = checkFGReference(t, e, spec)
			}
			e.SetGPU(map[string]GPUDevice{"text": device, "image": device})
			defer e.SetGPU(nil)
			gpu, b := measure()
			sim := dot(cpu, gpu)
			t.Logf("cosine %.8f warm medians (5 calls) CPU %v GPU %v", sim, a, b)
			if !(sim >= 0.999) {
				t.Errorf("cosine %.8f", sim)
			}
			if loaded := e.Loaded(); len(loaded) != 1 || loaded[0].Device != device.Name {
				t.Fatal(loaded)
			}
			if spec.Kind == "image" {
				checkColors(t, e, spec)
				if spec.fgclip2() {
					for i, v := range checkFGReference(t, e, spec) {
						if sim := dot(reference[i], v); !(sim >= 0.999) {
							t.Errorf("FG-CLIP 2 reference vector %d: cosine %.8f", i, sim)
						}
					}
				}
			} else {
				checkOfficial(t, e, spec)
			}
		})
	}
}
