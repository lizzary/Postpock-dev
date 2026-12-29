package mdimport

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"

	"postpock/internal/content"
)

func marker(raw []byte) (kind string, data []byte, err error) {
	line := bytes.TrimSpace(raw)
	const prefix = "<!--postpock:v1:"
	if !bytes.HasPrefix(line, []byte(prefix)) || !bytes.HasSuffix(line, []byte("-->")) || bytes.ContainsRune(line, '\n') {
		return "", nil, errMarker
	}
	kindBytes, fields, ok := bytes.Cut(line[len(prefix):len(line)-3], []byte(" "))
	if !ok || !bytes.HasPrefix(fields, []byte("{")) || bytes.Contains(fields, []byte("--")) {
		return "", nil, errMarker
	}
	return string(kindBytes), fields, nil
}

func decode(data []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || len(bytes.TrimSpace(data[d.InputOffset():])) != 0 {
		return errMarker
	}
	return nil
}

// The visible Markdown following a media marker represents the same block.
// Check its destinations before consuming it so it cannot hide extra files.
func (p *reader) media(raw []byte, fallback ast.Node) (content.Block, error) {
	var meta struct {
		Link                                   *content.Link
		Title, Description, Path, Poster, Name string
	}
	kind, fields, err := marker(raw)
	if err != nil || decode(fields, &meta) != nil || fallback == nil || !fallback.HasBlankPreviousLines() {
		return content.Block{}, errMarker
	}
	block := content.Block{Type: kind, Title: meta.Title, Description: meta.Description, Link: meta.Link, FileID: meta.Path, PosterID: meta.Poster}
	switch kind {
	case "linkCard":
		if _, ok := fallback.(*ast.Blockquote); !ok || block.Link == nil {
			return content.Block{}, errMarker
		}
	case "image", "video", "audio", "file":
		if _, ok := fallback.(*ast.Paragraph); !ok || block.FileID == "" || block.Link != nil {
			return content.Block{}, errMarker
		}
	default:
		return content.Block{}, errMarker
	}
	if meta.Name != "" {
		if block.FileID == "" || p.doc.Names[block.FileID] != "" && p.doc.Names[block.FileID] != meta.Name {
			return content.Block{}, errMarker
		}
		p.doc.Names[block.FileID] = meta.Name
	}
	var refs []string
	if meta.Poster != "" {
		refs = append(refs, meta.Poster)
	}
	if meta.Path != "" {
		refs = append(refs, meta.Path)
	}
	link := meta.Link
	err = ast.Walk(fallback, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var dest string
		switch v := n.(type) {
		case *ast.Image:
			dest = unescape(v.Destination)
		case *ast.Link:
			dest = unescape(v.Destination)
			if link != nil {
				if !matchesLink(link, dest) {
					return ast.WalkStop, errMarker
				}
				if link.PostID != "" && !external(dest) {
					p.doc.LinkedPosts = append(p.doc.LinkedPosts, dest)
				}
				link = nil
				return ast.WalkContinue, nil
			}
		case *ast.Blockquote, *ast.Paragraph, *ast.Text:
			return ast.WalkContinue, nil
		default:
			return ast.WalkStop, errMarker
		}
		if len(refs) == 0 || dest != refs[0] {
			return ast.WalkStop, errMarker
		}
		refs = refs[1:]
		return ast.WalkContinue, nil
	})
	if err != nil || len(refs) > 0 || link != nil && link.PostID == "" {
		return content.Block{}, errMarker
	}
	return block, nil
}

var urlEscapes = strings.NewReplacer("(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "\"", "%22")

func matchesLink(link *content.Link, dest string) bool {
	if link.PostID != "" {
		// Internal links may point at the selected sibling or its online source.
		return strings.HasSuffix(strings.ToLower(dest), ".md") || external(dest)
	}
	return link.URL == dest || urlEscapes.Replace(link.URL) == dest
}

type runMarker struct {
	Chars     int
	Underline bool
	Size      int
	Link      *content.Link
}

// A marker can follow plain text in the same AST node. Walk back by Unicode
// code points and split only the run that contains the left boundary.
func applyMarker(runs []content.Run, raw []byte) ([]content.Run, error) {
	var m runMarker
	kind, fields, err := marker(raw)
	if err != nil || kind != "run" || decode(fields, &m) != nil || m.Chars <= 0 || m.Size < 0 || !m.Underline && m.Size == 0 && m.Link == nil {
		return nil, errMarker
	}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.Size != 0 || r.Underline {
			return nil, errMarker
		}
		start := len(r.Text)
		for start > 0 && m.Chars > 0 {
			c, size := utf8.DecodeLastRuneInString(r.Text[:start])
			if c == '\n' {
				return nil, errMarker
			}
			start -= size
			m.Chars--
		}
		if start > 0 {
			runs = append(runs, content.Run{})
			copy(runs[i+2:], runs[i+1:])
			runs[i].Text = r.Text[:start]
			r.Text = r.Text[start:]
			i++
		}
		r.Underline = m.Underline
		r.Size = m.Size
		if m.Link != nil {
			if r.Link != nil && !matchesLink(m.Link, r.Link.URL) || r.Link == nil && m.Link.PostID == "" {
				return nil, errMarker
			}
			r.Link = m.Link
		}
		runs[i] = r
		if m.Chars == 0 {
			return runs, nil
		}
	}
	return nil, errMarker
}
