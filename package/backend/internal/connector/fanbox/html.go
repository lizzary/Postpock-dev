package fanbox

import (
	"cmp"
	"strings"

	"golang.org/x/net/html"

	"postpock/internal/connector/internal/site"
	"postpock/internal/content"
)

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// Only inspect addresses. Never keep or execute the publisher's HTML.
func embeddedURL(raw string) string {
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return ""
	}
	var frame string
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "a":
			if link := safeLink(attr(n, "href")); link != nil {
				return link.URL
			}
		case "iframe":
			frame = attr(n, "src")
		}
	}
	return frame
}

func (b *builder) html(raw string) error {
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return site.ErrIncomplete
	}
	var runs []content.Run
	level := 0
	flush := func() {
		if len(runs) == 0 {
			return
		}
		block := content.Block{Type: "paragraph", Runs: runs}
		if level > 0 {
			block.Type, block.Level = "heading", level
		}
		b.Body = append(b.Body, block)
		runs = nil
	}
	var walk func(*html.Node, content.Run) error
	walk = func(n *html.Node, style content.Run) error {
		if n.Type == html.TextNode {
			if len(runs) != 0 || strings.TrimSpace(n.Data) != "" {
				style.Text = n.Data
				runs = append(runs, style)
			}
			return nil
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "head", "style", "script", "svg", "noscript", "template":
				return nil
			case "p", "div", "li", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6":
				flush()
				if n.Data[0] == 'h' {
					level = min(3, int(n.Data[1]-'0'))
				}
				defer func() { flush(); level = 0 }()
			case "br":
				flush()
			case "hr":
				flush()
				b.Body = append(b.Body, content.Block{Type: "divider"})
			case "b", "strong":
				style.Bold = true
			case "i", "em":
				style.Italic = true
			case "del", "s":
				style.Strike = true
			case "u":
				style.Underline = true
			case "code":
				style.Code = true
			case "a":
				target := attr(n, "href")
				if site.Official(target, Platform{}.Info().FileDomains...) {
					flush()
					for child := range n.Descendants() {
						if child.Type == html.ElementNode && child.Data == "img" {
							return b.media(asset{OriginalURL: cmp.Or(attr(child, "data-src-original"), target)}, "image")
						}
					}
					return b.media(asset{URL: target}, "file")
				}
				style.Link = safeLink(target)
			case "img":
				target := cmp.Or(attr(n, "data-src-original"), attr(n, "src"))
				if site.Official(target, Platform{}.Info().FileDomains...) {
					flush()
					return b.media(asset{OriginalURL: target}, "image")
				}
			case "iframe":
				flush()
				return b.card(embed{URL: attr(n, "src")})
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if err := walk(child, style); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(doc, content.Run{}); err != nil {
		return err
	}
	flush()
	return nil
}
