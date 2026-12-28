package x

import (
	"cmp"
	"encoding/base64"
	"regexp"
	"strings"

	"postpock/internal/connector/internal/site"
)

var (
	handle = regexp.MustCompile(`^[A-Za-z0-9_]{1,15}$`)
	number = regexp.MustCompile(`^[0-9]+$`)
)

// 只提取页面已请求的数据。两个页面布局分别使用
// data.user.result 和 data.user_result_by_screen_name.result。
type payload struct {
	Errors []struct{ Code int }
	Data   struct {
		Home   *struct{}
		Viewer *struct {
			UserResults result `json:"user_results"`
		}
		User         result
		ByName       result       `json:"user_result_by_screen_name"`
		Conversation *timeline    `json:"threaded_conversation_with_injections_v2"`
		TweetResult  *tweetResult `json:"tweetResult"`
		ByRestID     *tweetResult `json:"tweet_result_by_rest_id"`
	}
}

type result struct {
	Result *user
}

type user struct {
	Type string `json:"__typename"`
	ID   string `json:"rest_id"`
	Node string `json:"id"`
	Core struct {
		Handle string `json:"screen_name"`
		Name   string
	}
	Legacy struct {
		ID                string `json:"id_str"`
		Handle            string `json:"screen_name"`
		Name, Description string
		Avatar            string `json:"profile_image_url_https"`
		Banner            string `json:"profile_banner_url"`
	}
	Avatar struct {
		ImageURL string `json:"image_url"`
	}
	Banner struct {
		ImageURL string `json:"image_url"`
	}
	ProfileBio struct{ Description string } `json:"profile_bio"`
	Timeline   *timeline
	TimelineV2 *timeline `json:"timeline_v2"`
	Following  *timeline `json:"following_timeline"`
	Posts      *timeline `json:"posts_timeline"`
	Tweets     *timeline `json:"tweets_timeline"`
	Originals  *timeline `json:"profile_user_originals_timeline"`
}

func (u *user) id() string {
	return cmp.Or(u.ID, u.Legacy.ID, u.nodeID())
}

func (u *user) nodeID() string {
	raw, err := base64.StdEncoding.DecodeString(u.Node)
	if err != nil || !strings.HasPrefix(string(raw), "User:") {
		return ""
	}
	return strings.TrimPrefix(string(raw), "User:")
}

func (u *user) author() (site.Author, error) {
	name, id := cmp.Or(u.Core.Handle, u.Legacy.Handle), u.id()
	if !handle.MatchString(name) || !number.MatchString(id) {
		return site.Author{}, site.ErrIncomplete
	}
	avatar := site.Image(cmp.Or(u.Avatar.ImageURL, u.Legacy.Avatar), "pbs.twimg.com", "abs.twimg.com")
	return site.Author{ID: id, Handle: name, Name: cmp.Or(u.Core.Name, u.Legacy.Name, name), AvatarURL: avatar}, nil
}

func (p *payload) check() error {
	for _, problem := range p.Errors {
		switch problem.Code {
		case 32, 89, 215:
			return site.ErrSignedOut
		case 88:
			return site.ErrRateLimited
		case 326:
			return site.ErrChallenge
		default:
			return site.ErrIncomplete
		}
	}
	return nil
}

func (p *payload) profile(name string) (site.Profile, error) {
	u := cmp.Or(p.Data.User.Result, p.Data.ByName.Result)
	if u == nil {
		return site.Profile{}, site.ErrIncomplete
	}
	a, err := u.author()
	if err != nil || !strings.EqualFold(a.Handle, name) {
		return site.Profile{}, site.ErrIncomplete
	}
	return site.Profile{Author: a, URL: home + a.Handle, HeaderURL: site.Image(cmp.Or(u.Banner.ImageURL, u.Legacy.Banner), "pbs.twimg.com"),
		Bio: cmp.Or(u.ProfileBio.Description, u.Legacy.Description)}, nil
}

type variables struct{ UserID, ScreenName, Cursor, TweetID, FocalTweetID string }

