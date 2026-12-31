package engine

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"

	"postpock/internal/events"
	"postpock/internal/tasks"
)

// POSTPOCK_MODELS points at the parent of the offline validation directories.
// No model, runtime or network access is needed by the default test run.
var offline = []Spec{
	{"qwen3_06b_int8", "text", "qwen3-embedding-0.6b-int8", 1024},
	{"qwen3_06b", "text", "qwen3-embedding-0.6b", 1024},
	{"qwen3_4b_int8", "text", "qwen3-embedding-4b-int8", 1024},
	{"qwen3_4b", "text", "qwen3-embedding-4b", 1024},
	{"siglip2_224", "image", "siglip2-base-16-224", 768},
	{"siglip2_base", "image", "siglip2-base", 768},
	{"siglip2_large", "image", "siglip2-large", 1024},
	{"fgclip2_base", "image", "fg-clip2-base-ONNX", 768},
	{"fgclip2_large", "image", "fg-clip2-large-ONNX", 1024},
	{"fgclip2_so400m", "image", "fg-clip2-so400m-ONNX", 1152},
}

func offlineDir(t *testing.T) string {
	t.Helper()
	base := os.Getenv("POSTPOCK_MODELS")
	if base == "" {
		t.Skip("set POSTPOCK_MODELS for offline acceptance")
	}
	return base
}

func offlineEngine(t *testing.T) *Engine {
	t.Helper()
	dir := os.Getenv("POSTPOCK_TEST_PROGRAM_DIR")
	if dir == "" {
		t.Skip("set POSTPOCK_TEST_PROGRAM_DIR to a prepared PostPock directory for ONNX tests")
	}
	e := New(filepath.Join(dir, "dependence", "onnxruntime.dll"), 8, tasks.New(8, &events.Bus{}, slog.Default()))
	t.Cleanup(func() { e.Close() })
	return e
}

func TestTokenReference(t *testing.T) {
	base := offlineDir(t)
	python := os.Getenv("POSTPOCK_PYTHON")
	if python == "" {
		t.Skip("set POSTPOCK_PYTHON to an interpreter with Hugging Face tokenizers")
	}
	for _, spec := range offline {
		t.Run(spec.ID, func(t *testing.T) {
			spec.Dir = filepath.Join(base, spec.Dir)
			cmd := exec.CommandContext(t.Context(), python, "-IB", "testdata/reference.py", spec.Dir, spec.Kind, spec.ID)
			raw, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, raw)
			}
			var rows []struct {
				Text string
				IDs  []int64
			}
			if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != 900 {
				t.Fatalf("expected 900 rows, got %d (%v)", len(rows), err)
			}
			tokens, err := openTokenizer(spec)
			if err != nil {
				t.Fatal(err)
			}
			for i, row := range rows {
				var got []int64
				if spec.Kind == "text" {
					ids := tokens.Encode(collapse(row.Text))
					for _, id := range ids {
						got = append(got, int64(id))
					}
					if text := tokens.Decode(ids); text != collapse(row.Text) {
						t.Fatalf("decode row %d: %q, got %q", i, row.Text, text)
					}
				} else if spec.fgclip2() {
					got = tokens.fgCaption(row.Text)
				} else {
					got, _ = tokens.caption(row.Text, spec.ID == "siglip2_large")
				}
				if !slices.Equal(got, row.IDs) {
					t.Fatalf("row %d: %q, got %v, want %v", i, row.Text, got, row.IDs)
				}
			}
		})
	}
}

func TestLongTextWindows(t *testing.T) {
	base := offlineDir(t)
	e := New("", 2, nil)
	defer e.Close()
	article := strings.Repeat("  Cafe\u0301\n  茶\t猫🌙\u3000e\u0301\n\nか\u3099  雪  ☕️\n", 400)
	want := norm.NFC.String(collapse(article))
	for _, spec := range offline {
		if spec.Kind != "text" {
			continue
		}
		t.Run(spec.ID, func(t *testing.T) {
			spec.Dir = filepath.Join(base, spec.Dir)
			ids, err := e.Tokens(t.Context(), spec, article)
			if err != nil || len(ids) < 3840 {
				t.Fatalf("too few tokens: %d, %v", len(ids), err)
			}
			// Individual BPE tokens may split a multibyte character. Partial
			// decodes must preserve the original bytes, including at the edges.
			for _, step := range []int{48, 383} {
				var got strings.Builder
				for i := 0; i < len(ids); i += step {
					window, err := e.Decode(t.Context(), spec, ids[i:min(i+step, len(ids))])
					if err != nil {
						t.Fatal(err)
					}
					got.WriteString(window)
				}
				if got.String() != want {
					t.Fatalf("text changed across %d-token windows", step)
				}
			}
		})
	}
}

