package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	_ "image/gif"
	"io"
	"math"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	"golang.org/x/image/tiff"
	"golang.org/x/image/webp"
)

type picture struct {
	src         image.Image
	orientation int
	format      string
}

func (p picture) info() Info {
	w, h := p.src.Bounds().Dx(), p.src.Bounds().Dy()
	if p.orientation >= 5 {
		w, h = h, w
	}
	return Info{Kind: "image", MIME: "image/" + p.format, Width: w, Height: h}
}

type imageSource struct {
	ctx context.Context
	io.ReaderAt
}

func (r imageSource) ReadAt(buf []byte, off int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.ReaderAt.ReadAt(buf, off)
}

func isTIFF(b []byte) bool {
	return len(b) >= 4 && (string(b[:4]) == "II*\x00" || string(b[:4]) == "MM\x00*")
}

func decodeImage(ctx context.Context, f io.ReaderAt) (picture, error) {
	r := imageSource{ctx, f}
	reader := io.NewSectionReader(r, 0, math.MaxInt64)
	var magic [4]byte
	if _, err := r.ReadAt(magic[:], 0); err != nil {
		return picture{}, err
	}
	var config image.Config
	var p picture
	var err error
	// Keep ReaderAt for TIFF so seeking to an IFD doesn't buffer the file.
	if isTIFF(magic[:]) {
		config, err = tiff.DecodeConfig(reader)
		p.format = "tiff"
	} else {
		config, p.format, err = image.DecodeConfig(reader)
	}
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 200_000_000/config.Height {
		return picture{}, ErrNoPreview
	}
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return picture{}, err
	}
	meta := metadata(r, p.format)
	p.orientation = meta.orientation
	switch {
	case p.format == "tiff":
		p.src, err = tiff.Decode(reader)
	case p.format == "webp" && meta.frameOffset != 0:
		p.src, err = firstWebPFrame(r, config, meta)
	default:
		p.src, _, err = image.Decode(reader)
	}
	if err != nil {
		return picture{}, err
	}
	return p, nil
}

// Read only metadata headers, skipping the compressed image data. Limit the
// number of chunks inspected on malformed or very highly fragmented files.
type imageMetadata struct {
	orientation            int
	animated               bool
	frameOffset, frameSize int64
}

func metadata(r io.ReaderAt, format string) imageMetadata {
	var m imageMetadata
	var off int64
	switch format {
	case "tiff":
		m.orientation = orientation(r)
		return m
	case "jpeg":
		off = 2
	case "png":
		off = 8
	case "webp":
		off = 12
	default:
		return m
	}
	var b [12]byte
	for range 512 {
		if _, err := r.ReadAt(b[:], off); err != nil {
			break
		}
		switch format {
		case "jpeg":
			if b[0] != 0xff || b[1] == 0xda || b[1] == 0xd9 {
				return m
			}
			size := int64(binary.BigEndian.Uint16(b[2:]))
			if b[1] == 0xe1 && size >= 8 && string(b[4:10]) == "Exif\x00\x00" {
				m.orientation = orientation(io.NewSectionReader(r, off+10, size-8))
				return m
			}
			off += 2 + size
		case "png":
			size := int64(binary.BigEndian.Uint32(b[:]))
			switch string(b[4:8]) {
			case "eXIf":
				m.orientation = orientation(io.NewSectionReader(r, off+8, size))
			case "acTL":
				m.animated = true
			case "IEND":
				return m
			}
			off += 12 + size
		case "webp":
			size := int64(binary.LittleEndian.Uint32(b[4:]))
			switch string(b[:4]) {
			case "EXIF":
				m.orientation = orientation(io.NewSectionReader(r, off+8, size))
			case "ANMF":
				if !m.animated {
					m.animated, m.frameOffset, m.frameSize = true, off+8, size
				}
			}
			off += 8 + size + size%2
		}
	}
	return m
}

// Only the orientation SHORT in the first TIFF directory is needed.
func orientation(r io.ReaderAt) int {
	var b [12]byte
	if _, err := r.ReadAt(b[:8], 0); err != nil || !isTIFF(b[:]) {
		return 0
	}
	var order binary.ByteOrder = binary.BigEndian
	if b[0] == 'I' {
		order = binary.LittleEndian
	}
	off := int64(order.Uint32(b[4:]))
	if _, err := r.ReadAt(b[:2], off); err != nil {
		return 0
	}
	count := int(order.Uint16(b[:]))
	for i := 0; i < min(count, 512); i++ {
		if _, err := r.ReadAt(b[:], off+2+int64(i)*12); err != nil {
			break
		}
		if order.Uint16(b[:]) == 0x112 && order.Uint16(b[2:]) == 3 && order.Uint32(b[4:]) == 1 {
			if v := order.Uint16(b[8:]); v >= 1 && v <= 8 {
				return int(v)
			}
		}
	}
	return 0
}

