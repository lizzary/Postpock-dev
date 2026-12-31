package x

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

func (Platform) Posts(ctx context.Context, page pw.Page, author site.Author, span site.PostRange, limit *site.Limiter, progress func(int)) ([]site.Post, error) {
	return listPosts(author, span, progress, func(visit visitPage) error {
		return browse(ctx, page, author, "", limit, visit)
	})
}

func listPosts(author site.Author, span site.PostRange, progress func(int), scan func(visitPage) error) ([]site.Post, error) {
	list := []site.Post{}
	seen := map[string]time.Time{}
	err := scan(func(tweets []*tweet) (bool, error) {
		for _, t := range tweets {
			if _, known := seen[t.ID]; known {
				continue
			}
			p, err := t.post(author)
			if err != nil {
				return false, err
			}
			seen[p.ID] = p.PublishedAt
			if span.Contains(p.PublishedAt) {
				list = append(list, p)
			}
		}
		if progress != nil {
			progress(len(list))
		}
		return olderPage(span, tweets, seen), nil
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// 置顶帖和串文父帖可能很旧。只有一整页普通推文都早于下界才能停止，
// 仅含置顶、转发或他人回复的页面没有可用的时间依据。
func olderPage(span site.PostRange, tweets []*tweet, published map[string]time.Time) bool {
	if span.From.IsZero() {
		return false
	}
	found := false
	for _, t := range tweets {
		if t.pinned {
			continue
		}
		at, known := published[t.ID]
		if !known {
			var err error
			at, err = t.published()
			if err != nil {
				return false
			}
		}
		if !span.Before(at) {
			return false
		}
		found = true
	}
	return found
}

// 同一作者只扫描一次时间线，只缓存选中的推文。切换浏览器或网络重试
// 后，已经找到的仍然可用。缺失或解析失败的文章单独打开。
type tweetBatch struct {
	author   site.Author
	span     site.PostRange
	gate     chan struct{}
	selected map[string]*tweet
	pending  map[string]bool
}

func (Platform) OpenBatch(author site.Author, ids []string, span site.PostRange) site.Batch {
	selected := make(map[string]*tweet, len(ids))
	pending := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = nil
		pending[id] = true
	}
	return &tweetBatch{author: author, span: span, gate: make(chan struct{}, 1), selected: selected, pending: pending}
}

func (b *tweetBatch) cached(ctx context.Context, page pw.Page, id string, limit *site.Limiter) (site.Draft, bool, error) {
	select {
	case <-ctx.Done():
		return site.Draft{}, false, ctx.Err()
	case b.gate <- struct{}{}:
	}
	defer func() { <-b.gate }()
	if _, ok := b.selected[id]; !ok || !number.MatchString(id) {
		return site.Draft{}, false, site.ErrIncomplete
	}
	if b.pending[id] {
		err := browse(ctx, page, b.author, "", limit, func(tweets []*tweet) (bool, error) {
			for _, t := range tweets {
				if b.pending[t.ID] {
					b.selected[t.ID] = t
					delete(b.pending, t.ID)
				}
			}
			// 日期只限制翻页。即使发布时间已变，也应保留选中的推文。
			return len(b.pending) == 0 || olderPage(b.span, tweets, nil), nil
		})
		if err != nil {
			return site.Draft{}, false, err
		}
		b.pending = nil
	}
	t := b.selected[id]
	if t == nil {
		return site.Draft{}, false, nil
	}
	d, err := t.draft(b.author)
	if err != nil {
		// 仅驱逐这一条，确保会话层重试（包括切换浏览器）会真正请求详情。
		b.selected[id] = nil
	}
	return d, true, err
}

func (b *tweetBatch) Read(ctx context.Context, page pw.Page, id string, limit *site.Limiter) (site.Draft, error) {
	if err := ctx.Err(); err != nil {
		return site.Draft{}, err
	}
	d, found, err := b.cached(ctx, page, id, limit)
	if err != nil || found {
		return d, err
	}
	err = browse(ctx, page, b.author, id, limit, func(tweets []*tweet) (bool, error) {
		var parseErr error
		d, parseErr = tweets[0].draft(b.author)
		return true, parseErr
	})
	return d, err
}

// 429 后不重放 GraphQL 请求。等待窗口恢复后重新进入平台页面，让网页
// 重新加载。最后一次成功响应耗尽额度时，仍然可以先处理它的内容。
var reload = errors.New("等待限流窗口后重新浏览")

func (e response) content(limit *site.Limiter) (*payload, error) {
	p, err := e.read()
	if e.res.Status() == 404 {
		return nil, site.ErrGone
	}
	if p != nil && len(p.Errors) > 0 {
		switch p.Errors[0].Code {
		case 34, 144:
			return nil, site.ErrGone
		case 136, 179:
			return nil, site.ErrNoAccess
		}
	}
	headers := e.res.Headers()
	throttled := errors.Is(err, site.ErrRateLimited)
	if throttled || headers["x-rate-limit-remaining"] == "0" {
		reset := site.RetryAfter(headers["retry-after"])
		if unix, parseErr := strconv.ParseInt(headers["x-rate-limit-reset"], 10, 64); parseErr == nil {
			if at := time.Unix(unix, 0); at.After(reset) {
				reset = at
			}
		}
		if reset.After(time.Now()) {
			limit.Until(reset)
			if throttled {
				return nil, reload
			}
		} else if err == nil {
			return p, site.ErrRateLimited
		}
	}
	return p, err
}

type visitPage func([]*tweet) (bool, error)

func browse(ctx context.Context, page pw.Page, author site.Author, detail string, limit *site.Limiter, visit visitPage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !number.MatchString(author.ID) || !handle.MatchString(author.Handle) {
		return site.ErrIncomplete
	}
	for {
		if err := limit.Wait(ctx); err != nil {
			return err
		}
		err := readPage(ctx, page, author, detail, limit, visit)
		if !errors.Is(err, reload) {
			return err
		}
	}
}

var timelineOperations = []string{"UserOriginalsTimeline", "UserTweets", "userTweetsQuery", "profileTweetsQuery", "postsQuery", "profileQuery"}

func readPage(ctx context.Context, page pw.Page, author site.Author, detail string, limit *site.Limiter, visit visitPage) error {
	operations := timelineOperations
	if detail != "" {
		operations = []string{"TweetDetail", "TweetResultByRestId", "tweetDetailQuery", "tweetResultByRestIdQuery"}
	}
	first, s, err := openAuthor(ctx, page, author.Handle, detail, operations, false)
	if err != nil {
		return err
	}
	defer s.close()
	return collectPosts(ctx, s, first.posts, author, detail, limit, visit, func() error {
		if !site.Official(page.URL(), "x.com", "www.x.com") {
			return site.ErrChallenge
		}
		// 默认坐标 (0, 0) 可能落在固定侧栏，滚轮事件到不了独立滚动的时间线。
		mouse := page.Mouse()
		if size := page.ViewportSize(); size != nil {
			if err := mouse.Move(float64(size.Width)/2, float64(size.Height)/2); err != nil {
				return site.ErrNetwork
			}
		}
		// A media-heavy page can be dozens of viewports tall. Approach the
		// bottom in larger steps and keep validating every pagination cursor.
		if err := mouse.Wheel(0, 12500); err != nil {
			return site.ErrNetwork
		}
		return nil
	})
}

func collectPosts(ctx context.Context, s stream, first *payload, author site.Author, detail string, limit *site.Limiter, visit visitPage, scroll func() error) error {
	cursor := ""
	seen := map[string]bool{}
	wheel := time.NewTicker(850 * time.Millisecond)
	defer wheel.Stop()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	consume := func(p *payload, v variables) (bool, error) {
		if detail != "" {
			t, err := p.detail(author.ID, detail)
			if err != nil {
				return false, err
			}
			_, err = visit([]*tweet{t})
			return true, err
		}
		u, _, err := p.owner(site.Account{ID: author.ID, Handle: author.Handle}, v)
		if err != nil {
			return false, incomplete("时间线作者缺失或不匹配")
		}
		if v.Cursor != cursor {
			return false, incomplete("时间线请求的分页游标不连续")
		}
		if strings.EqualFold(u.Type, "UserUnavailable") {
			return false, site.ErrNoAccess
		}
		b, err := u.postsTimeline().posts(author.ID, "")
		if err != nil {
			if errors.Is(err, site.ErrIncomplete) {
				return false, incomplete("时间线条目或结束标记无法识别")
			}
			return false, err
		}
		seen[cursor] = true
		if b.cursor != "" && seen[b.cursor] && !b.last {
			return false, incomplete("时间线返回重复的分页游标")
		}
		done, err := visit(b.tweets)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if err != nil || done || b.last {
			return true, err
		}
		cursor = b.cursor
		if err := limit.Wait(ctx); err != nil {
			return false, err
		}
		deadline.Reset(timeout)
		return false, nil
	}
	if first != nil {
		if done, err := consume(first, variables{ScreenName: author.Handle}); err != nil || done {
			return err
		}
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.overflow:
			return incomplete("文章响应过多")
		case <-deadline.C:
			if detail != "" {
				return incomplete("等待文章详情超时")
			}
			if cursor == "" {
				return incomplete("等待时间线首屏超时")
			}
			return incomplete("等待时间线下一页超时")
		case <-wheel.C:
			if cursor == "" {
				continue
			}
			if err := scroll(); err != nil {
				return err
			}
		case e := <-s.events:
			v, err := e.variables()
			if err != nil {
				return incomplete("文章请求的查询参数无法识别")
			}
			if detail != "" && cmp.Or(v.FocalTweetID, v.TweetID) != detail {
				continue
			}
			p, err := e.content(limit)
			if err != nil {
				return err
			}
			if e.op == "profileQuery" {
				u := cmp.Or(p.Data.ByName.Result, p.Data.User.Result)
				if u != nil && u.postsTimeline() == nil {
					continue
				}
			}
			if done, err := consume(p, v); err != nil || done {
				return err
			}
		}
	}
}

func (u *user) postsTimeline() *timeline {
	return cmp.Or(u.Originals, u.Timeline, u.TimelineV2, u.Posts, u.Tweets)
}