func TestCPUModels(t *testing.T) {
	base := offlineDir(t)
	e := offlineEngine(t)
	for _, spec := range offline {
		t.Run(spec.ID, func(t *testing.T) {
			spec.Dir = filepath.Join(base, spec.Dir)
			loaded := 0
			vec, err := e.Encode(t.Context(), spec, Input{Text: "测试", Loading: func() { loaded++ }})
			if err != nil {
				t.Fatal(err)
			}
			if e.Version() != "1.26.0" || len(vec) != spec.Dimension || math.Abs(dot(vec, vec)-1) > 1e-5 || loaded != 1 {
				t.Fatalf("runtime %q, vector %d, loads %d", e.Version(), len(vec), loaded)
			}
			if v := e.Loaded(); len(v) != 1 || v[0].ID != spec.ID {
				t.Fatal(v)
			}
			if spec.Kind == "text" {
				checkOfficial(t, e, spec)
			} else {
				checkColors(t, e, spec)
				if spec.fgclip2() {
					checkFGReference(t, e, spec)
				}
			}
			e.Unload(spec.Kind)
			if len(e.Loaded()) != 0 {
				t.Fatal(e.Loaded())
			}
		})
	}
}

func dot(a, b []float32) float64 {
	var n float64
	for i, x := range a {
		n += float64(x) * float64(b[i])
	}
	return n
}

// Official Qwen3-Embedding model card examples are measured at the full
// hidden size. Production uses the normalized 1024-dimensional prefix.
func checkOfficial(t *testing.T, e *Engine, spec Spec) {
	t.Helper()
	rows := []Input{
		{Text: "What is the capital of China?", Query: true},
		{Text: "Explain gravity", Query: true},
		{Text: "The capital of China is Beijing."},
		{Text: "Gravity is a force that attracts two bodies towards each other. It gives weight to physical objects and is responsible for the movement of planets around the sun."},
	}
	want := []float64{0.7646, 0.1414, 0.1355, 0.5999}
	width := 1024
	if strings.Contains(spec.ID, "4b") {
		want, width = []float64{0.7534, 0.1147, 0.0320, 0.6258}, 2560
	}
	tol := 0.005
	if strings.HasSuffix(spec.ID, "int8") {
		tol = 0.02
	}
	var v [][]float32
	err := e.with(t.Context(), spec, true, func(m *model) error {
		var err error
		v, err = m.qwen(t.Context(), rows, width)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 4 {
		t.Fatal("expected 4 embeddings")
	}
	got := []float64{dot(v[0], v[2]), dot(v[0], v[3]), dot(v[1], v[2]), dot(v[1], v[3])}
	t.Logf("official example %0.6f", got)
	for i, x := range got {
		if math.Abs(x-want[i]) > tol {
			t.Errorf("score %d: got %f, want %f ±%f", i, x, want[i], tol)
		}
	}
}

func checkColors(t *testing.T, e *Engine, spec Spec) {
	t.Helper()
	colors := []string{"red", "green", "blue"}
	patches := []color.RGBA{{R: 255, A: 255}, {G: 255, A: 255}, {B: 255, A: 255}}
	// FG-CLIP 2 selects the grid from the source resolution. A 1x1
	// image gets only 7x7 valid patches even in the reference model.
	edge := 1
	if spec.fgclip2() {
		edge = 128
	}
	var pictures [][]float32
	for _, c := range patches {
		img := image.NewRGBA(image.Rect(0, 0, edge, edge))
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		v, err := e.Encode(t.Context(), spec, Input{Image: bytes.NewReader(buf.Bytes())})
		if err != nil {
			t.Fatal(err)
		}
		pictures = append(pictures, v)
	}
	for i, name := range colors {
		v, err := e.Encode(t.Context(), spec, Input{Text: "A solid " + name + " square", Query: true})
		if err != nil {
			t.Fatal(err)
		}
		for j, p := range pictures {
			if j != i && dot(v, p) >= dot(v, pictures[i]) {
				t.Errorf("%s matched %s", name, colors[j])
			}
		}
		t.Logf("%s score %0.6f", name, dot(v, pictures[i]))
	}
}
