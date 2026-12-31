package engine

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"math"
	"os"
	"strings"

	"github.com/gomlx/go-huggingface/tokenizers/api"
	"github.com/gomlx/go-huggingface/tokenizers/hftokenizer"
)

const (
	fgPatch       = 16
	fgPatchValues = fgPatch * fgPatch * 3
)

func (s Spec) fgclip2() bool { return strings.HasPrefix(s.ID, "fgclip2_") }

func fgTokenizer(cfg *api.Config, path string) (*hftokenizer.Tokenizer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var parsed hftokenizer.TokenizerJSON
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, err
	}
	// A null pre-tokenizer means no splitting in Gemma. The Go library
	// defaults to Fields instead, losing tabs and ideographic spaces.
	if parsed.PreTokenizer == nil {
		parsed.PreTokenizer = &hftokenizer.PreTokenizer{Type: "Sequence"}
	}
	return hftokenizer.NewFromStruct(cfg, &parsed)
}

func (t *tokenizer) fgCaption(text string) []int64 {
	tokens := t.Encode(strings.ToLower(prefix(strings.TrimSpace(text), 196)))
	// The exported text graph selects its head by the padded input length.
	// EOS counts toward that length even when the caption is truncated.
	length := 64
	if len(tokens)+1 > length {
		length = 196
	}
	tokens = tokens[:min(len(tokens), length-1)]
	ids := make([]int64, length)
	for i, id := range tokens {
		ids[i] = int64(id)
	}
	ids[len(tokens)] = int64(t.eos)
	for i := len(tokens) + 1; i < length; i++ {
		ids[i] = int64(t.pad)
	}
	return ids
}

func fgGrid(width, height int) (rows, cols, budget int) {
	count := (width / fgPatch) * (height / fgPatch)
	// Use at least 256 slots for both indexing and queries. The export's
	// 128-patch grid gives poor matches between thumbnails and originals.
	budget = 1024
	for _, n := range [...]int{256, 576, 784} {
		if count <= n {
			budget = n
			break
		}
	}
	// Match the export's patch_grid search, including its cap for tiny
	// inputs. Round each side up before testing the budget.
	grid := func(scale float64) (int, int) {
		return max(1, int(math.Ceil(float64(height)*scale/fgPatch))),
			max(1, int(math.Ceil(float64(width)*scale/fgPatch)))
	}
	low, high := 0.000001, 100.0
	for high-low >= 0.00001 {
		mid := (low + high) * 0.5
		h, w := grid(mid)
		if h*w <= budget {
			low = mid
		} else {
			high = mid
		}
	}
	rows, cols = grid(low)
	return rows, cols, budget
}

// Each output pixel samples a triangle centered on the half-pixel grid.
// Widen the filter for downsampling. Keep only its parameters so that
// even a very long, narrow source needs bounded scratch space.
type fgFilter struct {
	first, end                 int
	center, inverseRadius, sum float32
}

func (f fgFilter) weight(i int) float32 {
	d := (float32(i) - f.center + 0.5) * f.inverseRadius
	return max(0, 1-float32(math.Abs(float64(d))))
}

func fgAxis(size, length int) []fgFilter {
	scale := float32(size) / float32(length)
	radius := max(1, scale)
	filters := make([]fgFilter, length)
	for i := range filters {
		center := (float32(i) + 0.5) * scale
		f := fgFilter{
			first:  max(0, int(center-radius+0.5)),
			end:    min(size, int(center+radius+0.5)),
			center: center, inverseRadius: 1 / radius,
		}
		for j := f.first; j < f.end; j++ {
			f.sum += f.weight(j)
		}
		filters[i] = f
	}
	return filters
}

// Avoid boxing each sample as a color.Color in the common JPEG, PNG and
// WebP paths. Inputs with straight alpha retain their original RGB.
func fgRGB(src image.Image, x, y int) (uint8, uint8, uint8) {
	switch im := src.(type) {
	case *image.YCbCr:
		c := im.YCbCrAt(x, y)
		return color.YCbCrToRGB(c.Y, c.Cb, c.Cr)
	case *image.NRGBA:
		c := im.NRGBAAt(x, y)
		return c.R, c.G, c.B
	case *image.RGBA:
		if c := im.RGBAAt(x, y); c.A == 255 {
			return c.R, c.G, c.B
		}
	case *image.Gray:
		v := im.GrayAt(x, y).Y
		return v, v, v
	}
	c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
	return c.R, c.G, c.B
}

func fgPatches(ctx context.Context, src image.Image) (feed, error) {
	b := src.Bounds()
	rows, cols, budget := fgGrid(b.Dx(), b.Dy())
	f := feed{
		Pixels:        make([]float32, budget*fgPatchValues),
		PatchMask:     make([]int32, budget),
		SpatialShapes: []int64{int64(rows), int64(cols)},
	}
	for i := range rows * cols {
		f.PatchMask[i] = 1
	}

	// Filter horizontally once per source row, then add its contribution
	// directly to each affected patch. The graph expects patch-major RGB,
	// with channels interleaved inside each 16 x 16 tile.
	horizontal := fgAxis(b.Dx(), cols*fgPatch)
	vertical := fgAxis(b.Dy(), rows*fgPatch)
	line := make([]float32, cols*fgPatch*3)
	first := 0
	for y := range b.Dy() {
		if err := ctx.Err(); err != nil {
			return feed{}, err
		}
		clear(line)
		for x, filter := range horizontal {
			for i := filter.first; i < filter.end; i++ {
				w := filter.weight(i) / filter.sum
				r, g, blue := fgRGB(src, b.Min.X+i, b.Min.Y+y)
				line[3*x] += w * float32(r)
				line[3*x+1] += w * float32(g)
				line[3*x+2] += w * float32(blue)
			}
		}
		for first < len(vertical) && vertical[first].end <= y {
			first++
		}
		for j := first; j < len(vertical) && vertical[j].first <= y; j++ {
			w := vertical[j].weight(y) / vertical[j].sum
			for col := range cols {
				start := (j/fgPatch*cols+col)*fgPatchValues + j%fgPatch*fgPatch*3
				for k, value := range line[col*fgPatch*3 : (col+1)*fgPatch*3] {
					f.Pixels[start+k] += w * value
				}
			}
		}
	}
	// Round only after both passes. Padding must stay zero after normalization.
	for i, v := range f.Pixels[:rows*cols*fgPatchValues] {
		f.Pixels[i] = (float32(math.RoundToEven(float64(v))) - 127.5) / 127.5
	}
	return f, nil
}
