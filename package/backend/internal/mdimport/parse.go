// Package mdimport reads Markdown without accessing the filesystem. Until
// ingest resolves the assets, file IDs contain Markdown destinations.
package mdimport

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"

	"postpock/internal/content"
)

type Document struct {
	ID, Title, Subtitle, SourceURL, Cover string
	PublishedAt, ArchivedAt               *time.Time
	Body                                  content.Body
	Names                                 map[string]string
	// Visible links to local Markdown require readable files even though
	// their content is represented by post IDs rather than attachments.
	LinkedPosts []string
}

var (
	markdown   = goldmark.New(goldmark.WithExtensions(extension.Strikethrough))
	errInvalid = errors.New("invalid Markdown")
	errMarker  = errors.New("invalid PostPock marker or fallback")
)

type reader struct {
	source []byte
	doc    Document
}

func Parse(data []byte, filename string) (Document, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || len(bytes.TrimSpace(data)) == 0 {
		return Document{}, errInvalid
	}
	if bytes.Contains(data, []byte("\r")) {
		data = bytes.ReplaceAll(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), []byte("\r"), []byte("\n"))
	}
	p := reader{source: data}
	p.doc.Names = make(map[string]string)
	root := markdown.Parser().Parse(text.NewReader(data))
	first, err := p.header(root.FirstChild())
	if err != nil {
		return Document{}, err
	}
	if p.doc.Title == "" {
		base := filepath.Base(filename)
		p.doc.Title = strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
	}
	p.doc.Body, err = p.blocks(first, 0)
	if err != nil {
		return Document{}, err
	}
	if p.doc.Title == "" || first == root.FirstChild() && len(p.doc.Body) == 0 {
		return Document{}, errInvalid
	}
	return p.doc, nil
}

type postHeader struct {
	ID, Author, SourceURL, Subtitle, Cover string
	PublishedAt, ArchivedAt                *time.Time
}

func parseHeader(line []byte) (postHeader, error) {
	var meta postHeader
	if !bytes.HasPrefix(line, []byte("<!--postpock:")) {
		return meta, nil
	}
	kind, raw, err := marker(line)
	if err != nil || kind != "post" {
		return meta, err
	}
	if decode(raw, &meta) != nil || meta.ID == "" || meta.Author == "" || meta.PublishedAt == nil || meta.ArchivedAt == nil {
		return postHeader{}, errMarker
	}
	return meta, nil
}

// Identity reads the same v1 header as Parse without parsing the body.
func Identity(line []byte) (string, error) {
	meta, err := parseHeader(bytes.TrimPrefix(line, []byte("\ufeff")))
	return meta.ID, err
}

func (p *reader) header(n ast.Node) (ast.Node, error) {
	if h, ok := n.(*ast.HTMLBlock); ok && h.Pos() == 0 {
		meta, err := parseHeader(h.Lines().Value(p.source))
		if err != nil {
			return nil, err
		}
		if meta.ID != "" {
			p.doc.ID, p.doc.SourceURL, p.doc.Subtitle, p.doc.Cover = meta.ID, meta.SourceURL, meta.Subtitle, meta.Cover
			p.doc.PublishedAt, p.doc.ArchivedAt = meta.PublishedAt, meta.ArchivedAt
			n = n.NextSibling()
		}
	}
	if h, ok := n.(*ast.Heading); ok && h.Level == 1 {
		blocks, err := p.paragraph(h)
		if err != nil {
			return nil, err
		}
		// A heading with an embedded file cannot be reduced to a plain title.
		if len(blocks) == 1 && blocks[0].Type == "heading" {
			p.doc.Title = blocks.Text()
			n = n.NextSibling()
		}
	}
	if p.doc.ID == "" {
		return n, nil
	}
	if p.doc.Title == "" {
		return nil, errMarker
	}
	// A multiline subtitle can span several paragraphs.
	for rest := strings.Join(strings.Fields(p.doc.Subtitle), " "); rest != ""; {
		if _, ok := n.(*ast.Paragraph); !ok {
			return nil, errMarker
		}
		blocks, err := p.paragraph(n)
		if err != nil || len(blocks) != 1 || blocks[0].Type != "paragraph" {
			return nil, errMarker
		}
		part := strings.Join(strings.Fields(blocks.Text()), " ")
		if part == "" || !strings.HasPrefix(rest, part) {
			return nil, errMarker
		}
		rest = strings.TrimSpace(rest[len(part):])
		n = n.NextSibling()
	}
	// Only a standalone cover has an unmarked image before the body.
	if _, ok := n.(*ast.Paragraph); ok && p.doc.Cover != "" {
		if img, ok := n.FirstChild().(*ast.Image); ok && img.NextSibling() == nil && unescape(img.Destination) == p.doc.Cover {
			n = n.NextSibling()
		}
	}
	return n, nil
}

