package exporting

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"postpock/internal/content"
	"postpock/internal/library"
)

type markdown struct {
	post       *postPlan
	posts      map[string]*postPlan
	subtitle   string
	prefix     string // From the document's directory back to the archive root.
	restricted bool
}

// Escape comment delimiters even inside JSON strings. The visible fallback
// remains ordinary Markdown for readers that ignore the markers.
func marker(kind string, fields any) string {
	data, _ := json.Marshal(fields)
	return "<!--postpock:v1:" + kind + " " + strings.ReplaceAll(string(data), "--", `\u002d\u002d`) + "-->"
}

func (m markdown) render(body content.Body) ([]byte, error) {
	p := m.post
	header := struct {
		ID          string `json:"id"`
		Author      string `json:"author"`
		PublishedAt string `json:"publishedAt"`
		ArchivedAt  string `json:"archivedAt"`
		SourceURL   string `json:"sourceUrl,omitempty"`
		Subtitle    string `json:"subtitle,omitempty"`
		Cover       string `json:"cover,omitempty"`
	}{
		ID: p.id, Author: p.authorName, SourceURL: p.sourceURL, Subtitle: m.subtitle,
		PublishedAt: p.published.Format(time.RFC3339Nano), ArchivedAt: p.archived.Format(time.RFC3339Nano),
	}
	if p.cover != "" {
		a, ok := p.assets[p.cover]
		if !ok {
			return nil, fmt.Errorf("cover %s: %w", p.cover, library.ErrNotFound)
		}
		header.Cover = m.path(a.path)
	}
	var out bytes.Buffer
	out.WriteString(marker("post", header))
	out.WriteString("\n\n# " + escapeText(singleLine(p.postTitle)))
	if m.subtitle != "" {
		out.WriteString("\n\n" + escapeText(m.subtitle))
	}
	if header.Cover != "" && p.assets[p.cover].role == "cover" {
		out.WriteString("\n\n![图片](" + header.Cover + ")")
	}
	for _, b := range body {
		var block string
		switch b.Type {
		case "image", "video", "audio", "file", "linkCard":
			var err error
			block, err = m.media(b)
			if err != nil {
				return nil, err
			}
		default:
			block = m.textBlock(b)
		}
		if block != "" {
			out.WriteString("\n\n")
			out.WriteString(block)
		}
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

func (m markdown) path(name string) string {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		parts[i] = strings.ReplaceAll(url.PathEscape(part), "&", "%26")
	}
	return m.prefix + strings.Join(parts, "/")
}

var escapeURL = strings.NewReplacer("(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "\"", "%22", "&", "&amp;")

// Only resolve local references against the selection. In particular an
// MCP export cannot use a link or its metadata to read another author.
func (m markdown) link(l *content.Link) (dest, label string) {
	if l.PostID == "" {
		return escapeURL.Replace(l.URL), l.URL
	}
	if target := m.posts[l.PostID]; target != nil {
		if target.path != "" {
			return m.path(target.path), target.postTitle
		}
		return escapeURL.Replace(target.sourceURL), target.postTitle
	}
	if m.restricted {
		return "", ""
	}
	return "", l.PostID
}

func hyperlink(text, dest string) string {
	if dest == "" {
		return text
	}
	return "[" + text + "](" + dest + ")"
}

// A blank line would terminate a heading or a Markdown link label.
func singleLine(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(normalizeLines(s), "\n", " "))
}

func (m markdown) media(b content.Block) (string, error) {
	meta := struct {
		Link        *content.Link `json:"link,omitempty"`
		Title       string        `json:"title,omitempty"`
		Description string        `json:"description,omitempty"`
		Path        string        `json:"path,omitempty"`
		Poster      string        `json:"poster,omitempty"`
		Name        string        `json:"name,omitempty"`
	}{Link: b.Link, Title: b.Title, Description: b.Description}
	var lines []string
	if b.Type == "linkCard" {
		dest, label := m.link(b.Link)
		if label == "" {
			return "", nil
		}
		if title := singleLine(b.Title); title != "" {
			label = title
		}
		lines = append(lines, hyperlink(escapeText(singleLine(label)), dest))
	}
	if b.PosterID != "" {
		poster, ok := m.post.assets[b.PosterID]
		if !ok {
			return "", fmt.Errorf("poster %s: %w", b.PosterID, library.ErrNotFound)
		}
		meta.Poster = m.path(poster.path)
		lines = append(lines, "![图片]("+meta.Poster+")")
	}
	if b.FileID != "" {
		a, ok := m.post.assets[b.FileID]
		if !ok {
			return "", fmt.Errorf("file %s: %w", b.FileID, library.ErrNotFound)
		}
		meta.Path, meta.Name = m.path(a.path), a.original
		if a.kind == "image" {
			lines = append(lines, "![图片]("+meta.Path+")")
			if b.Type == "file" && b.Title != "" {
				lines = append(lines, escapeText(b.Title))
			}
		} else {
			label := singleLine(b.Title)
			if label == "" {
				label = a.original
			}
			lines = append(lines, hyperlink(escapeText(label), meta.Path))
		}
	}
	if b.Description != "" {
		lines = append(lines, escapeText(b.Description))
	}
	visible := strings.Join(lines, "  \n")
	if b.Type == "linkCard" {
		visible = "> " + strings.ReplaceAll(visible, "\n", "\n> ")
	}
	return marker(b.Type, meta) + "\n\n" + visible, nil
}

