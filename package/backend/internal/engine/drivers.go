package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/gomlx/go-huggingface/tokenizers/api"
	"github.com/gomlx/go-huggingface/tokenizers/hftokenizer"
	"golang.org/x/image/draw"

	"postpock/internal/media"
)

type tokenizer struct {
	*hftokenizer.Tokenizer
	pad, eos int
}

func openTokenizer(spec Spec) (*tokenizer, error) {
	path := "tokenizer.json"
	if spec.ID == "siglip2_large" {
		path = "textual/tokenizer.json"
	}
	cfg := &api.Config{}
	if spec.Kind == "text" {
		cfg.EosToken.Content = "<|endoftext|>"
		cfg.PadToken = cfg.EosToken
	} else {
		cfg.EosToken.Content = "<eos>"
		cfg.PadToken.Content = "<pad>"
	}
	path = filepath.Join(spec.Dir, path)
	var t *hftokenizer.Tokenizer
	var err error
	if spec.fgclip2() {
		t, err = fgTokenizer(cfg, path)
	} else {
		t, err = hftokenizer.NewFromFile(cfg, path)
	}
	if err != nil {
		return nil, err
	}
	// The installed exports have different post-processors. Append the end
	// marker exactly once ourselves after any truncation.
	if err := t.With(api.EncodeOptions{AddSpecialTokens: false}); err != nil {
		return nil, err
	}
	pad, err := t.SpecialTokenID(api.TokPad)
	if err != nil {
		return nil, err
	}
	eos, err := t.SpecialTokenID(api.TokEndOfSentence)
	if err != nil {
		return nil, err
	}
	return &tokenizer{Tokenizer: t, pad: pad, eos: eos}, nil
}

func (m *model) open(ctx context.Context, threads int, cuda bool) error {
	open := func(name string, names ...string) (*graph, error) {
		return openGraph(ctx, filepath.Join(m.Dir, name), threads, cuda, m.ID, names...)
	}
	var err error
	switch m.ID {
	case "qwen3_06b_int8", "qwen3_4b_int8":
		m.text, err = open("model_int8.onnx", "last_hidden_state")
	case "qwen3_06b":
		m.text, err = open("onnx/model_fp16.onnx", "last_hidden_state")
	case "qwen3_4b":
		m.text, err = open("model.onnx", "last_hidden_state")
	case "siglip2_224":
		m.text, err = open("onnx/model_fp16.onnx", "text_embeds", "image_embeds")
		m.vision = m.text
	case "fgclip2_base", "fgclip2_large", "fgclip2_so400m":
		m.vision, err = open("onnx/vision_model.onnx", "image_embeds")
		if err == nil {
			m.text, err = open("onnx/text_model.onnx", "text_embeds")
		}
	case "siglip2_base", "siglip2_large":
		text, vision, out := "onnx/text_model.onnx", "onnx/vision_model.onnx", "pooler_output"
		if m.ID == "siglip2_large" {
			text, vision, out = "textual/model.onnx", "visual/model.onnx", "embedding"
		}
		m.vision, err = open(vision, out)
		if err == nil {
			m.text, err = open(text, out)
		}
	default:
		return fmt.Errorf("unknown model %s", m.ID)
	}
	if err != nil {
		m.close()
	}
	return err
}

func (m *model) close() {
	if m.worker != nil {
		m.worker.close()
		m.worker = nil
	}
	if m.text != nil {
		_ = m.text.session.Destroy()
	}
	if m.vision != nil && m.vision != m.text {
		_ = m.vision.session.Destroy()
	}
	m.text, m.vision = nil, nil
}

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// Avoid tokenizing a multi-megabyte search string when only the first
// window can be used. The longest token in these vocabularies spans at
// most 128 input bytes. Leave room for a merge beyond the window as well.
func prefix(text string, limit int) string {
	end := 128 * (limit + 1)
	if len(text) <= end {
		return text
	}
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}

const instruction = "Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery:"

