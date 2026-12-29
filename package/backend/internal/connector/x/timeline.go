package x

import (
	"cmp"
	"strings"

	"postpock/internal/connector/internal/site"
)

type tweetPage struct {
	tweets []*tweet
	cursor string
	last   bool
}

func (t *tweet) unwrap() (*tweet, error) {
	if t != nil && (t.Type == "TweetWithVisibilityResults" || t.Type == "" && t.Tweet != nil) {
		t = t.Tweet
	}
	if t == nil {
		return nil, site.ErrIncomplete
	}
	switch t.Type {
	case "TweetTombstone", "TweetUnavailable":
		switch strings.ToLower(t.Reason) {
		case "deleted", "notfound", "not_found":
			return nil, site.ErrGone
		default:
			return nil, site.ErrNoAccess
		}
	case "", "Tweet":
		if err := t.normalize(); err != nil {
			return nil, err
		}
		if t.Legacy == nil {
			return nil, site.ErrIncomplete
		}
		id := cmp.Or(t.ID, t.Legacy.ID)
		if !number.MatchString(id) || t.Legacy.ID != "" && id != t.Legacy.ID {
			return nil, site.ErrIncomplete
		}
		t.ID = id
		return t, nil
	default:
		return nil, site.ErrIncomplete
	}
}

// 串文的每个子项都是一篇独立推文。只解开时间线的容器，不递归抓取
// 被引用、转发或推荐的其他正文。detail 不为空时只查找该篇文章。
func (p *tweetPage) add(e *entry, author, detail, entryID string) error {
	if e == nil || e.PromotedMetadata != nil {
		return nil
	}
	entryID = cmp.Or(e.EntryID, e.EntryByName, entryID)
	if strings.HasPrefix(entryID, "promoted-") {
		return nil
	}
	if detail == "" && cmp.Or(e.CursorType, e.CursorByName) == "Bottom" {
		if e.Value == "" || p.cursor != "" {
			return site.ErrIncomplete
		}
		p.cursor = e.Value
		return nil
	}
	if r := e.TweetResults; r != nil {
		t, err := r.Result.unwrap()
		if err != nil {
			// 匿名墓碑不一定属于目标作者，不能凭条目位置判断其归属。
			if detail != "" && entryID != "tweet-"+detail {
				return nil
			}
			if detail == "" && (err == site.ErrNoAccess || err == site.ErrGone) {
				return nil
			}
			return err
		}
		if detail != "" && t.ID != detail {
			return nil
		}
		ok, err := t.belongs(author)
		if err != nil {
			return err
		}
		if ok {
			p.tweets = append(p.tweets, t)
		} else if detail != "" {
			return site.ErrNoAccess
		}
		return nil
	}
	if detail == "" && strings.HasPrefix(entryID, "tweet-") && cmp.Or(e.Content, e.ItemContent, e.ItemByName, e.Item) == nil && len(e.Items) == 0 {
		return site.ErrIncomplete
	}
	for _, child := range []*entry{e.Content, e.Item, e.ItemContent, e.ItemByName} {
		if err := p.add(child, author, detail, entryID); err != nil {
			return err
		}
	}
	for i := range e.Items {
		if err := p.add(&e.Items[i], author, detail, entryID); err != nil {
			return err
		}
	}
	return nil
}

func (t *timeline) posts(author, detail string) (tweetPage, error) {
	var p tweetPage
	if t == nil {
		return p, site.ErrIncomplete
	}
	if t.Timeline != nil {
		t = t.Timeline
	}
	// 某些时间线末页只剩上下两个游标，没有终止指令。仅在确认没有
	// 任何非游标条目时接受这种结尾，过滤掉转发或回复不等于读到末尾。
	cursorOnly, top := true, false
	for _, ins := range t.Instructions {
		kind := cmp.Or(ins.Type, ins.Typename)
		if kind == "TimelineTerminateTimeline" && strings.EqualFold(ins.Direction, "Bottom") {
			p.last = true
		}
		start := len(p.tweets)
		cursorOnly = cursorOnly && ins.Entry == nil
		if err := p.add(ins.Entry, author, detail, ""); err != nil {
			return tweetPage{}, err
		}
		for _, group := range [][]entry{ins.Entries, ins.ModuleItems, ins.ItemsByName} {
			for i := range group {
				var cursor string
				if c := group[i].Content; c != nil {
					cursor = cmp.Or(c.CursorType, c.CursorByName)
				}
				top = top || cursor == "Top"
				cursorOnly = cursorOnly && (cursor == "Top" || cursor == "Bottom")
				if err := p.add(&group[i], author, detail, ""); err != nil {
					return tweetPage{}, err
				}
			}
		}
		if kind == "TimelinePinEntry" {
			for _, tweet := range p.tweets[start:] {
				tweet.pinned = true
			}
		}
	}
	if detail == "" {
		if !p.last && p.cursor == "" {
			return tweetPage{}, site.ErrIncomplete
		}
		p.last = p.last || cursorOnly && top || strings.HasPrefix(p.cursor, "0|") || strings.HasPrefix(p.cursor, "-1|")
	}
	return p, nil
}

func (p *payload) detail(author, id string) (*tweet, error) {
	if r := cmp.Or(p.Data.TweetResult, p.Data.ByRestID); r != nil {
		if r.Result == nil {
			return nil, site.ErrGone
		}
		t, err := r.Result.unwrap()
		if err != nil {
			return nil, err
		}
		if t.ID != id {
			return nil, site.ErrIncomplete
		}
		ok, err := t.belongs(author)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, site.ErrNoAccess
		}
		return t, nil
	}
	b, err := p.Data.Conversation.posts(author, id)
	if err != nil {
		return nil, err
	}
	if len(b.tweets) == 0 {
		return nil, site.ErrIncomplete
	}
	return b.tweets[0], nil
}
