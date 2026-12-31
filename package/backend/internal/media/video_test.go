package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"postpock/internal/host"
)

func ffmpeg(t *testing.T) *Service {
	t.Helper()
	dir := os.Getenv("POSTPOCK_TEST_PROGRAM_DIR")
	if dir == "" {
		t.Skip("set POSTPOCK_TEST_PROGRAM_DIR to a prepared PostPock directory for FFmpeg tests")
	}
	s := New(dir)
	for _, name := range []string{"ffmpeg.exe", "ffprobe.exe"} {
		if _, err := os.Stat(filepath.Join(s.bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func fixture(t *testing.T, s *Service, root *os.Root, name string, args ...string) *os.File {
	t.Helper()
	args = append([]string{"-nostdin", "-v", "error", "-f", "lavfi"}, args...)
	args = append(args, "-threads", "1", filepath.Join(root.Name(), name))
	cmd := exec.CommandContext(t.Context(), filepath.Join(s.bin, "ffmpeg.exe"), args...)
	host.HideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create %s: %v: %s", name, err, out)
	}
	f, err := root.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestVideo(t *testing.T) {
	s := ffmpeg(t)
	for _, tc := range []struct{ ext, codec, mime string }{
		{"mp4", "libx264", "video/mp4"},
		{"mov", "libx264", "video/quicktime"},
		{"mkv", "libx264", "video/x-matroska"},
		{"webm", "libvpx-vp9", "video/webm"},
		{"avi", "mpeg4", "video/x-msvideo"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			root := testRoot(t)
			f := fixture(t, s, root, "黑屏开场."+tc.ext,
				"-i", "color=c=black:size=320x180:r=10:d=0.6", "-f", "lavfi", "-i", "color=c=red:size=320x180:r=10:d=1.4",
				"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0", "-c:v", tc.codec)
			info, err := s.Inspect(t.Context(), f, "unknown.bin")
			if err != nil || info.Kind != "video" || info.MIME != tc.mime || info.Width != 320 || info.Height != 180 || info.DurationMS < 1900 || info.DurationMS > 2100 {
				t.Fatalf("probe: %+v, %v", info, err)
			}
			if err = s.Prepare(t.Context(), root, f, "movie", info); err != nil {
				t.Fatal(err)
			}
			for size := range sizes {
				name, mime, err := s.Thumbnail(t.Context(), root, f, "movie", info, size)
				if err != nil || mime != "image/jpeg" || name == "" {
					t.Fatalf("thumbnail %s: %q %s %v", size, name, mime, err)
				}
				frame := readImage(t, root, name)
				red, green, blue, _ := frame.At(150, 90).RGBA()
				if frame.Bounds().Size() != image.Pt(320, 180) || red < 0xe000 || green > 0x1000 || blue > 0x1000 {
					t.Fatalf("wrong dimensions or black intro frame: %v, %d %d %d", frame.Bounds(), red, green, blue)
				}
			}
		})
	}
}

func TestVideoWithoutRepresentativeFrame(t *testing.T) {
	s := ffmpeg(t)
	root := testRoot(t)
	f := fixture(t, s, root, "short.mp4", "-i", "color=c=black:size=64x32:r=1:d=1")
	info, err := s.Inspect(t.Context(), f, "short.mp4")
	if err != nil || info.Kind != "video" {
		t.Fatalf("inspect: %+v, %v", info, err)
	}
	if err := s.Prepare(t.Context(), root, f, "short", info); err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(t.Context(), root, f, "unprobed", Info{Kind: "video"}); err != nil {
		t.Fatal(err)
	}
}

func TestVideoFrameAtNote(t *testing.T) {
	s := ffmpeg(t)
	for _, ext := range []string{"mp4", "avi"} {
		t.Run(ext, func(t *testing.T) { checkVideoFrameAtNote(t, s, ext) })
	}
}

func TestVideoFrameInvalidTimeAndCancellation(t *testing.T) {
	s := New(t.TempDir())
	// No process should be started or file accessed on these paths.
	for _, ms := range []int64{-1, 101, math.MaxInt64} {
		info := Info{Kind: "video", DurationMS: 100}
		if ms == math.MaxInt64 {
			info.DurationMS = 0
		}
		if _, _, err := s.VideoFrame(t.Context(), nil, info, &ms); !errors.Is(err, ErrNoPreview) {
			t.Fatalf("at %d: %v", ms, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := s.VideoFrame(ctx, nil, Info{Kind: "video"}, new(int64)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func checkVideoFrameAtNote(t *testing.T, s *Service, ext string) {
	root := testRoot(t)
	// Long frame intervals make a seek that picks the next frame visible.
	f := fixture(t, s, root, "cut."+ext,
		"-i", "color=c=black:size=640x320:r=2:d=2", "-f", "lavfi", "-i", "color=c=red:size=640x320:r=2:d=1",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0", "-g", "2")
	info := Info{Kind: "video", DurationMS: 3000}
	cover, thumb, err := s.VideoFrame(t.Context(), f, info, nil)
	if err != nil || len(thumb) != 0 {
		t.Fatalf("cover: %v, thumbnail %d bytes", err, len(thumb))
	}
	img, err := png.Decode(bytes.NewReader(cover))
	if err != nil {
		t.Fatal(err)
	}
	if red, _, _, _ := img.At(0, 0).RGBA(); red < 0xe000 {
		t.Fatal("cover should skip the black intro")
	}
	for _, ms := range []int64{0, 1999, 2000, 2001, 2999, 3000} {
		frame, thumb, err := s.VideoFrame(t.Context(), f, info, &ms)
		if err != nil {
			t.Fatalf("at %d: %v", ms, err)
		}
		full, err := png.Decode(bytes.NewReader(frame))
		if err != nil {
			t.Fatal(err)
		}
		small, err := jpeg.Decode(bytes.NewReader(thumb))
		if err != nil {
			t.Fatal(err)
		}
		if full.Bounds().Size() != image.Pt(640, 320) || small.Bounds().Size() != image.Pt(400, 200) {
			t.Fatalf("unexpected image sizes: %v %v", full.Bounds(), small.Bounds())
		}
		for _, img := range []image.Image{full, small} {
			if red, _, _, _ := img.At(0, 0).RGBA(); (red > 0xe000) != (ms >= 2000) {
				t.Fatalf("at %d: wrong frame, red=%d", ms, red)
			}
		}
	}
}

func TestAudioAndCanceledProcess(t *testing.T) {
	s := ffmpeg(t)
	root := testRoot(t)
	f := fixture(t, s, root, "silent.wav", "-i", "anullsrc=d=2", "-c:a", "pcm_s16le")
	info, err := s.Inspect(t.Context(), f, "silent.jpg")
	if err != nil || info.Kind != "audio" || info.MIME != "audio/wav" || info.DurationMS != 2000 || info.Width != 0 || info.Height != 0 {
		t.Fatalf("audio: %+v %v", info, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err = s.run(ctx, f, "ffmpeg", []string{"-nostdin", "-re", "-stream_loop", "-1"}, []string{"-f", "null", "-"})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 3*time.Second {
		t.Fatalf("cancellation: %v", err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if err = root.Remove("silent.wav"); err != nil {
		t.Fatalf("process still owns the input: %v", err)
	}
}

func TestAnimatedWebP(t *testing.T) {
	s := ffmpeg(t)
	root := testRoot(t)
	f := fixture(t, s, root, "animation.webp", "-i", "testsrc=size=64x32:r=5:d=1", "-c:v", "libwebp_anim")
	info, err := s.Inspect(t.Context(), f, "unknown")
	if err != nil || info.Kind != "image" || info.MIME != "image/webp" || info.Width != 64 || info.Height != 32 {
		t.Fatalf("WebP: %+v %v", info, err)
	}
	path, _, err := s.Thumbnail(t.Context(), root, f, "animation", info, "small")
	if err != nil || path == "" {
		t.Fatalf("WebP first frame: %v", err)
	}
	if dims := readImage(t, root, path).Bounds().Size(); dims != image.Pt(64, 32) {
		t.Fatal(dims)
	}
}

func TestUnusableVideoAndPlaylist(t *testing.T) {
	s := ffmpeg(t)
	root := testRoot(t)
	f := source(t, root, []byte("\x00\x00\x00\x18ftypmp42"))
	info, err := s.Inspect(t.Context(), f, "broken.mp4")
	if err != nil || info.Kind != "video" || info.DurationMS != 0 {
		t.Fatalf("%+v, %v", info, err)
	}
	if err := s.Prepare(t.Context(), root, f, "broken", info); !errors.Is(err, ErrNoPreview) {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}

	// A playlist masquerading as an upload must not open a separate file.
	other := fixture(t, s, root, "other.wav", "-i", "anullsrc=d=1", "-c:a", "pcm_s16le")
	playlist := source(t, root, []byte("ffconcat version 1.0\nfile '"+filepath.ToSlash(other.Name())+"'\n"))
	info, err = s.Inspect(t.Context(), playlist, "video.mp4")
	if err != nil || info.Kind != "attachment" || Inline(info.MIME) {
		t.Fatalf("unexpected playlist media: %+v, %v", info, err)
	}
}
