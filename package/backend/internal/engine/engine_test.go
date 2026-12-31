package engine

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"postpock/internal/events"
	"postpock/internal/host"
	"postpock/internal/tasks"
)

func TestSearchPriorityAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var q priorityQueue
		ctx, cancel := context.WithCancel(t.Context())
		if err := q.enter(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		order := make(chan string, 5)
		wait := func(ctx context.Context, name string, high bool) {
			go func() {
				if err := q.enter(ctx, high); err != nil {
					if !errors.Is(err, context.Canceled) {
						t.Errorf("queue: %v", err)
					}
					order <- "canceled " + name
					return
				}
				order <- name
				q.release()
			}()
			synctest.Wait()
		}
		wait(t.Context(), "first document", false)
		wait(ctx, "obsolete", true)
		wait(t.Context(), "second document", false)
		wait(t.Context(), "search", true)
		wait(t.Context(), "picture", true)
		cancel()
		synctest.Wait()
		if len(order) != 1 {
			t.Fatal("queued query did not cancel while CPU was busy")
		}
		q.release()
		for _, want := range []string{"canceled obsolete", "search", "picture", "first document", "second document"} {
			if got := <-order; got != want {
				t.Fatalf("expected %q, got %q", want, got)
			}
		}
		synctest.Wait()
		if q.busy || q.search.Len()+q.index.Len() != 0 {
			t.Fatal("queue was not drained")
		}
	})
}

func TestFloat16AndNormalization(t *testing.T) {
	for bits, want := range map[uint16]float32{
		0: 0, 0x8000: math.Float32frombits(1 << 31),
		1: 0x1p-24, 0x8002: -0x1p-23, 0x0400: 0x1p-14, 0x3c00: 1,
		0xb800: -0.5, 0x7bff: 65504, 0xfc00: float32(math.Inf(-1)),
	} {
		if v := half(bits); math.Float32bits(v) != math.Float32bits(want) {
			t.Errorf("half(%x)=%v, want %v", bits, v, want)
		}
	}
	if !math.IsNaN(float64(half(0x7fff))) {
		t.Fatal("lost NaN")
	}
	for _, bad := range [][]float32{{0, 0}, {1, half(0x7c00)}, {half(0x7fff)}} {
		if normalize(bad) == nil {
			t.Fatal("accepted invalid vector", bad)
		}
	}
	v := []float32{3, 4}
	if err := normalize(v); err != nil || !slices.Equal(v, []float32{0.6, 0.8}) {
		t.Fatal(v, err)
	}
}

func TestLeftPadding(t *testing.T) {
	if got := prefix(strings.Repeat("猫", 9000), 64); !utf8.ValidString(got) || len(got) > 128*65 {
		t.Fatal("invalid query prefix")
	}
	f := leftPad([][]int{{12, 13, 14, 99}, {42, 99}}, 99)
	if !slices.Equal(f.IDs, []int64{12, 13, 14, 99, 99, 99, 42, 99}) ||
		!slices.Equal(f.Mask, []int64{1, 1, 1, 1, 0, 0, 1, 1}) ||
		!slices.Equal(f.Positions, []int64{0, 1, 2, 3, 0, 0, 0, 1}) {
		t.Fatal(f)
	}
}

func TestTallImageUsesBoundedWorkspace(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 1, 100000))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	e := New("", 1, tasks.New(1, &events.Bus{}, slog.Default()))
	defer e.Close()
	f, err := e.imageFeed(t.Context(), Spec{ID: "siglip2_base", Kind: "image"}, bytes.NewReader(buf.Bytes()))
	if err != nil || len(f.Pixels) != 3*256*256 || f.Pixels[0] != -1 {
		t.Fatal("failed to scale tall strip", err)
	}
}

func TestSigLIPImage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(3, 0, color.RGBA{B: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	e := New("", 1, tasks.New(1, &events.Bus{}, slog.Default()))
	defer e.Close()
	for _, id := range []string{"siglip2_224", "siglip2_base", "siglip2_large"} {
		spec := Spec{ID: id, Kind: "image"}
		f, err := e.imageFeed(t.Context(), spec, bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		area := spec.edge() * spec.edge()
		v := f.Pixels
		if len(v) != 3*area || v[0] != 1 || v[area-1] != -1 || v[area] != -1 || v[len(v)-1] != 1 {
			t.Fatalf("unexpected channel order or cropping for %s", id)
		}
	}
}

func TestTokenizerLifetimeAndMissingRuntime(t *testing.T) {
	dir := t.TempDir()
	data := `{"added_tokens":[{"id":1,"content":"<|endoftext|>","special":true}],"model":{"type":"BPE","vocab":{"x":0}}}`
	if err := os.WriteFile(filepath.Join(dir, "tokenizer.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if available, err := host.AvailableMemory(); err != nil || available == 0 {
		t.Fatal(available, err)
	}
	synctest.Test(t, func(t *testing.T) {
		e := New(filepath.Join(dir, "missing.dll"), 1, nil)
		defer e.Close()
		spec := Spec{ID: "qwen3_06b_int8", Kind: "text", Dir: dir, Dimension: 1024}
		ids, err := e.Tokens(t.Context(), spec, "x")
		if err != nil || !slices.Equal(ids, []int{0}) {
			t.Fatal(ids, err)
		}
		if text, err := e.Decode(t.Context(), spec, ids); err != nil || text != "x" {
			t.Fatal(text, err)
		}
		current := func() *model {
			if err := e.cpu.enter(t.Context(), false); err != nil {
				t.Fatal(err)
			}
			defer e.cpu.release()
			return e.slots["text"]
		}
		old := current()
		e.SetGPU(nil)
		if current() != old {
			t.Fatal("repeated CPU selection should preserve the tokenizer")
		}
		time.Sleep(4 * time.Minute)
		err = e.with(t.Context(), spec, false, func(m *model) error {
			time.Sleep(2 * time.Minute)
			if m != old || len(e.slots) != 1 {
				t.Error("unloaded active model")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(5*time.Minute - time.Second)
		synctest.Wait()
		if current() != old {
			t.Fatal("premature unload")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if current() != nil {
			t.Fatal("idle model was retained")
		}
		loaded := 0
		_, err = e.Encode(t.Context(), spec, Input{Text: "x", Loading: func() { loaded++ }})
		if loaded != 1 || (!errors.Is(err, ErrRuntime) && !errors.Is(err, ErrMemory)) {
			t.Fatal(loaded, err)
		}
		if len(e.Loaded()) != 0 || e.Version() != "" {
			t.Fatal("failed load published")
		}
	})
}
