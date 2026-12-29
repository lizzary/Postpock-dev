package fanbox

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

var numericID = regexp.MustCompile(`^[0-9]+$`)

// The same record appears in the listing and in post.info. Leave Body opaque
// here so a checkpoint never parses or queues downloads for article content.
type record struct {
	ID                                 json.Number
	CreatorID, Title, Type, Excerpt    string
	FeeRequired                        int
	IsRestricted                       *bool
	PublishedDatetime, UpdatedDatetime time.Time
	User                               struct{ UserID json.Number }
	CoverImageURL                      string
	Body                               json.RawMessage
}

func postURL(name, id string) string {
	return home + "@" + name + "/posts/" + id
}

func (r record) metadata(author site.Author) (site.Post, error) {
	if !numericID.MatchString(r.ID.String()) || !strings.EqualFold(author.Handle, r.CreatorID) ||
		!handle.MatchString(r.CreatorID) || (r.User.UserID != "" && author.StableID() != "" && r.User.UserID.String() != author.StableID()) ||
		strings.TrimSpace(r.Title) == "" || r.PublishedDatetime.IsZero() || r.FeeRequired < 0 || r.IsRestricted == nil {
		return site.Post{}, site.ErrIncomplete
	}
	p := site.Post{ID: r.ID.String(), URL: postURL(r.CreatorID, r.ID.String()), Title: r.Title,
		PublishedAt: r.PublishedDatetime, UpdatedAt: r.UpdatedDatetime, Plan: strconv.Itoa(r.FeeRequired)}
	if *r.IsRestricted {
		p.Reason = "noAccess"
	}
	return p, nil
}

// Fanbox returns either a direct array/object or a named field under body.
// A missing field must never be mistaken for a successful empty checkpoint.
func unpack(body json.RawMessage, key string, dst any) error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) == nil {
		if field, ok := fields[key]; ok {
			body = field
		}
	}
	if string(body) == "null" || json.Unmarshal(body, dst) != nil {
		return site.ErrIncomplete
	}
	return nil
}

func (Platform) Posts(ctx context.Context, page pw.Page, author site.Author, span site.PostRange, limit *site.Limiter, progress func(int)) ([]site.Post, error) {
	return posts(ctx, author, span, func(target string) (json.RawMessage, error) {
		return read(ctx, page, target, limit)
	}, progress)
}

func posts(ctx context.Context, author site.Author, span site.PostRange, fetch func(string) (json.RawMessage, error), progress func(int)) ([]site.Post, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !handle.MatchString(author.Handle) {
		return nil, site.ErrIncomplete
	}
	raw, err := fetch(api + "/post.paginateCreator?creatorId=" + url.QueryEscape(author.Handle))
	if err != nil {
		return nil, err
	}
	var pages []string
	if unpack(raw, "pageUrls", &pages) != nil || pages == nil {
		return nil, site.ErrIncomplete
	}
	result := []site.Post{}
	seenPage, seenPost := map[string]bool{}, map[string]bool{}
	for _, target := range pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.HasPrefix(target, "//") {
			target = "https:" + target
		}
		u, err := url.Parse(target)
		if err != nil || !site.Official(target, "api.fanbox.cc") || u.EscapedPath() != "/post.listCreator" || u.Fragment != "" {
			return nil, site.ErrIncomplete
		}
		params, err := url.ParseQuery(u.RawQuery)
		if err != nil || seenPage[params.Encode()] {
			return nil, site.ErrIncomplete
		}
		if params.Has("creatorId") && (len(params["creatorId"]) != 1 || !strings.EqualFold(params.Get("creatorId"), author.Handle)) {
			return nil, site.ErrIncomplete
		}
		if params.Has("userId") && (len(params["userId"]) != 1 || params.Get("userId") != author.StableID()) {
			return nil, site.ErrIncomplete
		}
		seenPage[params.Encode()] = true
		data, err := fetch(target)
		if err != nil {
			return nil, err
		}
		var entries []record
		if unpack(data, "posts", &entries) != nil || entries == nil {
			return nil, site.ErrIncomplete
		}
		for _, entry := range entries {
			p, err := entry.metadata(author)
			if err != nil {
				return nil, err
			}
			if span.Contains(p.PublishedAt) && !seenPost[p.ID] {
				seenPost[p.ID] = true
				result = append(result, p)
			}
		}
		if progress != nil {
			progress(len(result))
		}
		// Fanbox lists newest first. Posts at the lower bound may span pages.
		if len(entries) > 0 && span.Before(entries[len(entries)-1].PublishedDatetime) {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// Unlike a timeline, a Fanbox list doesn't contain post bodies. Workers
// can read individual posts on separate pages without sharing page state.
type batch struct{ author site.Author }

func (Platform) OpenBatch(author site.Author, _ []string, _ site.PostRange) site.Batch {
	return batch{author}
}

func (b batch) Read(ctx context.Context, page pw.Page, id string, limit *site.Limiter) (site.Draft, error) {
	if err := ctx.Err(); err != nil {
		return site.Draft{}, err
	}
	if !numericID.MatchString(id) {
		return site.Draft{}, site.ErrIncomplete
	}
	raw, err := read(ctx, page, api+"/post.info?postId="+id, limit)
	if err != nil {
		return site.Draft{}, err
	}
	return parsePost(raw, b.author, id)
}

func parsePost(raw []byte, author site.Author, id string) (site.Draft, error) {
	var r record
	if unpack(raw, "post", &r) != nil || r.ID.String() != id {
		return site.Draft{}, site.ErrIncomplete
	}
	// A restricted detail response may omit even the publication metadata.
	if r.IsRestricted != nil && *r.IsRestricted {
		return site.Draft{}, site.ErrNoAccess
	}
	meta, err := r.metadata(author)
	if err != nil {
		return site.Draft{}, err
	}
	var data postBody
	if json.Unmarshal(r.Body, &data) != nil {
		return site.Draft{}, site.ErrIncomplete
	}
	d := builder{Draft: site.Draft{Post: meta, Subtitle: r.Excerpt, Keys: keys(meta.Plan, r.Type)}, used: make(map[string]int)}
	if r.CoverImageURL != "" {
		d.CoverID, err = d.cover(r.CoverImageURL, "cover")
		if err != nil {
			return site.Draft{}, err
		}
	}
	if err := d.convert(r.Type, data); err != nil {
		return site.Draft{}, err
	}
	return d.Draft, nil
}

func keys(plan, kind string) []site.Key {
	zh, en := plan+" 日元", plan+" JPY"
	if plan == "0" {
		zh, en = "公开", "Public"
	}
	types := map[string]map[string]string{
		"image":   {"zh-CN": "图片", "en": "Image"},
		"text":    {"zh-CN": "文本", "en": "Text"},
		"article": {"zh-CN": "文章", "en": "Article"},
		"file":    {"zh-CN": "文件", "en": "File"},
		"entry":   {"zh-CN": "旧版文章", "en": "Legacy post"},
		"video":   {"zh-CN": "视频或音乐", "en": "Video or music"},
	}
	return []site.Key{
		{Kind: "aggregate", ID: "plan", Value: plan, Labels: map[string]string{"zh-CN": "赞助方案", "en": "Plan"}, ValueLabels: map[string]string{"zh-CN": zh, "en": en}},
		{Kind: "data", ID: "postType", Value: kind, Labels: map[string]string{"zh-CN": "投稿类型", "en": "Post type"}, ValueLabels: types[kind]},
	}
}
