package fanbox

import (
	"cmp"
	"encoding/json"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"postpock/internal/connector/internal/site"
	"postpock/internal/content"
	"postpock/internal/media"
)

type postBody struct {
	Text, HTML            *string
	Images, Files         []asset
	Video                 *embed
	Blocks                []block
	ImageMap, FileMap     map[string]asset
	EmbedMap, URLEmbedMap map[string]embed
}

type asset struct {
	ID, Name, Extension, OriginalURL, URL string
	Size                                  int64
	Width, Height                         int
}

type block struct {
	Type, Text, ImageID, FileID, EmbedID, URLEmbedID string
	Styles, Links                                    []span
}

type embed struct {
	Type, ServiceProvider, ContentID, VideoID, URL, HTML string
	PostInfo                                             *struct {
		ID                                       json.Number
		Title, CreatorID, Excerpt, CoverImageURL string
		Cover                                    struct{ URL string }
	}
}

type builder struct {
	site.Draft
	used map[string]int
}

func (b *builder) convert(kind string, data postBody) error {
	switch kind {
	case "article":
		if data.Blocks == nil {
			return site.ErrIncomplete
		}
		for _, part := range data.Blocks {
			if err := b.articleBlock(part, data); err != nil {
				return err
			}
		}
		return nil
	case "entry":
		if data.HTML == nil {
			return site.ErrIncomplete
		}
		return b.html(*data.HTML)
	case "image", "file":
		files := data.Images
		if kind == "file" {
			files = data.Files
		}
		if files == nil {
			return site.ErrIncomplete
		}
		for _, file := range files {
			if err := b.media(file, kind); err != nil {
				return err
			}
		}
	case "video":
		if data.Video == nil {
			return site.ErrIncomplete
		}
		if err := b.card(*data.Video); err != nil {
			return err
		}
	case "text":
		if data.Text == nil {
			return site.ErrIncomplete
		}
	default:
		return site.ErrIncomplete
	}
	if data.Text != nil && *data.Text != "" {
		for line := range strings.SplitSeq(strings.ReplaceAll(*data.Text, "\r\n", "\n"), "\n") {
			b.Body = append(b.Body, content.Block{Type: "paragraph", Runs: plainText(line)})
		}
	}
	return nil
}

func (b *builder) articleBlock(part block, data postBody) error {
	switch part.Type {
	case "p", "header":
		runs, err := part.runs()
		if err != nil {
			return err
		}
		text := content.Block{Type: "paragraph", Runs: runs}
		if part.Type == "header" {
			text.Type, text.Level = "heading", 2
		}
		b.Body = append(b.Body, text)
	case "image", "file":
		m, id := data.ImageMap, part.ImageID
		if part.Type == "file" {
			m, id = data.FileMap, part.FileID
		}
		file, ok := m[id]
		if !ok || id == "" || (file.ID != "" && file.ID != id) {
			return site.ErrIncomplete
		}
		file.ID = id
		return b.media(file, part.Type)
	case "embed", "url_embed":
		m, id := data.EmbedMap, part.EmbedID
		if part.Type == "url_embed" {
			m, id = data.URLEmbedMap, part.URLEmbedID
		}
		item, ok := m[id]
		if !ok || id == "" {
			return site.ErrIncomplete
		}
		return b.card(item)
	case "":
		return site.ErrIncomplete
	}
	return nil
}

func (b *builder) media(a asset, kind string) error {
	role := kind
	title := a.Name
	if kind == "image" {
		a.URL, title = a.OriginalURL, ""
	} else {
		ext := a.Extension
		if u := site.HTTPS(a.URL); ext == "" && u != nil {
			ext = path.Ext(u.Path)
		}
		role = "attachment"
		if category := media.Category(ext); category == "video" || category == "audio" {
			kind, role = category, category
		}
	}
	id, err := b.addFile(a, role)
	if err != nil {
		return err
	}
	b.Body = append(b.Body, content.Block{Type: kind, FileID: id, Title: title})
	return nil
}

var resize = regexp.MustCompile(`^/c/[0-9]+x[0-9]+[a-zA-Z0-9_-]*/`)

func (b *builder) cover(raw, role string) (string, error) {
	u := site.HTTPS(raw)
	if u == nil {
		return "", site.ErrIncomplete
	}
	u.Path = resize.ReplaceAllString(u.Path, "/")
	return b.addFile(asset{URL: u.String()}, role)
}

func (b *builder) addFile(a asset, role string) (string, error) {
	if !site.Official(a.URL, Platform{}.Info().FileDomains...) || a.Size < 0 || a.Width < 0 || a.Height < 0 {
		return "", site.ErrIncomplete
	}
	u := site.HTTPS(a.URL)
	base := path.Base(u.Path)
	ext := strings.TrimPrefix(cmp.Or(a.Extension, path.Ext(base)), ".")
	name := cmp.Or(a.Name, strings.TrimSuffix(base, path.Ext(base)))
	if suffix := path.Ext(name); ext != "" && strings.EqualFold(suffix, "."+ext) {
		name = strings.TrimSuffix(name, suffix)
	}
	if name == "" || strings.ContainsAny(a.ID, "#/?") {
		return "", site.ErrIncomplete
	}
	// The same image may occur more than once. Never use the expiring
	// signature in the source key, including for covers without a file ID.
	source := role + ":" + cmp.Or(a.ID, u.EscapedPath())
	b.used[source]++
	if occurrence := b.used[source]; occurrence > 1 {
		source += "#" + strconv.Itoa(occurrence)
	}
	b.Files = append(b.Files, site.File{SourceID: source, Name: name, Extension: ext, Role: role, URL: a.URL, Referer: b.URL,
		Size: a.Size, Width: a.Width, Height: a.Height})
	return source, nil
}

func (b *builder) card(item embed) error {
	var card content.Block
	card.Type = "linkCard"
	if p := item.PostInfo; p != nil {
		if !handle.MatchString(p.CreatorID) || !numericID.MatchString(p.ID.String()) {
			return site.ErrIncomplete
		}
		card.Link = &content.Link{URL: postURL(p.CreatorID, p.ID.String()), PlatformID: "fanbox", RemoteID: p.ID.String()}
		card.Title, card.Description = p.Title, p.Excerpt
		if raw := cmp.Or(p.CoverImageURL, p.Cover.URL); raw != "" {
			var err error
			card.FileID, err = b.cover(raw, "linkImage")
			if err != nil {
				return err
			}
		}
	} else if item.Type == "fanbox.post" {
		return site.ErrIncomplete
	} else {
		s := cmp.Or(item.ContentID, item.VideoID)
		target := item.URL
		if s != "" {
			switch item.ServiceProvider {
			case "youtube":
				target = "https://www.youtube.com/watch?v=" + url.QueryEscape(s)
			case "vimeo":
				target = "https://vimeo.com/" + url.PathEscape(s)
			case "soundcloud":
				target = "https://soundcloud.com/" + strings.TrimLeft(s, "/")
			case "twitter", "x":
				target = "https://x.com/i/web/status/" + url.PathEscape(s)
			case "google_forms":
				target = "https://docs.google.com/forms/d/e/" + url.PathEscape(s) + "/viewform"
			case "fanbox":
				target = "https://www.pixiv.net/fanbox/" + strings.TrimLeft(s, "/")
			}
		}
		if target == "" && item.HTML != "" {
			target = embeddedURL(item.HTML)
		}
		card.Link = safeLink(target)
		if card.Link == nil {
			return nil
		}
		card.Title = cmp.Or(item.ServiceProvider, target)
	}
	b.Body = append(b.Body, card)
	return nil
}
