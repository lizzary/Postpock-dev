package indexing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"postpock/internal/models"
	"postpock/internal/store"
)

type segment struct {
	field int
	file  string // A caption, note or filename belongs to one specific file.
	text  string
	atMS  *int64
}

type chunk struct {
	segment
	hash   string
	vector []byte
}

const (
	maxTokens = 384 - 1 // the driver appends EOS
	overlap   = 48
)

// Keep paragraph breaks in the excerpt. Every separator is exactly one byte,
// including the space to which the tokenizer converts a paragraph break.
func cleanText(text string) string {
	var b strings.Builder
	for line := range strings.SplitSeq(norm.NFC.String(text), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if b.Len() != 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strings.Join(fields, " "))
	}
	return b.String()
}

func (s *Service) split(ctx context.Context, spec models.Spec, text string, visit func(string) error) error {
	text = cleanText(text)
	for text != "" {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Tokenize bounded windows even for multi-megabyte extracted documents.
		end := min(len(text), 4096)
		for end < len(text) && !utf8.RuneStart(text[end]) {
			end--
		}
		ids, err := s.models.Tokens(ctx, spec, text[:end])
		if err != nil {
			return err
		}
		if len(ids) <= maxTokens && end == len(text) {
			return visit(text)
		}
		if len(ids) > maxTokens {
			ids = ids[:maxTokens]
			// A byte-pair token may end in the middle of a UTF-8 rune.
			for {
				prefix, err := s.models.Decode(ctx, spec, ids)
				if err != nil {
					return err
				}
				if len(prefix) > 0 && strings.HasPrefix(strings.ReplaceAll(text[:end], "\n", " "), prefix) && utf8.ValidString(prefix) {
					end = len(prefix)
					break
				}
				if len(ids) <= overlap {
					return errors.New("tokenization lost the source prefix")
				}
				ids = ids[:len(ids)-1]
			}
		}
		// Avoid almost-empty chunks when a new window starts at the previous
		// boundary. Prefer paragraphs over sentences in the usable part.
		cut := strings.LastIndexByte(text[:end], '\n')
		if cut < end/3 {
			cut = strings.LastIndexAny(text[:end], ".!?。！？")
			if cut >= 0 {
				_, n := utf8.DecodeRuneInString(text[cut:])
				cut += n
			}
		}
		if cut >= end/3 && cut > 0 && cut < end {
			shorter, err := s.models.Tokens(ctx, spec, text[:cut])
			if err != nil {
				return err
			}
			if len(shorter) > overlap && len(shorter) <= maxTokens {
				end, ids = cut, shorter
			}
		}
		if err := visit(text[:end]); err != nil {
			return err
		}
		next := end
		for n := min(overlap, len(ids)-1); n > 0; n-- {
			suffix, err := s.models.Decode(ctx, spec, ids[len(ids)-n:])
			if err != nil {
				return err
			}
			if len(suffix) < end && utf8.ValidString(suffix) && strings.HasSuffix(strings.ReplaceAll(text[:end], "\n", " "), suffix) {
				next = end - len(suffix)
				break
			}
		}
		text = strings.TrimSpace(text[next:])
	}
	return nil
}

// The cache belongs to one target and model. Author renames, for example,
// never require embedding the document body again.
func (s *Service) embed(ctx context.Context, spec models.Spec, parts []segment, cache map[string][]byte, loading func()) ([]chunk, error) {
	var chunks []chunk
	for _, part := range parts {
		err := s.split(ctx, spec, part.text, func(text string) error {
			sum := sha256.Sum256([]byte(text))
			hash := hex.EncodeToString(sum[:])
			vector := cache[hash]
			if vector == nil {
				v, err := s.models.Encode(ctx, spec, models.Input{Text: text, Loading: loading})
				if err != nil {
					return err
				}
				vector = store.VectorBytes(v)
				if cache != nil {
					cache[hash] = vector
				}
			}
			chunks = append(chunks, chunk{segment{field: part.field, file: part.file, text: text, atMS: part.atMS}, hash, vector})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return chunks, nil
}
