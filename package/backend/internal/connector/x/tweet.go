package x

import (
	"cmp"
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"postpock/internal/connector/internal/site"
	"postpock/internal/content"
)

type tweetResult struct {
	ID     string `json:"rest_id"`
	Result *tweet
}

type tweet struct {
	pinned bool
	Type   string `json:"__typename"`
	Reason string
	ID     string `json:"rest_id"`
	Tweet  *tweet
	Core   struct {
		User result `json:"user_results"`
	}
	Legacy  *tweetFields
	Details *struct {
		CreatedMS json.Number `json:"created_at_ms"`
		Text      *string     `json:"full_text"`
		Hashtags  []hashtag   `json:"hashtag_entities"`
	}
	URLs        []urlEntity `json:"url_entities"`
	Mentions    []mention   `json:"mention_entities"`
	Media       []medium    `json:"media_entities2"`
	Quote       *reference  `json:"quoted_tweet_results"`
	Reply       *reference  `json:"reply_to_results"`
	ReplyUser   *reference  `json:"reply_to_user_results"`
	LegacyQuote *reference  `json:"quoted_status_result"`
	Note        struct {
		Results struct {
			Result *struct {
				Text     string
				Entities entities `json:"entity_set"`
				Media    struct {
					Inline []struct {
						ID    json.Number `json:"media_id"`
						Index int
					} `json:"inline_media"`
				}
			}
		} `json:"note_tweet_results"`
	} `json:"note_tweet"`
	Article struct {
		Results struct{ Result *article } `json:"article_results"`
	}
}

type tweetFields struct {
	ID        string               `json:"id_str"`
	Author    string               `json:"user_id_str"`
	Created   string               `json:"created_at"`
	Text      *string              `json:"full_text"`
	ReplyID   string               `json:"in_reply_to_status_id_str"`
	ReplyUser string               `json:"in_reply_to_user_id_str"`
	Repost    *struct{}            `json:"retweeted_status_result"`
	RepostID  string               `json:"retweeted_status_id_str"`
	QuoteID   string               `json:"quoted_status_id_str"`
	QuoteURL  struct{ URL string } `json:"quoted_status_permalink"`
	Entities  entities
	Extended  struct{ Media []medium } `json:"extended_entities"`
}

type article struct {
	ID    string `json:"rest_id"`
	Title string
	Cover struct {
		Info struct {
			URL    string `json:"original_img_url"`
			Width  int    `json:"original_img_width"`
			Height int    `json:"original_img_height"`
		} `json:"media_info"`
	} `json:"cover_media"`
}

type entities struct {
	URLs     []urlEntity
	Mentions []mention `json:"user_mentions"`
	Hashtags []hashtag
	Media    []medium
}

type urlEntity struct {
	Indices  [2]int
	URL      string
	Expanded string `json:"expanded_url"`
}

type mention struct {
	Indices [2]int
	Handle  string `json:"screen_name"`
}

type hashtag struct {
	Indices [2]int
	Text    string
}

// 引用和回复只取目标标识，不能把被引用者的文字、图片合并进本篇。
type reference struct {
	ID     string `json:"rest_id"`
	Result struct {
		ID string `json:"rest_id"`
	}
}

func (r *reference) apply(id *string) error {
	if r == nil {
		return nil
	}
	for _, v := range []string{r.ID, r.Result.ID} {
		if v == "" {
			continue
		}
		if *id != "" && *id != v {
			return site.ErrIncomplete
		}
		*id = v
	}
	if !number.MatchString(*id) {
		return site.ErrIncomplete
	}
	return nil
}

// 两种页面布局共用身份校验、过滤和正文转换。details 布局把时间、
// 文字和话题移入 details，链接、提及及目标标识在推文本身。
func (t *tweet) normalize() error {
	if t.Legacy != nil {
		if err := t.LegacyQuote.apply(&t.Legacy.QuoteID); err != nil {
			return err
		}
	}
	if t.Details == nil {
		return nil
	}
	if t.Legacy == nil {
		t.Legacy = &tweetFields{}
	}
	l := t.Legacy
	if t.Details.Text != nil {
		l.Text = t.Details.Text
	}
	if t.Details.Hashtags != nil {
		l.Entities.Hashtags = t.Details.Hashtags
	}
	if t.URLs != nil {
		l.Entities.URLs = t.URLs
	}
	if t.Mentions != nil {
		l.Entities.Mentions = t.Mentions
	}
	if t.Media != nil {
		l.Extended.Media = t.Media
	}
	if err := t.Quote.apply(&l.QuoteID); err != nil {
		return err
	}
	if err := t.Reply.apply(&l.ReplyID); err != nil {
		return err
	}
	return t.ReplyUser.apply(&l.ReplyUser)
}