// ANMF contains a small header followed by the static WebP chunks of that
// frame. Rewrap just those chunks for x/image, without reading later frames.
func firstWebPFrame(r io.ReaderAt, config image.Config, m imageMetadata) (image.Image, error) {
	var frame [20]byte
	if m.frameSize < 20 || m.frameSize > math.MaxUint32-6 {
		return nil, ErrNoPreview
	}
	if _, err := r.ReadAt(frame[:], m.frameOffset); err != nil {
		return nil, err
	}
	u24 := func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
	x, y := 2*u24(frame[:]), 2*u24(frame[3:])
	w, h := 1+u24(frame[6:]), 1+u24(frame[9:])
	if x+w > config.Width || y+h > config.Height {
		return nil, ErrNoPreview
	}
	header := make([]byte, 30)
	copy(header, "RIFF\x00\x00\x00\x00WEBPVP8X\x0a")
	binary.LittleEndian.PutUint32(header[4:], uint32(m.frameSize+6))
	if string(frame[16:20]) == "ALPH" {
		header[20] = 16
	}
	copy(header[24:], frame[6:12])
	img, err := webp.Decode(io.MultiReader(bytes.NewReader(header), io.NewSectionReader(r, m.frameOffset+16, m.frameSize-16)))
	if err != nil {
		return nil, err
	}
	if w == config.Width && h == config.Height {
		return img, nil
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, config.Width, config.Height))
	draw.Draw(canvas, image.Rect(x, y, x+w, y+h), img, image.Point{}, draw.Src)
	return canvas, nil
}

// DecodeOriented exposes the full first frame for models with their own
// resampling rules. Map EXIF coordinates on demand to avoid a second full
// image and preserve the RGB components of transparent pixels.
func DecodeOriented(ctx context.Context, src io.ReaderAt) (image.Image, error) {
	p, err := decodeImage(ctx, src)
	if err != nil {
		return nil, err
	}
	if p.orientation < 2 {
		return p.src, ctx.Err()
	}
	return orientedImage{p.src, p.orientation}, ctx.Err()
}

type orientedImage struct {
	image.Image
	orientation int
}

func (im orientedImage) Bounds() image.Rectangle {
	size := im.Image.Bounds().Size()
	if im.orientation >= 5 {
		size.X, size.Y = size.Y, size.X
	}
	return image.Rectangle{Max: size}
}

func (im orientedImage) At(x, y int) color.Color {
	b := im.Image.Bounds()
	if im.orientation >= 5 {
		x, y = y, x
	}
	switch im.orientation {
	case 2, 3, 7, 8:
		x = b.Dx() - 1 - x
	}
	switch im.orientation {
	case 3, 4, 6, 7:
		y = b.Dy() - 1 - y
	}
	return im.Image.At(b.Min.X+x, b.Min.Y+y)
}

// DecodeForModel uses the same first frame, EXIF orientation and decode limits
// as previews, but stretches to a square and composites transparency on black.
func DecodeForModel(ctx context.Context, src io.ReaderAt, edge int, scaler draw.Scaler) (*image.RGBA, error) {
	p, err := decodeImage(ctx, src)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, edge, edge))
	draw.Draw(dst, dst.Bounds(), image.Black, image.Point{}, draw.Src)
	// draw's convolution kernels allocate one RGBA float64 row per source
	// row plus the coefficient tables. Tall comic strips can have few pixels
	// but require gigabytes of scratch space. Keep the full picture in view.
	b := p.src.Bounds()
	if 32*edge*b.Dy()+64*(b.Dx()+b.Dy()) > 512<<20 {
		scaler = draw.ApproxBiLinear
	}
	scaler.Scale(dst, dst.Bounds(), p.src, p.src.Bounds(), draw.Over, nil)
	return p.orient(dst), ctx.Err()
}

func (p picture) resize(edge int) *image.RGBA {
	bounds := p.src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if max(w, h) > edge {
		n := max(w, h)
		w, h = max(1, (w*edge+n/2)/n), max(1, (h*edge+n/2)/n)
	}
	scaled := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), p.src, bounds, draw.Src, nil)
	return p.orient(scaled)
}

// Rotate after resizing, so even a large source needs just a thumbnail-sized
// second buffer for EXIF reflection and rotation.
func (p picture) orient(scaled *image.RGBA) *image.RGBA {
	if p.orientation < 2 {
		return scaled
	}
	view := orientedImage{scaled, p.orientation}
	dest := image.NewRGBA(view.Bounds())
	draw.Draw(dest, dest.Bounds(), view, image.Point{}, draw.Src)
	return dest
}
