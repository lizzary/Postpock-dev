package x

import (
	"context"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

// 新布局直接打开关注页会把第一屏放进 HTML，滚动后才请求第二页。
// 从首页导航栏进入个人资料，再点击关注链接，才能从第一页起观察完整响应。
func openFollowing(ctx context.Context, page pw.Page, name string) error {
	if !site.Official(page.URL(), "x.com", "www.x.com") {
		return site.ErrChallenge
	}
	if !handle.MatchString(name) {
		return site.ErrIncomplete
	}
	tab, err := page.Locator(`a[data-testid="AppTabBar_Profile_Link"]`).IsVisible()
	if err != nil {
		return site.ErrIncomplete
	}
	if tab {
		return site.Navigate(ctx, page, home+name+"/following", "x.com", "www.x.com")
	}
	opts := pw.LocatorClickOptions{Timeout: pw.Float(15000)}
	if err := page.Locator(`nav:has(a[href="/home"]) a[href="/` + name + `"]`).Click(opts); err != nil {
		return site.ErrIncomplete
	}
	if !site.Official(page.URL(), "x.com", "www.x.com") {
		return site.ErrChallenge
	}
	if err := page.Locator(`main a[href="/` + name + `/following"]`).First().Click(opts); err != nil {
		return site.ErrIncomplete
	}
	return nil
}

func (Platform) Authors(ctx context.Context, page pw.Page, me *site.Account, progress func(int)) ([]site.Author, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := observe(page, "Following", "followingQuery")
	defer s.close()
	if err := openFollowing(ctx, page, me.Handle); err != nil {
		return nil, err
	}
	return collect(ctx, s, me, progress, func() error {
		if !site.Official(page.URL(), "x.com", "www.x.com") {
			return site.ErrChallenge
		}
		if err := page.Mouse().Wheel(0, 2400); err != nil {
			return site.ErrNetwork
		}
		return nil
	})
}

func collect(ctx context.Context, s stream, me *site.Account, progress func(int), scroll func() error) ([]site.Author, error) {
	owner := *me
	list := []site.Author{}
	seen, cursors := make(map[string]bool), make(map[string]bool)
	cursor := ""
	wheel := time.NewTicker(850 * time.Millisecond)
	defer wheel.Stop()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-s.overflow:
			return nil, site.ErrIncomplete
		case <-deadline.C:
			return nil, site.ErrIncomplete
		case <-wheel.C:
			if cursor != "" {
				if err := scroll(); err != nil {
					return nil, err
				}
			}
		case e := <-s.events:
			p, err := e.read()
			if err != nil {
				return nil, err
			}
			v, err := e.variables()
			if err != nil || v.Cursor != cursor {
				return nil, site.ErrIncomplete
			}
			u, id, err := p.owner(owner, v)
			if err != nil {
				return nil, err
			}
			b, err := u.following()
			if err != nil {
				return nil, err
			}
			cursors[cursor] = true
			if b.cursor != "" && cursors[b.cursor] {
				return nil, site.ErrIncomplete
			}
			owner.ID = id
			for _, a := range b.users {
				if !seen[a.ID] {
					seen[a.ID] = true
					list = append(list, a)
				}
			}
			if progress != nil {
				progress(len(list))
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if b.end {
				me.ID = owner.ID
				return list, nil
			}
			cursor = b.cursor
			deadline.Reset(timeout)
		}
	}
}
