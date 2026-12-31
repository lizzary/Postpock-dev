package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestFGGrid(t *testing.T) {
	for _, tc := range []struct{ width, height, rows, cols, budget int }{
		{1, 1, 7, 7, 256},
		{1, 100000, 256, 1, 256},
		{128, 128, 16, 16, 256},
		{256, 128, 11, 22, 256},
		{272, 128, 11, 23, 256},
		{256, 256, 16, 16, 256},
		{272, 256, 23, 25, 576},
		{384, 384, 24, 24, 576},
		{400, 384, 27, 29, 784},
		{448, 448, 28, 28, 784},
		{464, 448, 31, 33, 1024},
		{4000, 3000, 27, 36, 1024},
	} {
		rows, cols, budget := fgGrid(tc.width, tc.height)
		if rows != tc.rows || cols != tc.cols || budget != tc.budget {
			t.Errorf("%dx%d: got %dx%d in %d, want %dx%d in %d", tc.width, tc.height, rows, cols, budget, tc.rows, tc.cols, tc.budget)
		}
	}
}

func fgGradient(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), uint8(x + y), 255})
		}
	}
	return img
}

func TestFGPatches(t *testing.T) {
	// SHA-256 of image_inputs([gradient], budget=budget)["pixel_values"].tobytes()
	// from the pinned inference.py, including the unused zero patches.
	for _, tc := range []struct {
		width, height, rows, cols, budget int
		hash                              string
	}{
		{27, 41, 19, 13, 256, "bd611be1429e3268be3acd1b413bba183df7c7772289696c9d79c472b46d66ba"},
		{317, 201, 13, 19, 256, "5b2c6baa0be3ab897288321e678d36496a5ca01d7a9939640ac40f8c3fe4f786"},
		{1025, 571, 24, 42, 1024, "b9cc85d44d15582e6f7331fcaf949c97120c2f30bc5a14971585b37d202cfae4"},
	} {
		f, err := fgPatches(t.Context(), fgGradient(tc.width, tc.height))
		if err != nil {
			t.Fatal(err)
		}
		if len(f.PatchMask) != tc.budget || len(f.Pixels) != tc.budget*768 || !slices.Equal(f.SpatialShapes, []int64{int64(tc.rows), int64(tc.cols)}) {
			t.Fatalf("wrong layout %v, %d mask values and %d pixels", f.SpatialShapes, len(f.PatchMask), len(f.Pixels))
		}
		for i, v := range f.PatchMask {
			if (i < tc.rows*tc.cols && v != 1) || (i >= tc.rows*tc.cols && v != 0) {
				t.Fatalf("invalid patch mask at %d: %d", i, v)
			}
		}
		h := sha256.New()
		if err := binary.Write(h, binary.LittleEndian, f.Pixels); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", h.Sum(nil)); got != tc.hash {
			t.Errorf("%dx%d: pixel tensor hash %s, want %s", tc.width, tc.height, got, tc.hash)
		}
	}
}

func TestFGTransparentRGB(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 255, B: 255})
	f, err := fgPatches(t.Context(), src)
	if err != nil || !slices.Equal(f.Pixels[:3], []float32{1, -1, 1}) {
		t.Fatal("RGB values should survive dropping the alpha channel", err)
	}
}

// Reference scores use the joint model.onnx and the export's inference.py
// in auto mode, each caption encoded separately. Production runs two graphs.
func checkFGReference(t *testing.T, e *Engine, spec Spec) [][]float32 {
	t.Helper()
	want := map[string][3]float64{
		"fgclip2_base":   {0.180717677, 0.163090438, 0.150386468},
		"fgclip2_large":  {0.192693338, 0.151276976, 0.166692704},
		"fgclip2_so400m": {0.176160276, 0.175109863, 0.171888873},
	}[spec.ID]
	encode := func(in Input) []float32 {
		t.Helper()
		v, err := e.Encode(t.Context(), spec, in)
		if err != nil || len(v) != spec.Dimension || math.Abs(dot(v, v)-1) > 1e-5 {
			t.Fatalf("expected %d unit vector components, got %d: %v", spec.Dimension, len(v), err)
		}
		return v
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, fgGradient(317, 201)); err != nil {
		t.Fatal(err)
	}
	imageVector := encode(Input{Image: bytes.NewReader(buf.Bytes())})
	vectors := [][]float32{imageVector}
	for i, n := range []int{1, 10, 40} {
		text := strings.TrimSpace(strings.Repeat("A colorful gradient with red, green and blue. ", n))
		vector := encode(Input{Text: text, Query: true})
		vectors = append(vectors, vector)
		got := dot(vector, imageVector)
		t.Logf("caption x%d: %.9f", n, got)
		if math.Abs(got-want[i]) > 1e-4 {
			t.Errorf("caption x%d: got %.9f, want %.9f", n, got, want[i])
		}
	}
	return vectors
}
