package x

import (
	"cmp"
	"context"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

func (p Platform) Profile(ctx context.Context, page pw.Page, name string) (site.Profile, error) {
	return p.ProfileFor(ctx, page, site.Author{Handle: name})
}

// A profile can be embedded, loaded separately, or omitted when the page
// already carries the timeline. Observe both before navigating.
func (Platform) ProfileFor(ctx context.Context, page pw.Page, target site.Author) (site.Profile, error) {
	if err := ctx.Err(); err != nil {
		return site.Profile{}, err
	}
	if !handle.MatchString(target.Handle) || target.ID != "" && !number.MatchString(target.ID) {
		return site.Profile{}, site.ErrIncomplete
	}
	ops := append([]string{"UserByScreenName", "userByScreenNameQuery", "UserByRestId"}, timelineOperations...)
	first, s, err := openAuthor(ctx, page, target.Handle, "", ops, true)
	if err != nil {
		return site.Profile{}, err
	}
	defer s.close()
	if first.profile != nil {
		return checkedProfile(first.profile, target)
	}
	if first.posts != nil {
		u := first.posts.Data.ByName.Result
		// An unnamed HTML fragment alone cannot link a manual handle to an ID.
		if u != nil && (target.ID != "" || cmp.Or(u.Core.Handle, u.Legacy.Handle) != "") {
			return timelineProfile(first.posts, variables{ScreenName: target.Handle}, target, page.URL())
		}
	}

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return site.Profile{}, ctx.Err()
		case <-deadline.C:
			return site.Profile{}, missingAuthorData(page, target.Handle)
		case <-s.overflow:
			return site.Profile{}, incomplete("作者主页响应过多")
		case <-poll.C:
			if err := pageAccess(page); err != nil {
				return site.Profile{}, err
			}
		case e := <-s.events:
			if err := pageAccess(page); err != nil {
				return site.Profile{}, err
			}
			p, err := e.read()
			if err != nil {
				return site.Profile{}, err
			}
			u := cmp.Or(p.Data.ByName.Result, p.Data.User.Result)
			if e.op == "UserByRestId" && (u == nil || !strings.EqualFold(cmp.Or(u.Core.Handle, u.Legacy.Handle), target.Handle)) {
				// Other profiles may be prefetched in the sidebar.
				continue
			}
			if u != nil && strings.EqualFold(u.Type, "UserUnavailable") {
				return site.Profile{}, site.ErrNoAccess
			}
			if u != nil && u.postsTimeline() != nil {
				v, err := e.variables()
				if err != nil {
					return site.Profile{}, incomplete("时间线请求缺少作者信息")
				}
				if target.ID == "" && cmp.Or(u.Core.Handle, u.Legacy.Handle, v.ScreenName) == "" {
					continue
				}
				return timelineProfile(p, v, target, page.URL())
			}
			return checkedProfile(p, target)
		}
	}
}

func checkedProfile(p *payload, target site.Author) (site.Profile, error) {
	if err := p.check(); err != nil {
		return site.Profile{}, err
	}
	profile, err := p.profile(target.Handle)
	if err != nil || target.ID != "" && profile.ID != target.ID {
		return site.Profile{}, incomplete("资料响应缺少作者标识或与目标作者不匹配")
	}
	return profile, nil
}

// Only trust the owner of the first timeline on the requested profile page.
// A numeric request without a handle needs an independent roster ID. Never
// infer the owner from the first tweet, which could be a repost or an ad.
func timelineProfile(p *payload, v variables, target site.Author, rawURL string) (site.Profile, error) {
	if err := p.check(); err != nil {
		return site.Profile{}, err
	}
	u := site.HTTPS(rawURL)
	if u == nil || !site.Official(rawURL, "x.com", "www.x.com") || !strings.EqualFold(strings.TrimSuffix(u.EscapedPath(), "/"), "/"+target.Handle) || v.Cursor != "" {
		return site.Profile{}, incomplete("未在目标作者主页获得时间线首屏")
	}
	owner, id, err := p.owner(site.Account{ID: target.ID, Handle: target.Handle}, v)
	if err != nil || owner.postsTimeline() == nil {
		return site.Profile{}, incomplete("首屏时间线作者缺失或与关注名单不匹配")
	}
	if strings.EqualFold(owner.Type, "UserUnavailable") {
		return site.Profile{}, site.ErrNoAccess
	}
	if target.ID == "" && cmp.Or(owner.Core.Handle, owner.Legacy.Handle, v.ScreenName) == "" {
		return site.Profile{}, incomplete("仅有数字 ID，无法确认时间线所属用户名")
	}
	if _, err := owner.postsTimeline().posts(id, ""); err != nil {
		return site.Profile{}, incomplete("作者主页时间线缺少有效条目或结束标记")
	}
	// Fill only the identity already verified by owner. Copy before adding
	// missing fields so the original response stays unchanged.
	copyUser := *owner
	copyUser.ID = id
	copyUser.Core.Handle = cmp.Or(owner.Core.Handle, owner.Legacy.Handle, target.Handle)
	copyUser.Core.Name = cmp.Or(owner.Core.Name, owner.Legacy.Name, target.Name)
	var source payload
	source.Data.User.Result = &copyUser
	return source.profile(target.Handle)
}
