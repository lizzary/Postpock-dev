package fanbox

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"postpock/internal/connector/internal/site"
	"postpock/internal/content"
)

func safeLink(raw string) *content.Link {
	if strings.Contains(raw, "\\") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return nil
	}
	switch u.Scheme {
	case "http", "https":
		if u.Hostname() == "" {
			return nil
		}
	case "mailto":
		if u.Opaque == "" {
			return nil
		}
	default:
		return nil
	}
	l := &content.Link{URL: raw}
	if id, ok := (Platform{}).PostID(raw); ok {
		l.PlatformID, l.RemoteID = "fanbox", id
	}
	return l
}

var webURL = regexp.MustCompile(`https?://[^\s<>"。！？，、（）]+`)

func plainText(text string) []content.Run {
	var runs []content.Run
	pos := 0
	for _, loc := range webURL.FindAllStringIndex(text, -1) {
		target := strings.TrimRight(text[loc[0]:loc[1]], ".,!?")
		link := safeLink(target)
		if link == nil {
			continue
		}
		if pos < loc[0] {
			runs = append(runs, content.Run{Text: text[pos:loc[0]]})
		}
		runs = append(runs, content.Run{Text: target, Link: link})
		pos = loc[0] + len(target)
	}
	if pos < len(text) {
		runs = append(runs, content.Run{Text: text[pos:]})
	}
	return runs
}

type span struct {
	Type, URL      string
	Offset, Length int
}

// Fanbox offsets are measured in JavaScript UTF-16 units. Split at both
// types of boundaries so a link can overlap only part of a bold span.
func (part block) runs() ([]content.Run, error) {
	if len(part.Styles)+len(part.Links) == 0 {
		return plainText(part.Text), nil
	}
	type edge struct {
		at   int
		bold int
		link *content.Link
	}
	var edges []edge
	for _, s := range part.Styles {
		if !strings.EqualFold(s.Type, "bold") || s.Length == 0 {
			continue
		}
		edges = append(edges, edge{at: s.Offset, bold: 1}, edge{at: s.Offset + s.Length, bold: -1})
	}
	for _, s := range part.Links {
		if link := safeLink(s.URL); link != nil && s.Length > 0 {
			edges = append(edges, edge{at: s.Offset, link: link}, edge{at: s.Offset + s.Length})
		}
	}
	slices.SortFunc(edges, func(a, b edge) int {
		if a.at == b.at && (a.link == nil) != (b.link == nil) {
			if a.link == nil {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.at, b.at)
	})
	var runs []content.Run
	var link *content.Link
	start, offset, bold := 0, 0, 0
	for i, r := range part.Text {
		for len(edges) > 0 && edges[0].at == offset {
			if start < i {
				runs = append(runs, content.Run{Text: part.Text[start:i], Bold: bold > 0, Link: link})
				start = i
			}
			e := edges[0]
			edges = edges[1:]
			if e.bold != 0 {
				bold += e.bold
			} else {
				link = e.link
			}
		}
		offset += utf16.RuneLen(r)
	}
	for _, e := range edges {
		if e.at != offset {
			return nil, site.ErrIncomplete
		}
	}
	if start < len(part.Text) {
		runs = append(runs, content.Run{Text: part.Text[start:], Bold: bold > 0, Link: link})
	}
	return runs, nil
}