// 时间线经常把会话的父推文和其他人的回复一起送来。缺失身份与明确属于
// 别人是两种情况，前者不能当作“这页没有该作者的推文”而悄悄成功。
func (t *tweet) belongs(author string) (bool, error) {
	l := t.Legacy
	if l == nil {
		return false, site.ErrIncomplete
	}
	owner := l.Author
	if u := t.Core.User.Result; u != nil && u.id() != "" {
		if owner != "" && owner != u.id() {
			return false, site.ErrIncomplete
		}
		owner = u.id()
	}
	if !number.MatchString(owner) {
		return false, site.ErrIncomplete
	}
	if owner != author || l.Repost != nil || l.RepostID != "" {
		return false, nil
	}
	// Older posts sometimes name only the user being addressed. A missing
	// parent does not make a reply to another user part of this author's thread.
	if l.ReplyID != "" || l.ReplyUser != "" {
		if l.ReplyID != "" && !number.MatchString(l.ReplyID) || !number.MatchString(l.ReplyUser) {
			return false, site.ErrIncomplete
		}
		return l.ReplyUser == author, nil
	}
	return true, nil
}

var textURL = regexp.MustCompile(`(?i)https?://[^\s]+`)

func (t *tweet) text() (string, entities) {
	if note := t.Note.Results.Result; note != nil {
		return note.Text, note.Entities
	}
	if t.Legacy.Text == nil {
		return "", t.Legacy.Entities
	}
	return *t.Legacy.Text, t.Legacy.Entities
}

func (t *tweet) post(author site.Author) (site.Post, error) {
	at, err := t.published()
	if err != nil ||
		(t.Legacy.Text == nil && t.Note.Results.Result == nil && t.Article.Results.Result == nil && len(t.media()) == 0) {
		return site.Post{}, site.ErrIncomplete
	}
	// 以 UTC 生成无文字推文的标题，不随电脑时区变化而改变源内容哈希。
	text, _ := t.text()
	first, _, _ := strings.Cut(text, "\n")
	title := strings.TrimSpace(html.UnescapeString(textURL.ReplaceAllString(first, "")))
	if title == "" {
		title = at.UTC().Format(time.RFC3339)
	}
	chars := []rune(title)
	return site.Post{ID: t.ID, URL: home + author.Handle + "/status/" + t.ID, Title: string(chars[:min(len(chars), 60)]), PublishedAt: at}, nil
}

func (t *tweet) published() (time.Time, error) {
	if t.Details == nil {
		return time.Parse(time.RubyDate, t.Legacy.Created)
	}
	ms, err := t.Details.CreatedMS.Int64()
	at := time.UnixMilli(ms).UTC()
	if err != nil || ms <= 0 || at.Year() > 9999 {
		return time.Time{}, site.ErrIncomplete
	}
	// 整秒是两种布局共同的精度，避免同一篇跨布局检查时误报更新。
	return at.Truncate(time.Second), nil
}

func statusCard(id string) content.Block {
	return content.Block{Type: "linkCard", Link: &content.Link{URL: home + "i/web/status/" + id, PlatformID: "x", RemoteID: id}}
}

func (t *tweet) draft(author site.Author) (site.Draft, error) {
	p, err := t.post(author)
	if err != nil {
		return site.Draft{}, err
	}
	d := site.Draft{Post: p}
	kind, zh, en := "original", "原创", "Original"
	parent, quote := t.Legacy.ReplyID, t.Legacy.QuoteID
	if parent != "" {
		kind, zh, en = "thread", "串文", "Thread"
		d.Body = append(d.Body, statusCard(parent))
	} else if quote != "" {
		kind, zh, en = "quote", "引用", "Quote"
	}
	d.Keys = []site.Key{{Kind: "aggregate", ID: "tweetType", Value: kind,
		Labels:      map[string]string{"zh-CN": "推文类型", "en": "Post type"},
		ValueLabels: map[string]string{"zh-CN": zh, "en": en}}}
	if err := t.appendBody(&d, quote); err != nil {
		return site.Draft{}, err
	}
	if a := t.Article.Results.Result; a != nil {
		if err := a.add(&d); err != nil {
			return site.Draft{}, err
		}
	}
	if quote != "" {
		if !number.MatchString(quote) {
			return site.Draft{}, site.ErrIncomplete
		}
		d.Body = append(d.Body, statusCard(quote))
	}
	return d, nil
}

type span struct {
	start            int
	raw, link, media string
}