func (m *model) qwen(ctx context.Context, inputs []Input, dimensions int) ([][]float32, error) {
	rows := make([][]int, len(inputs))
	for i, in := range inputs {
		text := collapse(in.Text)
		if in.Query {
			text = instruction + text
		}
		ids := m.tokens.Encode(prefix(text, 384))
		rows[i] = append(ids[:min(len(ids), 383)], m.tokens.eos)
	}
	return m.run(ctx, leftPad(rows, m.tokens.pad), false, 0, dimensions)
}

func leftPad(rows [][]int, pad int) feed {
	width := 0
	for _, r := range rows {
		width = max(width, len(r))
	}
	size := len(rows) * width
	f := feed{Batch: len(rows), Length: width, IDs: make([]int64, size), Mask: make([]int64, size), Positions: make([]int64, size)}
	for i, row := range rows {
		start := (i+1)*width - len(row)
		for j := i * width; j < start; j++ {
			f.IDs[j] = int64(pad)
		}
		for j, id := range row {
			f.IDs[start+j] = int64(id)
			f.Mask[start+j] = 1
			f.Positions[start+j] = int64(j)
		}
	}
	return f
}

func (s Spec) edge() int {
	if s.ID == "siglip2_224" {
		return 224
	}
	return 256
}

func (e *Engine) imageFeed(ctx context.Context, spec Spec, src io.Reader) (feed, error) {
	r, ok := src.(io.ReaderAt)
	if !ok || spec.Kind != "image" {
		return feed{}, errors.New("expected a seekable source for image embedding")
	}
	release, err := e.queue.Compute(ctx)
	if err != nil {
		return feed{}, err
	}
	defer release()
	if spec.fgclip2() {
		pic, err := media.DecodeOriented(ctx, r)
		if err != nil {
			return feed{}, fmt.Errorf("decode embedding image: %w", err)
		}
		return fgPatches(ctx, pic)
	}
	scaler := draw.BiLinear
	if spec.ID == "siglip2_large" {
		scaler = draw.CatmullRom
	}
	pic, err := media.DecodeForModel(ctx, r, spec.edge(), scaler)
	if err != nil {
		return feed{}, fmt.Errorf("decode embedding image: %w", err)
	}
	area := spec.edge() * spec.edge()
	out := make([]float32, area*3)
	for c := range 3 {
		for i := range area {
			out[c*area+i] = (float32(pic.Pix[i*4+c])/255 - 0.5) / 0.5
		}
	}
	return feed{Edge: spec.edge(), Pixels: out}, nil
}

func (m *model) imageEmbedding(ctx context.Context, text string, f feed) ([]float32, error) {
	output := 0
	vision := f.Pixels != nil
	f.Batch = 1
	if !vision {
		if m.fgclip2() {
			f.IDs = m.tokens.fgCaption(text)
		} else {
			f.IDs, f.Mask = m.tokens.caption(text, m.ID == "siglip2_large")
		}
		f.Length = len(f.IDs)
	}
	if m.ID == "siglip2_224" {
		// The joint graph also needs inputs for its unused branch.
		if vision {
			output = 1
			f.IDs, f.Length = []int64{int64(m.tokens.eos)}, 1
		} else {
			f.Edge = m.edge()
			f.Pixels = make([]float32, 3*f.Edge*f.Edge)
		}
	}
	v, err := m.run(ctx, f, vision, output, m.Dimension)
	if err != nil {
		return nil, err
	}
	return v[0], nil
}

func (t *tokenizer) caption(text string, large bool) ([]int64, []int64) {
	text = strings.ToLower(text)
	if large {
		text = strings.Map(func(r rune) rune {
			if r >= '!' && r <= '/' || r >= ':' && r <= '@' || r >= '[' && r <= '`' || r >= '{' && r <= '~' {
				return -1
			}
			return r
		}, collapse(text))
	}
	tokens := t.Encode(prefix(text, 64))
	tokens = append(tokens[:min(len(tokens), 63)], t.eos)
	ids, mask := make([]int64, 64), make([]int64, 64)
	for i := range ids {
		ids[i] = int64(t.pad)
		if i < len(tokens) {
			ids[i], mask[i] = int64(tokens[i]), 1
		}
	}
	return ids, mask
}
