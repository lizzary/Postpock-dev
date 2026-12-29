package mdimport

import (
	"bytes"
	"io"
	"strings"

	"github.com/yuin/goldmark/ast"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/util"
	"golang.org/x/net/html"

	"postpock/internal/content"
)

func unescape(b []byte) string {
	return string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(b))))
}

func external(dest string) bool {
	scheme, _, ok := strings.Cut(dest, ":")
	if !ok {
		return false
	}
	switch strings.ToLower(scheme) {
	case "http", "https", "mailto":
		return true
	}
	return false
}

type inline struct {
	*reader
	block content.Block
	body  content.Body
}

func (p *reader) paragraph(n ast.Node) (content.Body, error) {
	in := inline{reader: p}
	in.block.Type = "paragraph"
	if h, ok := n.(*ast.Heading); ok {
		in.block.Type = "heading"
		in.block.Level = max(1, min(3, h.Level-1))
	}
	if err := in.read(n, content.Run{}, 0); err != nil {
		return nil, err
	}
	in.flush()
	return in.body, nil
}

func (in *inline) flush() {
	if len(in.block.Runs) > 0 {
		in.body = append(in.body, in.block)
		in.block.Runs = nil
	}
}

func (in *inline) read(parent ast.Node, base content.Run, depth int) error {
	if depth > 64 {
		return errInvalid
	}
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		r := base
		switch v := n.(type) {
		case *ast.Text:
			// An unterminated comment is tokenized as plain text, often
			// split immediately after '<'. Inspect the source at that byte.
			for i := v.Segment.Start; i < v.Segment.Stop; i++ {
				if util.IsEscapedPunctuation(in.source, i) {
					i++
				} else if in.source[i] == '<' && bytes.HasPrefix(in.source[i:], []byte("<!--postpock:")) {
					return errMarker
				}
			}
			r.Text = unescape(v.Value(in.source))
			if v.SoftLineBreak() || v.HardLineBreak() {
				r.Text += "\n"
			}
		case *ast.CodeSpan:
			r.Code = true
			var b strings.Builder
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				b.Write(c.(*ast.Text).Value(in.source))
			}
			r.Text = strings.ReplaceAll(b.String(), "\n", " ")
		case *ast.Emphasis:
			if v.Level == 2 {
				r.Bold = true
			} else {
				r.Italic = true
			}
		case *ext.Strikethrough:
			r.Strike = true
		case *ast.AutoLink:
			dest := string(v.URL(in.source))
			if strings.HasPrefix(strings.ToLower(dest), "file:") {
				in.flush()
				in.body = append(in.body, content.Block{Type: "file", FileID: dest})
				continue
			}
			if v.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(dest, "mailto:") {
				dest = "mailto:" + dest
			}
			r.Link = &content.Link{URL: dest}
			r.Text = string(v.Label(in.source))
		case *ast.Link:
			dest := unescape(v.Destination)
			// A selected local post is rendered as a .md link followed by a
			// run marker. Its identity comes from that marker, not the filename.
			next, ok := v.NextSibling().(*ast.RawHTML)
			switch {
			case dest == "":
				return errInvalid
			case strings.HasPrefix(dest, "#"):
			case external(dest) || ok && bytes.HasPrefix(next.Segments.Value(in.source), []byte("<!--postpock:v1:run ")):
				if !external(dest) {
					in.doc.LinkedPosts = append(in.doc.LinkedPosts, dest)
				}
				r.Link = &content.Link{URL: dest}
			default:
				if err := in.asset(v, "file", dest); err != nil {
					return err
				}
				continue
			}
		case *ast.Image:
			if err := in.asset(v, "image", unescape(v.Destination)); err != nil {
				return err
			}
			continue
		case *ast.RawHTML:
			raw := v.Segments.Value(in.source)
			var err error
			if bytes.HasPrefix(raw, []byte("<!--postpock:")) {
				in.block.Runs, err = applyMarker(in.block.Runs, raw)
			} else {
				in.flush()
				in.body, err = htmlBlocks(in.body, raw)
			}
			if err != nil {
				return err
			}
			continue
		default:
			return errInvalid
		}
		if r.Text != "" {
			in.block.Runs = append(in.block.Runs, r)
		} else if n.HasChildren() && !r.Code {
			if err := in.read(n, r, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func (in *inline) asset(n ast.Node, kind, dest string) error {
	if strings.TrimSpace(dest) == "" {
		return errInvalid
	}
	var label strings.Builder
	err := ast.Walk(n, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && node != n {
			switch v := node.(type) {
			case *ast.Text:
				label.WriteString(unescape(v.Value(in.source)))
			case *ast.Image, *ast.Link, *ast.RawHTML:
				return ast.WalkStop, errInvalid
			}
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return err
	}
	b := content.Block{Type: kind, FileID: dest}
	if kind == "image" {
		b.Description = label.String()
	} else {
		b.Title = label.String()
	}
	in.flush()
	in.body = append(in.body, b)
	return nil
}

// Support raw media tags as well as Markdown images. Fail closed on other
// HTML with resource attributes the structured body cannot represent.
func htmlBlocks(body content.Body, raw []byte) (content.Body, error) {
	z := html.NewTokenizer(bytes.NewReader(raw))
	for {
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() == io.EOF {
				return body, nil
			}
			return nil, errInvalid
		case html.CommentToken:
			if bytes.HasPrefix(bytes.TrimSpace(z.Text()), []byte("postpock:")) {
				return nil, errMarker
			}
		case html.TextToken:
			if s := strings.TrimSpace(string(z.Text())); s != "" {
				body = append(body, content.Block{Type: "paragraph", Runs: []content.Run{{Text: s}}})
			}
		case html.SelfClosingTagToken, html.StartTagToken:
			tag := z.Token()
			b := content.Block{Type: tag.Data}
			for _, a := range tag.Attr {
				switch a.Key {
				case "src":
					b.FileID = a.Val
				case "poster":
					b.PosterID = a.Val
				case "alt":
					b.Description = a.Val
				case "srcset", "data":
					return nil, errInvalid
				case "href":
					if !external(a.Val) {
						return nil, errInvalid
					}
				}
			}
			switch tag.Data {
			case "img":
				b.Type = "image"
			case "video", "audio":
			default:
				if b.FileID != "" || b.PosterID != "" {
					return nil, errInvalid
				}
				continue
			}
			if b.FileID == "" {
				return nil, errInvalid
			}
			body = append(body, b)
		}
	}
}
