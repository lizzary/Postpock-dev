package media

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"postpock/internal/host"
)

// The inherited stdin handle is a seekable local file. No filename is
// interpreted by FFmpeg, and neither playlists nor external protocols are
// enabled for the input. This works even when an MP4's index is at the end.
func (s *Service) run(ctx context.Context, f *os.File, tool string, before, after []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	defer f.Seek(0, io.SeekStart)
	args := append([]string{"-v", "error"}, before...)
	args = append(args, "-protocol_whitelist", "fd", "-format_whitelist",
		"mov,mp4,m4a,3gp,3g2,mj2,avi,matroska,webm,asf,flv,mpeg,mpegts,ogg,wav,mp3,flac,aac,aiff",
		"-max_streams", "64", "-threads", "1", "-i", "fd:")
	cmd := exec.CommandContext(ctx, filepath.Join(s.bin, tool+".exe"), append(args, after...)...)
	host.HideWindow(cmd)
	cmd.Stdin = f
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, err
}

func (s *Service) probe(ctx context.Context, f *os.File, header []byte) (Info, bool) {
	out, err := s.run(ctx, f, "ffprobe", []string{
		"-show_entries", "stream=codec_type,width,height:stream_disposition=attached_pic:stream_side_data=rotation:format=format_name,duration",
		"-of", "json",
	}, nil)
	var data struct {
		Streams []struct {
			Type          string `json:"codec_type"`
			Width, Height int
			Disposition   struct {
				Picture int `json:"attached_pic"`
			}
			SideData []struct{ Rotation int } `json:"side_data_list"`
		}
		Format struct {
			Name     string `json:"format_name"`
			Duration string
		}
	}
	if err != nil || json.Unmarshal(out, &data) != nil {
		return Info{}, false
	}
	var info Info
	for _, stream := range data.Streams {
		if stream.Type == "audio" {
			info.Kind = "audio"
		}
		if stream.Type != "video" || stream.Disposition.Picture != 0 || stream.Width <= 0 || stream.Height <= 0 {
			continue
		}
		info.Kind, info.Width, info.Height = "video", stream.Width, stream.Height
		for _, d := range stream.SideData {
			if d.Rotation%180 != 0 {
				info.Width, info.Height = info.Height, info.Width
			}
		}
		break
	}
	if info.Kind == "" {
		return Info{}, false
	}
	if duration, err := strconv.ParseFloat(data.Format.Duration, 64); err == nil && duration > 0 && duration < math.MaxInt64/1000 {
		info.DurationMS = int64(math.Round(duration * 1000))
	}
	format, _, _ := strings.Cut(data.Format.Name, ",")
	switch format {
	case "mov":
		format = "mp4"
		if info.Kind == "video" && len(header) >= 12 && string(header[8:12]) == "qt  " {
			format = "quicktime"
		}
	case "avi":
		format = "x-msvideo"
	case "matroska":
		format = "x-matroska"
		if bytes.Contains(header, []byte("webm")) {
			format = "webm"
		}
	case "mp3":
		format = "mpeg"
	case "mpegts":
		format = "mp2t"
	case "asf":
		format = "x-ms-asf"
	case "flv":
		format = "x-flv"
	}
	info.MIME = info.Kind + "/" + format
	return info, true
}

func (s *Service) frame(ctx context.Context, f *os.File, info Info) (image.Image, error) {
	data, err := s.framePNG(ctx, f, info, nil)
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(data))
}

// VideoFrame returns the bounded PNG for the image model and, for a timed
// note, a small JPEG of that same frame. A nil time selects the cover.
func (s *Service) VideoFrame(ctx context.Context, f *os.File, info Info, atMS *int64) (frame, thumbnail []byte, err error) {
	frame, err = s.framePNG(ctx, f, info, atMS)
	if err != nil || atMS == nil {
		return frame, nil, err
	}
	img, err := png.Decode(bytes.NewReader(frame))
	if err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	if err := encodePreview(&out, picture{src: img}.resize(sizes["small"]), "image/jpeg"); err != nil {
		return nil, nil, err
	}
	return frame, out.Bytes(), ctx.Err()
}

func (s *Service) framePNG(ctx context.Context, f *os.File, info Info, atMS *int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Discard black frames before the thumbnail filter compares histograms.
	// Scale first, so its frame buffer stays small even for 4K input.
	const scale = "scale='min(iw,1600)':'min(ih,1600)':force_original_aspect_ratio=decrease"
	const representative = scale + ",blackframe=amount=0:threshold=32,metadata=select:key=lavfi.blackframe.pblack:value=98:function=less,thumbnail=n=20"
	extract := func(start, filter string) ([]byte, error) {
		input := []string{"-nostdin", "-ss", start, "-t", "3", "-max_pixels", "200000000"}
		if atMS != nil {
			input = append(input, "-noaccurate_seek", "-copyts", "-start_at_zero")
		}
		return s.run(ctx, f, "ffmpeg", input, []string{
			"-map", "0:V:0", "-filter_threads", "1", "-vf", filter, "-frames:v", "1",
			"-threads", "1", "-c:v", "png", "-f", "image2pipe", "pipe:1",
		})
	}
	var out []byte
	var err error
	if atMS == nil {
		out, err = extract(strconv.FormatFloat(float64(info.DurationMS)/10000, 'f', 3, 64), representative)
		if err == nil && len(out) == 0 {
			// The seek or black-frame filter can discard every frame of a short or dark clip.
			out, err = extract("0", scale)
		}
	} else {
		ms := *atMS
		if ms < 0 || ms > math.MaxInt64/1000 || info.DurationMS > 0 && ms > info.DurationMS {
			return nil, ErrNoPreview
		}
		// Some containers (e.g. AVI) round seeks to whole frames. Seek a
		// second early and shift the original timestamps at microsecond
		// precision. Rounding up then selects the last frame at or before
		// the note. Extend the last frame so the end position is valid too.
		start := strconv.FormatInt(max(0, ms-1000), 10) + "ms"
		filter := "tpad=stop_mode=clone:stop_duration=1,settb=AVTB,setpts=PTS-" + strconv.FormatInt(ms*1000, 10) + "," +
			"fps=1:start_time=0:round=up:eof_action=pass," + scale
		out, err = extract(start, filter)
	}
	if err != nil || len(out) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrNoPreview
	}
	return out, nil
}
