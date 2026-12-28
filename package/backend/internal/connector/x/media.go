package x

import (
	"cmp"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf16"

	"postpock/internal/connector/internal/site"
	"postpock/internal/content"
)

type medium struct {
	Type, URL string
	Indices   [2]int
	ID        string                      `json:"id_str"`
	Image     string                      `json:"media_url_https"`
	Alt       string                      `json:"ext_alt_text"`
	Original  struct{ Width, Height int } `json:"original_info"`
	Video     struct {
		Duration int64 `json:"duration_millis"`
		Variants []struct {
			Bitrate int
			MIME    string `json:"content_type"`
			URL     string
		}
	} `json:"video_info"`
}

var mediaLink = regexp.MustCompile(`^https?://t\.co/[A-Za-z0-9]+$`)

// media_entities2 只带短网址在正文里的区间。按码点或 UTF-16
// 代码单元定位，且仅在文字确实是短网址时才从正文移除。
func (m medium) shortLink(text string, positions []int) (int, string) {
	lo, hi := m.Indices[0], m.Indices[1]
	if lo < 0 || hi <= lo || hi > len(text) {
		return 0, ""
	}
	match := func(start int) string {
		end := start + (hi - lo)
		if end <= len(text) && mediaLink.MatchString(text[start:end]) {
			return text[start:end]
		}
		return ""
	}
	if lo < len(positions) {
		if raw := match(positions[lo]); raw != "" {
			return positions[lo], raw
		}
	}
	pos := 0
	for i, r := range text {
		if pos == lo {
			return i, match(i)
		}
		if pos > lo {
			break
		}
		pos += utf16.RuneLen(r)
	}
	return 0, ""
}

func (t *tweet) media() []medium {
	if len(t.Legacy.Extended.Media) > 0 {
		return t.Legacy.Extended.Media
	}
	return t.Legacy.Entities.Media
}

// 只改图片尺寸参数。视频地址带时效签名，不参与文件名和来源标识。
func imageFile(raw string, role, id string, width, height int) (site.File, error) {
	if !site.Official(raw, "pbs.twimg.com") {
		return site.File{}, site.ErrIncomplete
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	ext := strings.TrimPrefix(path.Ext(u.Path), ".")
	format := strings.ToLower(cmp.Or(q.Get("format"), ext))
	switch format {
	case "jpeg", "jpg", "png", "webp", "gif", "avif":
	default:
		return site.File{}, site.ErrIncomplete
	}
	if ext != "" {
		u.Path = strings.TrimSuffix(u.Path, "."+ext)
	}
	q.Set("format", format)
	q.Set("name", "orig")
	u.RawQuery = q.Encode()
	return site.File{Role: role, SourceID: role + "_" + id, Name: path.Base(u.Path), Extension: format, Width: width, Height: height, URL: u.String(), Referer: home}, nil
}

func (m medium) add(d *site.Draft) error {
	if m.Type == "" {
		return site.ErrIncomplete
	}
	if m.Type != "photo" && m.Type != "video" && m.Type != "animated_gif" {
		return nil
	}
	if !number.MatchString(m.ID) {
		return site.ErrIncomplete
	}
	width, height := m.Original.Width, m.Original.Height
	switch m.Type {
	case "photo":
		f, err := imageFile(m.Image, "image", m.ID, width, height)
		if err != nil {
			return err
		}
		d.Files = append(d.Files, f)
		d.Body = append(d.Body, content.Block{Type: "image", FileID: f.SourceID, Description: m.Alt})
	case "video", "animated_gif":
		best := -1
		var raw string
		for _, v := range m.Video.Variants {
			if v.MIME == "video/mp4" && v.Bitrate > best && site.Official(v.URL, "video.twimg.com") {
				raw, best = v.URL, v.Bitrate
			}
		}
		if raw == "" {
			return site.ErrIncomplete
		}
		u, _ := url.Parse(raw)
		name := strings.TrimSuffix(path.Base(u.Path), path.Ext(u.Path))
		f := site.File{SourceID: "video_" + m.ID, Role: "video", Name: cmp.Or(name, m.ID), Extension: "mp4", Width: width, Height: height,
			DurationMS: m.Video.Duration, URL: raw, Referer: home}
		d.Files = append(d.Files, f)
		block := content.Block{Type: "video", FileID: f.SourceID}
		if m.Image != "" {
			poster, err := imageFile(m.Image, "videoCover", m.ID, width, height)
			if err != nil {
				return err
			}
			d.Files = append(d.Files, poster)
			block.PosterID = poster.SourceID
		}
		d.Body = append(d.Body, block)
	}
	return nil
}

func (a *article) add(d *site.Draft) error {
	if !number.MatchString(a.ID) || a.Title == "" {
		return site.ErrIncomplete
	}
	card := content.Block{Type: "linkCard", Link: &content.Link{URL: home + "i/article/" + a.ID}, Title: a.Title}
	if img := a.Cover.Info; img.URL != "" {
		f, err := imageFile(img.URL, "linkImage", a.ID, img.Width, img.Height)
		if err != nil {
			return err
		}
		f.SourceID += "_" + f.Name
		card.FileID = f.SourceID
		d.Files = append(d.Files, f)
	}
	d.Body = append(d.Body, card)
	return nil
}
