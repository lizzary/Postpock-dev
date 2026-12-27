package search

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"postpock/internal/content"
)

// Offset points into the full source. Ranges are half open, relative to
// Text. Both use UTF-16 code units, so clients can use String.slice.
type Highlight struct {
	Text   string  `json:"text"`
	Offset int     `json:"offset"`
	Ranges []Range `json:"ranges"`
}

type Range struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

func highlight(raw string, terms []string, excerpt bool) Highlight {
	var spans []Range
	if len(terms) > 0 {
		spans = matches(content.Normalize(raw), terms, excerpt)
		originalPositions(raw, spans)
	}
	start, end := 0, len(raw)
	if excerpt {
		if len(spans) > 0 {
			start = spans[0].Start
			for i := 0; i < 48 && start > 0; i++ {
				_, size := utf8.DecodeLastRuneInString(raw[:start])
				start -= size
			}
		}
		end = start
		for i := 0; i < 180 && end < len(raw); i++ {
			_, size := utf8.DecodeRuneInString(raw[end:])
			end += size
		}
		if len(spans) > 0 {
			end = max(end, spans[0].End)
		}
	}
	out := Highlight{Text: strings.Clone(raw[start:end]), Offset: units(raw[:start]), Ranges: []Range{}}
	lastByte, lastUnit := start, 0
	for _, span := range spans {
		if span.Start >= end {
			break
		}
		if span.End <= lastByte {
			continue
		}
		leftByte := max(lastByte, span.Start)
		left := lastUnit + units(raw[lastByte:leftByte])
		lastByte = min(span.End, end)
		lastUnit = left + units(raw[leftByte:lastByte])
		out.Ranges = append(out.Ranges, Range{left, lastUnit})
	}
	return out
}

func units(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func matches(text string, terms []string, excerpt bool) []Range {
	var ranges []Range
	// Bound each term's repeats to the first excerpt. This bounds
	// memory even when a common character occurs millions of times.
	limit := len(text)
	for _, term := range terms {
		i := strings.Index(text, term)
		if i < 0 || i >= limit {
			continue
		}
		if excerpt {
			limit = min(limit, i+180*utf8.UTFMax)
		}
		for i >= 0 && i < limit {
			end := i + len(term)
			ranges = append(ranges, Range{i, end})
			if end >= limit {
				break
			}
			i = strings.Index(text[end:limit], term)
			if i >= 0 {
				i += end
			}
		}
	}
	slices.SortFunc(ranges, func(a, b Range) int { return cmp.Compare(a.Start, b.Start) })
	merged := ranges[:0]
	for _, r := range ranges {
		if n := len(merged); n > 0 && merged[n-1].End > r.Start {
			merged[n-1].End = max(merged[n-1].End, r.End)
		} else {
			merged = append(merged, r)
		}
	}
	return merged
}

// Translate normalized byte spans back to the original. A segment may
// consume multiple input runes (e + accent) or expand a single ligature.
// Keep just the running position, never a per-rune map of a large document.
func originalPositions(raw string, spans []Range) {
	var iter norm.Iter
	iter.InitString(norm.NFKC, raw)
	pos, left := 0, 0
	space := false
	for !iter.Done() && len(spans) > 0 {
		start, old := iter.Pos(), pos
		for iter.Pos() == start && !iter.Done() {
			for _, r := range string(iter.Next()) {
				if unicode.IsSpace(r) {
					space = pos != 0
					continue
				}
				if space {
					pos++
					space = false
				}
				pos += utf8.RuneLen(unicode.ToLower(r))
			}
		}
		for len(spans) > 0 && spans[0].Start < pos {
			if spans[0].Start >= old {
				left = start
			}
			if spans[0].End > pos {
				break
			}
			spans[0] = Range{left, iter.Pos()}
			spans = spans[1:]
		}
	}
}