// Following 用数字账号，followingQuery 用用户名并在响应中返回 User:<id> 节点。
// 必须在每一页校验请求和响应，不能将预加载的其他账号名单混进来。
func (p *payload) owner(me site.Account, v variables) (*user, string, error) {
	u, id := p.Data.User.Result, v.UserID
	if v.ScreenName != "" {
		if !strings.EqualFold(me.Handle, v.ScreenName) {
			return nil, "", site.ErrIncomplete
		}
		u = p.Data.ByName.Result
		if u == nil {
			return nil, "", site.ErrIncomplete
		}
		node := u.id()
		if id != "" && id != node || u.Node != "" && u.nodeID() != node {
			return nil, "", site.ErrIncomplete
		}
		id = node
	}
	if u == nil || !number.MatchString(id) || (me.ID != "" && me.ID != id) || (u.id() != "" && u.id() != id) {
		return nil, "", site.ErrIncomplete
	}
	if actual := cmp.Or(u.Core.Handle, u.Legacy.Handle); actual != "" && !strings.EqualFold(actual, me.Handle) {
		return nil, "", site.ErrIncomplete
	}
	return u, id, nil
}

type timeline struct {
	Timeline     *timeline
	Instructions []struct {
		Type, Direction      string
		Typename             string `json:"__typename"`
		Entries, ModuleItems []entry
		ItemsByName          []entry `json:"module_items"`
		Entry                *entry
	}
}

type entry struct {
	EntryID, CursorType, Value string
	EntryByName                string `json:"entry_id"`
	CursorByName               string `json:"cursor_type"`
	PromotedMetadata           *struct{}
	Content, Item, ItemContent *entry
	ItemByName                 *entry `json:"item_content"`
	Items                      []entry
	UserResults                *result      `json:"user_results"`
	TweetResults               *tweetResult `json:"tweet_results"`
}

type batch struct {
	users       []site.Author
	unavailable int
	cursor      string
	end         bool
}

func (b *batch) add(e *entry) error {
	if e == nil || e.PromotedMetadata != nil {
		return nil
	}
	if cmp.Or(e.CursorType, e.CursorByName) == "Bottom" {
		if e.Value == "" || b.cursor != "" {
			return site.ErrIncomplete
		}
		b.cursor = e.Value
		return nil
	}
	if result := e.UserResults; result != nil {
		u := result.Result
		if u == nil || u.Type == "UserUnavailable" || u.Type == "UserTombstone" {
			b.unavailable++
			return nil
		}
		a, err := u.author()
		if err != nil {
			return err
		}
		a.Following = true
		b.users = append(b.users, a)
		return nil
	}
	before := len(b.users) + b.unavailable
	for _, child := range []*entry{e.Content, e.Item, e.ItemContent, e.ItemByName} {
		if err := b.add(child); err != nil {
			return err
		}
	}
	for i := range e.Items {
		if err := b.add(&e.Items[i]); err != nil {
			return err
		}
	}
	if strings.HasPrefix(cmp.Or(e.EntryID, e.EntryByName), "user-") && before == len(b.users)+b.unavailable {
		return site.ErrIncomplete
	}
	return nil
}

func (u *user) following() (batch, error) {
	var b batch
	t := cmp.Or(u.Timeline, u.TimelineV2, u.Following)
	if t == nil {
		return b, site.ErrIncomplete
	}
	if t.Timeline != nil {
		t = t.Timeline
	}
	for _, ins := range t.Instructions {
		if cmp.Or(ins.Type, ins.Typename) == "TimelineTerminateTimeline" && strings.EqualFold(ins.Direction, "Bottom") {
			b.end = true
		}
		if err := b.add(ins.Entry); err != nil {
			return batch{}, err
		}
		for _, group := range [][]entry{ins.Entries, ins.ModuleItems, ins.ItemsByName} {
			for i := range group {
				if err := b.add(&group[i]); err != nil {
					return batch{}, err
				}
			}
		}
	}
	if !b.end && b.cursor == "" {
		return batch{}, site.ErrIncomplete
	}
	b.end = b.end || strings.HasPrefix(b.cursor, "0|") || strings.HasPrefix(b.cursor, "-1|")
	return b, nil
}
