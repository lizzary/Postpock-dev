// Package media identifies uploads and builds disposable previews from local files.
package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sync/singleflight"
)

type Service struct {
	bin      string
	previews singleflight.Group
}

func New(programDir string) *Service {
	return &Service{bin: filepath.Join(programDir, "dependence", "ffmpeg")}
}

type Info struct {
	Kind       string `json:"kind"`
	MIME       string `json:"mime"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	DurationMS int64  `json:"durationMs,omitempty"`
}

// Category groups extensions for browsing and statistics. Only Inspect can
// promote a file to a playable or displayable media type.
func Category(extension string) string {
	switch strings.ToLower(strings.TrimPrefix(extension, ".")) {
	case "jpg", "jpeg", "jpe", "jfif", "png", "apng", "gif", "bmp", "tiff", "tif", "webp", "avif", "heic", "heif", "svg", "ico":
		return "image"
	case "mp4", "m4v", "mov", "mkv", "webm", "avi", "mpeg", "mpg", "wmv", "flv", "3gp", "ts", "m2ts", "ogv":
		return "video"
	case "mp3", "m4a", "ogg", "oga", "opus", "wav", "flac", "aac", "wma", "aif", "aiff":
		return "audio"
	case "psd", "psb", "ai", "clip", "sai", "sai2", "kra", "xcf", "blend", "aep", "prproj", "csp", "procreate":
		return "project"
	case "txt", "md", "pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "odt", "html", "htm", "epub", "rtf", "csv":
		return "document"
	case "zip", "rar", "7z", "tar", "gz", "tgz", "bz2", "xz", "zst", "lz4":
		return "archive"
	}
	return "other"
}

func Inline(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp",
		"video/mp4", "video/quicktime", "video/webm", "video/x-matroska", "video/x-msvideo", "video/ogg", "video/mpeg",
		"audio/mpeg", "audio/mp4", "audio/ogg", "audio/wav", "audio/flac", "audio/aac", "audio/webm":
		return true
	}
	return false
}

// Inspect verifies the entire first image before accepting it. A successful
// DecodeConfig alone would allow truncated images into profile and cover slots.
func (s *Service) Inspect(ctx context.Context, f *os.File, filename string) (Info, error) {
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	var header [512]byte
	n, err := f.ReadAt(header[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return Info{}, err
	}
	b := header[:n]
	mime := http.DetectContentType(b)
	attachment := Info{Kind: "attachment", MIME: "application/octet-stream"}
	if strings.HasPrefix(mime, "image/") || isTIFF(b) {
		p, err := decodeImage(ctx, f)
		if err != nil {
			return attachment, ctx.Err()
		}
		return p.info(), ctx.Err()
	}
	if isMP4(b) {
		switch string(b[8:12]) {
		case "avif", "avis", "heic", "heix", "hevc", "hevx", "mif1", "msf1":
			return attachment, nil
		}
	}
	// A damaged video may still carry a recognizable container header.
	// Failed probes must never make an upload fail.
	kind := Category(filepath.Ext(filename))
	container := signature(b)
	if container.MIME != "" || kind == "audio" || kind == "video" {
		if info, ok := s.probe(ctx, f, b); ok {
			return info, ctx.Err()
		}
		if container.MIME != "" {
			return container, ctx.Err()
		}
	}
	if !strings.HasPrefix(mime, "audio/") && !strings.HasPrefix(mime, "video/") {
		attachment.MIME = mime
	}
	return attachment, ctx.Err()
}

func isMP4(b []byte) bool {
	if len(b) < 12 || string(b[4:8]) != "ftyp" {
		return false
	}
	size := binary.BigEndian.Uint32(b[:4])
	return size >= 12 && size <= 1<<20 && size%4 == 0
}

func signature(b []byte) Info {
	var mime string
	switch {
	case isMP4(b):
		switch string(b[8:12]) {
		case "qt  ":
			mime = "video/quicktime"
		case "M4A ", "M4B ":
			mime = "audio/mp4"
		default:
			mime = "video/mp4"
		}
	case len(b) >= 12 && string(b[:4]) == "RIFF":
		switch string(b[8:12]) {
		case "AVI ":
			mime = "video/x-msvideo"
		case "WAVE":
			mime = "audio/wav"
		}
	case bytes.HasPrefix(b, []byte{0x1a, 0x45, 0xdf, 0xa3}):
		mime = "video/x-matroska"
		if bytes.Contains(b, []byte("webm")) {
			mime = "video/webm"
		}
	case bytes.HasPrefix(b, []byte("fLaC")):
		mime = "audio/flac"
	case bytes.HasPrefix(b, []byte("OggS")):
		mime = "audio/ogg"
	case bytes.HasPrefix(b, []byte("ID3")):
		mime = "audio/mpeg"
	case len(b) >= 2 && b[0] == 0xff && b[1]&0xe0 == 0xe0:
		mime = "audio/mpeg"
		if b[1]&0xf6 == 0xf0 {
			mime = "audio/aac"
		}
	}
	kind, _, _ := strings.Cut(mime, "/")
	return Info{Kind: kind, MIME: mime}
}
