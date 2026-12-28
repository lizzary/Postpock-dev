// Package content defines the structured document shared by editors and importers.
package content

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var (
	ErrTooLarge = errors.New("body exceeds 2 MiB")
	identifier  = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
)

type Body []Block

type Block struct {
	Type        string `json:"type"`
	Level       int    `json:"level,omitempty"`
	Runs        []Run  `json:"runs,omitempty"`
	Children    Body   `json:"children,omitempty"`
	Text        string `json:"text,omitempty"`
	FileID      string `json:"fileId,omitempty"`
	PosterID    string `json:"posterId,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Link        *Link  `json:"link,omitempty"`
}

type Run struct {
	Text      string `json:"text"`
	Bold      bool   `json:"bold,omitempty"`
	Italic    bool   `json:"italic,omitempty"`
	Underline bool   `json:"underline,omitempty"`
	Strike    bool   `json:"strike,omitempty"`
	Code      bool   `json:"code,omitempty"`
	Size      int    `json:"size,omitempty"`
	Link      *Link  `json:"link,omitempty"`
}

// 平台文章在库中可能暂时不存在。即使能解析为内部链接，也一直保留原地址。
type Link struct {
	URL        string `json:"url,omitempty"`
	PostID     string `json:"postId,omitempty"`
	PlatformID string `json:"platformId,omitempty"`
	RemoteID   string `json:"remoteId,omitempty"`
}

func (l Link) valid() bool {
	if l.PostID != "" {
		return identifier.MatchString(l.PostID) && l.URL == "" && l.PlatformID == "" && l.RemoteID == ""
	}
	if l.PlatformID != "" || l.RemoteID != "" {
		if !identifier.MatchString(l.PlatformID) || strings.TrimSpace(l.RemoteID) == "" {
			return false
		}
	}
	if strings.ContainsAny(l.URL, "\\") || strings.IndexFunc(l.URL, unicode.IsSpace) >= 0 {
		return false
	}
	u, err := url.Parse(l.URL)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https":
		return u.Hostname() != ""
	case "mailto":
		return l.PlatformID == "" && u.Opaque != ""
	}
	return false
}

// Encode 只接受本篇文章拥有的文件。先限制嵌套，再序列化并按实际存储字节数检查。
func (b Body) Encode(files map[string]bool) (string, error) {
	if b == nil {
		b = Body{}
	}
	if err := b.check(files, 0); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(b)
	if err != nil {
		return "", err
	}
	if len(encoded) > 2<<20 {
		return "", ErrTooLarge
	}
	return string(encoded), nil
}

func (b Body) check(files map[string]bool, depth int) error {
	for i, block := range b {
		if !block.valid(files, depth) {
			return fmt.Errorf("invalid %q block at index %d", block.Type, i)
		}
		if err := block.Children.check(files, depth+1); err != nil {
			return fmt.Errorf("block %d: %w", i, err)
		}
	}
	return nil
}

func (b Block) valid(files map[string]bool, depth int) bool {
	if b.PosterID != "" && (b.Type != "video" || !files[b.PosterID]) {
		return false
	}
	if b.FileID != "" && !files[b.FileID] {
		return false
	}
	if b.Link != nil && (b.Type != "linkCard" || !b.Link.valid()) {
		return false
	}
	if b.Level != 0 && b.Type != "heading" || b.Text != "" && b.Type != "code" {
		return false
	}
	if len(b.Runs) != 0 && b.Type != "paragraph" && b.Type != "heading" {
		return false
	}
	container := b.Type == "quote" || b.Type == "orderedList" || b.Type == "unorderedList"
	if container != (len(b.Children) != 0) || container && depth >= 4 {
		return false
	}
	for _, r := range b.Runs {
		if r.Size < 0 || r.Link != nil && !r.Link.valid() {
			return false
		}
	}
	switch b.Type {
	case "image":
		return depth == 0 && b.FileID != "" && b.Title == ""
	case "audio", "video", "file":
		return depth == 0 && b.FileID != "" && b.Description == ""
	case "linkCard":
		return depth == 0 && b.Link != nil && (b.Link.PostID == "" || b.Title == "" && b.Description == "" && b.FileID == "")
	case "heading":
		if b.Level < 1 || b.Level > 3 {
			return false
		}
	case "paragraph", "quote", "orderedList", "unorderedList", "code", "divider":
	default:
		return false
	}
	return b.FileID == "" && b.Title == "" && b.Description == ""
}

func (b Body) walk(visit func(Block)) {
	for _, block := range b {
		visit(block)
		block.Children.walk(visit)
	}
}

func (b Body) Links() []Link {
	var links []Link
	b.walk(func(block Block) {
		if block.Link != nil {
			links = append(links, *block.Link)
		}
		for _, r := range block.Runs {
			if r.Link != nil {
				links = append(links, *r.Link)
			}
		}
	})
	return links
}

func (b Body) Text() string {
	var out strings.Builder
	b.walk(func(block Block) {
		for _, r := range block.Runs {
			out.WriteString(r.Text)
		}
		out.WriteString(block.Text)
		out.WriteString(block.Title)
		if block.Description != "" {
			out.WriteByte('\n')
			out.WriteString(block.Description)
		}
		out.WriteByte('\n')
	})
	return strings.TrimSpace(out.String())
}