func (m markdown) textBlock(b content.Block) string {
	switch b.Type {
	case "code":
		fence := backticks(b.Text, 3)
		return fence + "\n" + b.Text + "\n" + fence
	case "divider":
		return "***"
	case "quote":
		var blocks []string
		for _, child := range b.Children {
			blocks = append(blocks, m.textBlock(child))
		}
		return "> " + strings.ReplaceAll(strings.Join(blocks, "\n\n"), "\n", "\n> ")
	case "orderedList", "unorderedList":
		var items []string
		number, indent := 0, ""
		for _, child := range b.Children {
			bullet := "- "
			if (child.Type == "orderedList" || child.Type == "unorderedList") && number > 0 {
				bullet = indent
			} else {
				number++
				if b.Type == "orderedList" {
					bullet = strconv.Itoa(number) + ". "
				}
				indent = strings.Repeat(" ", len(bullet))
			}
			items = append(items, bullet+strings.ReplaceAll(m.textBlock(child), "\n", "\n"+indent))
		}
		return strings.Join(items, "\n")
	}
	var text strings.Builder
	if b.Type == "heading" {
		text.WriteString(strings.Repeat("#", b.Level+1) + " ")
	}
	for _, r := range b.Runs {
		// Blank lines and block-level HTML can interrupt even a code span.
		// Close inline formatting before each line break.
		lines := normalizeLines(r.Text)
		for {
			line, rest, more := strings.Cut(lines, "\n")
			r.Text = line
			text.WriteString(m.run(r))
			if !more {
				break
			}
			text.WriteString("  \n")
			lines = rest
		}
	}
	return text.String()
}

var (
	mdEscapes = strings.NewReplacer("\\", `\\`, "&", "&amp;", "<", "&lt;", ">", "&gt;", "!", `\!`,
		"[", `\[`, "]", `\]`, "*", `\*`, "_", `\_`, "~", `\~`, "#", `\#`, "|", `\|`, "`", "\\`")
	lineMarker = regexp.MustCompile(`(?m)^([ \t]*(?:[0-9]{1,9})?)([.)=+-])`)
)

func normalizeLines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func escapeText(s string) string {
	s = lineMarker.ReplaceAllString(mdEscapes.Replace(normalizeLines(s)), `$1\$2`)
	return strings.ReplaceAll(s, "\n", "  \n")
}

func backticks(s string, minimum int) string {
	run := 0
	for _, ch := range s {
		if ch == '`' {
			run++
			minimum = max(minimum, run+1)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", minimum)
}

func (m markdown) run(r content.Run) string {
	trimmed := strings.TrimSpace(r.Text)
	if trimmed == "" {
		return r.Text
	}
	before, after, _ := strings.Cut(r.Text, trimmed)
	var text string
	if r.Code {
		fence := backticks(trimmed, 1)
		text = fence + " " + trimmed + " " + fence
	} else {
		text = escapeText(trimmed)
	}
	if r.Bold {
		text = "**" + text + "**"
	}
	if r.Italic {
		text = "*" + text + "*"
	}
	if r.Strike {
		text = "~~" + text + "~~"
	}
	if r.Link != nil {
		dest, label := m.link(r.Link)
		text = hyperlink(text, dest)
		if label == "" || r.Link.PostID == "" && r.Link.PlatformID == "" {
			r.Link = nil
		}
	}
	// Attach only attributes that cannot be recovered from Markdown.
	if r.Size != 0 || r.Underline || r.Link != nil {
		text += marker("run", struct {
			Chars     int           `json:"chars"`
			Underline bool          `json:"underline,omitempty"`
			Size      int           `json:"size,omitempty"`
			Link      *content.Link `json:"link,omitempty"`
		}{utf8.RuneCountInString(trimmed), r.Underline, r.Size, r.Link})
	}
	return before + text + after
}
