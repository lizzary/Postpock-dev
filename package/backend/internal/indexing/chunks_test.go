package indexing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"postpock/internal/engine"
	"postpock/internal/models"
)

type cpuTokenizer struct {
	*fakeProvider
	e    *engine.Engine
	spec engine.Spec
}

func (c *cpuTokenizer) Tokens(ctx context.Context, _ models.Spec, text string) ([]int, error) {
	return c.e.Tokens(ctx, c.spec, text)
}

func (c *cpuTokenizer) Decode(ctx context.Context, _ models.Spec, ids []int) (string, error) {
	return c.e.Decode(ctx, c.spec, ids)
}

func TestQwenChunkRoundTrip(t *testing.T) {
	dir := os.Getenv("POSTPOCK_MODELS")
	if dir == "" {
		t.Skip("set POSTPOCK_MODELS for offline acceptance")
	}
	tok := &cpuTokenizer{e: engine.New("", 2, nil), spec: engine.Spec{ID: "qwen3_06b_int8", Kind: "text", Dir: filepath.Join(dir, "qwen3-embedding-0.6b-int8"), Dimension: 1024}}
	defer tok.e.Close()
	s := Service{models: tok}
	for _, sample := range []string{
		"初雪🍁 的  夜晚\n夕焼け、また明日。한글 테스트.\t中文 cafe\u0301  autumn music ",
		"😼𠮷㌕😶‍🌫️ ",
		"这是一个没有分隔符的文本",
		"one two three four five six seven eight. ",
	} {
		text := strings.Repeat(sample, 240)
		var built string
		chunks := 0
		err := s.split(t.Context(), models.Spec{}, text, func(part string) error {
			ids, err := tok.Tokens(t.Context(), models.Spec{}, part)
			check(t, err)
			if len(ids) == 0 || len(ids) > maxTokens || !utf8.ValidString(part) {
				t.Fatalf("chunk %d: %d tokens, valid=%t", chunks, len(ids), utf8.ValidString(part))
			}
			if chunks > 0 {
				// Verify an actual overlap and reconstruct the source from the
				// excerpts, accounting for repeated passages with identical suffixes.
				prev, err := tok.Tokens(t.Context(), models.Spec{}, built)
				check(t, err)
				shared := ""
				for n := min(overlap, len(prev)); n > 0; n-- {
					suffix, err := tok.Decode(t.Context(), models.Spec{}, prev[len(prev)-n:])
					check(t, err)
					suffix = strings.TrimSpace(suffix)
					if suffix != "" && strings.HasPrefix(strings.ReplaceAll(part, "\n", " "), suffix) && strings.HasSuffix(strings.ReplaceAll(built, "\n", " "), suffix) {
						shared = suffix
						break
					}
				}
				if shared == "" {
					t.Fatalf("missing overlap in chunk %d", chunks)
				}
				part = part[len(shared):]
			}
			built += part
			chunks++
			return nil
		})
		check(t, err)
		if chunks < 2 || built != cleanText(text) {
			t.Fatalf("round trip: %d chunks, %d bytes vs %d", chunks, len(built), len(cleanText(text)))
		}
	}
}