// X 的普通推文与长文使用不同的实体列表。长文中的媒体也可以在文字中间。
func (t *tweet) spans(text, quote string, e entities) ([]span, error) {
	var spans []span
	positions := make([]int, 0, len(text)+1)
	for i := range text {
		positions = append(positions, i)
	}
	positions = append(positions, len(text))
	// 核对实际文本，避免 emoji 的 UTF-16 长度和码点数不同导致截断。
	add := func(index int, raw, link string) {
		if raw == "" {
			return
		}
		start := -1
		if index >= 0 && index < len(positions) {
			start = positions[index]
		}
		if start < 0 || !strings.HasPrefix(text[start:], raw) {
			start = strings.Index(text, raw)
		}
		if start >= 0 {
			spans = append(spans, span{start: start, raw: raw, link: link})
		}
	}
	if note := t.Note.Results.Result; note != nil {
		for _, m := range note.Media.Inline {
			if m.Index < 0 || m.Index >= len(positions) || m.ID == "" {
				return nil, site.ErrIncomplete
			}
			spans = append(spans, span{start: positions[m.Index], media: m.ID.String()})
		}
	}
	// 媒体短链有时也出现在普通 URL 数组，优先保留媒体块。
	for _, m := range t.media() {
		if m.URL != "" {
			add(-1, m.URL, "")
		} else if at, short := m.shortLink(text, positions); short != "" {
			spans = append(spans, span{start: at, raw: short})
		}
	}
	for _, u := range e.URLs {
		expanded := html.UnescapeString(u.Expanded)
		target, _ := (Platform{}).PostID(expanded)
		hidden := quote != "" && target == quote
		if a := t.Article.Results.Result; a != nil {
			if v := site.HTTPS(expanded); v != nil && site.Official(expanded, "x.com", "www.x.com", "twitter.com") && v.Path == "/i/article/"+a.ID {
				hidden = true
			}
		}
		if hidden {
			add(u.Indices[0], u.URL, "")
		} else if v, err := url.Parse(expanded); err == nil && (v.Scheme == "https" || v.Scheme == "http") &&
			v.Hostname() != "" && !strings.Contains(expanded, "\\") && strings.IndexFunc(expanded, unicode.IsSpace) < 0 {
			add(u.Indices[0], u.URL, expanded)
		}
	}
	for _, h := range e.Hashtags {
		if h.Text != "" {
			add(h.Indices[0], "#"+h.Text, home+"hashtag/"+url.PathEscape(h.Text))
		}
	}
	for _, m := range e.Mentions {
		if handle.MatchString(m.Handle) {
			add(m.Indices[0], "@"+m.Handle, home+m.Handle)
		}
	}
	// 引用末尾的短网址已经由链接卡表示。
	if short := t.Legacy.QuoteURL.URL; short != "" && quote != "" {
		add(-1, short, "")
	}
	slices.SortStableFunc(spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	return spans, nil
}

func (t *tweet) appendBody(d *site.Draft, quote string) error {
	text, e := t.text()
	spans, err := t.spans(text, quote, e)
	if err != nil {
		return err
	}
	media := map[string]medium{}
	for _, m := range t.media() {
		if _, exists := media[m.ID]; !exists {
			media[m.ID] = m
		}
	}
	var runs []content.Run
	flush := func() {
		d.Body = append(d.Body, content.Block{Type: "paragraph", Runs: runs})
		runs = nil
	}
	plain := func(s string) {
		for {
			line, rest, more := strings.Cut(s, "\n")
			if line != "" {
				runs = append(runs, content.Run{Text: html.UnescapeString(line)})
			}
			if !more {
				return
			}
			flush()
			s = rest
		}
	}
	pos := 0
	for _, part := range spans {
		if part.start < pos {
			continue
		}
		before := text[pos:part.start]
		if part.link == "" {
			before = strings.TrimRightFunc(before, unicode.IsSpace)
		}
		plain(before)
		pos = part.start + len(part.raw)
		if part.media != "" {
			m, ok := media[part.media]
			if !ok {
				continue
			}
			if len(runs) > 0 {
				flush()
			}
			if err := m.add(d); err != nil {
				return err
			}
			delete(media, part.media)
			if strings.HasPrefix(text[pos:], "\n") {
				pos++
			}
		} else if part.link != "" {
			label := part.raw
			if strings.HasPrefix(label, "http") {
				label = part.link
			}
			runs = append(runs, content.Run{Text: label, Link: &content.Link{URL: part.link}})
		}
	}
	plain(strings.TrimRightFunc(text[pos:], unicode.IsSpace))
	if len(runs) > 0 {
		flush()
	}
	for _, m := range t.media() {
		if _, ok := media[m.ID]; ok {
			if err := m.add(d); err != nil {
				return err
			}
			delete(media, m.ID)
		}
	}
	return nil
}
