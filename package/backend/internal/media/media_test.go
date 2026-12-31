package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/image/tiff"
)

func testRoot(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	if err = root.Mkdir("temp", 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

func source(t *testing.T, root *os.Root, b []byte) *os.File {
	t.Helper()
	if err := root.WriteFile("source", b, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := root.Open("source")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func readImage(t *testing.T, root *os.Root, name string) image.Image {
	t.Helper()
	b, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestImageSizesAndCache(t *testing.T) {
	root := testRoot(t)
	s := New(t.TempDir())
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 1800, 450))); err != nil {
		t.Fatal(err)
	}
	f := source(t, root, buf.Bytes())
	info, err := s.Inspect(t.Context(), f, "wrong.mp4")
	if err != nil || info.Kind != "image" || info.MIME != "image/png" || info.Width != 1800 || info.Height != 450 {
		t.Fatalf("%+v, %v", info, err)
	}
	if err := s.Prepare(t.Context(), root, f, "id", info); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat("cache/thumbs/id-large.png"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("large preview should be lazy")
	}
	for _, tc := range []struct {
		size string
		edge int
	}{{"small", 400}, {"medium", 800}, {"large", 1600}} {
		name := "cache/thumbs/id-" + tc.size + ".png"
		if tc.size != "large" {
			if _, err := root.Stat(name); err != nil {
				t.Fatal(err)
			}
		}
		path, mime, err := s.Thumbnail(t.Context(), root, f, "id", info, tc.size)
		if err != nil || path != name || mime != "image/png" {
			t.Fatalf("%q %q %v", path, mime, err)
		}
		if d := readImage(t, root, path).Bounds().Size(); d != image.Pt(tc.edge, tc.edge/4) {
			t.Fatalf("%s: %v", tc.size, d)
		}
	}
	if err := RemoveThumbnails(root, "id"); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			path, _, err := s.thumbnail(t.Context(), root, f, "id", info, "small", func() (picture, error) {
				calls.Add(1)
				return decodeImage(t.Context(), f)
			})
			if err != nil || path == "" {
				t.Errorf("regenerate: %q %v", path, err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("%d decodes", calls.Load())
	}
}

func TestCameraOrientation(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 200))
	for y := range 200 {
		for x := range 800 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(255 * (x / 400)), A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	// Exif APP1: little-endian TIFF, one SHORT tag 0x0112 = 6 (90° clockwise).
	app1 := []byte("\xff\xe1\x00\x22Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	root := testRoot(t)
	f := source(t, root, bytes.Join([][]byte{b.Bytes()[:2], app1, b.Bytes()[2:]}, nil))
	oriented, err := DecodeOriented(t.Context(), f)
	if err != nil || oriented.Bounds().Size() != image.Pt(200, 800) {
		t.Fatal("wrong model input dimensions after EXIF rotation", err)
	}
	first, _, _, _ := oriented.At(50, 30).RGBA()
	last, _, _, _ := oriented.At(50, 770).RGBA()
	if first > 0x2000 || last < 0xe000 {
		t.Fatal("wrong model input orientation")
	}
	s := New(t.TempDir())
	info, err := s.Inspect(t.Context(), f, "sample")
	if err != nil || info.Width != 200 || info.Height != 800 {
		t.Fatalf("%+v %v", info, err)
	}
	name, mime, err := s.Thumbnail(t.Context(), root, f, "photo", info, "small")
	if err != nil || mime != "image/jpeg" {
		t.Fatalf("%s %v", mime, err)
	}
	scaled := readImage(t, root, name)
	top, _, _, _ := scaled.At(50, 30).RGBA()
	bottom, _, _, _ := scaled.At(50, 370).RGBA()
	if scaled.Bounds().Size() != image.Pt(100, 400) || top > 0x2000 || bottom < 0xe000 {
		t.Fatal("wrong rotation")
	}
	name, _, err = s.Thumbnail(t.Context(), root, f, "photo", info, "large")
	if err != nil || name != "" {
		t.Fatalf("should return original: %q %v", name, err)
	}
}

func TestFirstFrameAndTIFF(t *testing.T) {
	palette := color.Palette{color.White, color.Black}
	a := image.NewPaletted(image.Rect(0, 0, 32, 16), palette)
	b := image.NewPaletted(a.Bounds(), palette)
	for i := range b.Pix {
		b.Pix[i] = 1
	}
	for _, format := range []string{"gif", "tiff"} {
		var buf bytes.Buffer
		var err error
		if format == "tiff" {
			err = tiff.Encode(&buf, a, nil)
		} else {
			err = gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{a, b}, Delay: []int{10, 10}})
		}
		if err != nil {
			t.Fatal(err)
		}
		root := testRoot(t)
		f := source(t, root, buf.Bytes())
		s := New(t.TempDir())
		info, err := s.Inspect(t.Context(), f, "sample")
		if err != nil || info.MIME != "image/"+format {
			t.Fatalf("%+v %v", info, err)
		}
		path, mime, err := s.Thumbnail(t.Context(), root, f, "id", info, "large")
		if err != nil || path == "" || mime != "image/jpeg" {
			t.Fatalf("got %q, %q, %v", path, mime, err)
		}
		preview := readImage(t, root, path)
		r, _, _, _ := preview.At(12, 12).RGBA()
		if preview.Bounds() != a.Bounds() || r < 0xe000 {
			t.Fatalf("incorrect preview of %s", format)
		}
	}
}

func TestUnsupportedAndDamaged(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	binary.BigEndian.PutUint32(b[16:20], 20001)
	binary.BigEndian.PutUint32(b[20:24], 10000)
	binary.BigEndian.PutUint32(b[29:33], crc32.ChecksumIEEE(b[12:29]))
	if _, err := png.DecodeConfig(bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}
	s := New(t.TempDir())
	for _, data := range [][]byte{b, []byte("<svg onload='x()'>"), []byte("<html>"), []byte("\xff\xd8\xff"), []byte("\x00\x00\x00\x20ftypavif"), []byte("\x00\x00\x00\x18ftypheic")} {
		root := testRoot(t)
		f := source(t, root, data)
		info, err := s.Inspect(t.Context(), f, "image.jpg")
		if err != nil || info.Kind != "attachment" || Inline(info.MIME) {
			t.Fatalf("%+v %v", info, err)
		}
		if _, _, err := s.Thumbnail(t.Context(), root, f, "file", info, "small"); !errors.Is(err, ErrNoPreview) {
			t.Fatal(err)
		}
	}
	root := testRoot(t)
	f := source(t, root, []byte("\x00\x00\x00\x18ftypmp42"))
	info, err := s.Inspect(t.Context(), f, "bad.mp4")
	if err != nil || info.Kind != "video" || info.DurationMS != 0 {
		t.Fatalf("%+v %v", info, err)
	}
	if err := s.Prepare(t.Context(), root, f, "bad", info); !errors.Is(err, ErrNoPreview) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Inspect(ctx, f, "bad.mp4"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, mime := range []string{"text/html", "image/svg+xml", "application/pdf", "image/tiff", "image/jpeg; text/html"} {
		if Inline(mime) {
			t.Fatalf("unsafe inline: %s", mime)
		}
	}
}

func TestCategory(t *testing.T) {
	for ext, category := range map[string]string{".PNG": "image", "mkv": "video", "MP3": "audio", "psd": "project", "docx": "document", "7z": "archive", "bin": "other"} {
		if got := Category(ext); got != category {
			t.Errorf("%s: %s", ext, got)
		}
	}
}