func (p *reader) blocks(n ast.Node, depth int) (content.Body, error) {
	if depth > 4 {
		return nil, errInvalid
	}
	var body content.Body
	for ; n != nil; n = n.NextSibling() {
		var b content.Block
		var err error
		switch v := n.(type) {
		case *ast.Paragraph, *ast.TextBlock, *ast.Heading:
			var blocks content.Body
			blocks, err = p.paragraph(n)
			body = append(body, blocks...)
		case *ast.HTMLBlock:
			raw := v.Lines().Value(p.source)
			if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("<!--postpock:")) {
				if v.HasClosure() {
					raw = append(raw, v.ClosureLine.Value(p.source)...)
				}
				body, err = htmlBlocks(body, raw)
				break
			}
			if depth != 0 || v.HasClosure() {
				return nil, errMarker
			}
			b, err = p.media(raw, n.NextSibling())
			if err == nil {
				n = n.NextSibling()
				// Empty lines in a caption or image attachment title
				// split its visible fallback into extra paragraphs.
				if b.Type == "image" || b.Type == "file" {
					caption := b.Description
					if b.Type == "file" {
						if _, ok := n.FirstChild().(*ast.Image); ok {
							caption = b.Title
						}
					}
					n, err = p.captionEnd(n, caption)
				}
			}
		case *ast.Blockquote:
			b.Type = "quote"
			b.Children, err = p.blocks(n.FirstChild(), depth+1)
		case *ast.List:
			b.Type = "unorderedList"
			if v.IsOrdered() {
				b.Type = "orderedList"
			}
			for item := n.FirstChild(); item != nil; item = item.NextSibling() {
				children, e := p.blocks(item.FirstChild(), depth+1)
				if e != nil {
					return nil, e
				}
				b.Children = append(b.Children, children...)
			}
		case *ast.CodeBlock, *ast.FencedCodeBlock:
			b.Type = "code"
			b.Text = strings.TrimSuffix(string(n.Lines().Value(p.source)), "\n")
		case *ast.ThematicBreak:
			b.Type = "divider"
		case *ast.LinkReferenceDefinition:
			continue
		default:
			return nil, errInvalid
		}
		if err != nil {
			return nil, err
		}
		if b.Type != "" {
			body = appendBlock(body, b)
		}
	}
	return body, nil
}

// The editor only allows media at the top level. Keep the surrounding
// list or quotation on either side of an embedded resource.
func appendBlock(body content.Body, b content.Block) content.Body {
	if len(b.Children) == 0 {
		return append(body, b)
	}
	start := 0
	for i, child := range b.Children {
		if child.FileID == "" {
			continue
		}
		if start < i {
			part := b
			part.Children = b.Children[start:i]
			body = append(body, part)
		}
		body = append(body, child)
		start = i + 1
	}
	if start < len(b.Children) {
		b.Children = b.Children[start:]
		body = append(body, b)
	}
	return body
}

func (p *reader) captionEnd(n ast.Node, caption string) (ast.Node, error) {
	if !strings.Contains(caption, "\n") {
		return n, nil
	}
	blank := false
	for line := range strings.SplitSeq(caption, "\n") {
		if strings.TrimSpace(line) == "" {
			blank = true
		} else if blank {
			blank = false
			n = n.NextSibling()
			if _, ok := n.(*ast.Paragraph); !ok {
				return nil, errMarker
			}
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if _, ok := c.(*ast.Text); !ok {
					return nil, errMarker
				}
			}
		}
	}
	return n, nil
}
