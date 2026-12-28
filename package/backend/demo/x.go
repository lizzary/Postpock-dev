package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"
)

type xEvent struct {
	op  string
	res pw.Response
}

func (e xEvent) isFollowing() bool {
	return e.op == "Following" || e.op == "followingQuery"
}

func (e xEvent) read() (*xPayload, error) {
	if err := statusError(e.res.Status()); err != nil {
		return nil, err
	}
	var payload xPayload
	if err := e.res.JSON(&payload); err != nil {
		return nil, errors.New("无法读取 X 页面数据，请检查网络和站点验证")
	}
	return &payload, payload.check()
}

// Observe only responses requested by the X page. No copied headers, tokens or query IDs.
func observeX(page pw.Page) (<-chan xEvent, <-chan struct{}) {
	events := make(chan xEvent, 32)
	overflow := make(chan struct{}, 1)
	page.OnResponse(func(r pw.Response) {
		if method := r.Request().Method(); method != "GET" && method != "POST" {
			return
		}
		u, err := url.Parse(r.URL())
		if err != nil {
			return
		}
		webAPI := strings.HasPrefix(u.Path, "/i/api/graphql/") && official(r.URL(), "x.com", "www.x.com")
		directAPI := strings.HasPrefix(u.Path, "/graphql/") && official(r.URL(), "api.x.com")
		if !webAPI && !directAPI {
			return
		}
		op := path.Base(u.Path)
		switch op {
		case "HomeTimeline", "HomeLatestTimeline", "Viewer", "Following", "followingQuery":
			select {
			case events <- xEvent{op, r}:
			default:
				select {
				case overflow <- struct{}{}:
				default:
				}
			}
		}
	})
	return events, overflow
}

const xNavJS = `() => {
	if (/^\/(account\/access|i\/flow\/challenge)/.test(location.pathname)) return "challenge!"
	const form = document.querySelector('input[autocomplete="username"], input[name="password"], [data-testid="LoginForm_Login_Button"]')
	if (/^\/(login|i\/flow\/login)(\/|$)/.test(location.pathname)
		|| form?.getClientRects().length) return "login!"
	const visible = node => node?.getClientRects().length
	const profile = document.querySelector('a[data-testid="AppTabBar_Profile_Link"]')
	const switcher = document.querySelector('[data-testid="SideNav_AccountSwitcher_Button"]')
	const handle = link => link.origin === location.origin ? link.pathname.replace(/^\/|\/$/g, "") : ""
	if (visible(profile) && visible(switcher)) return handle(profile)

	// X also serves a navigation bar without test IDs. Only inspect the
	// navigation containing Home, never profile links in timeline posts.
	const nav = document.querySelector('nav a[href="/home"]')?.closest("nav")
	if (!visible(nav)) return ""
	const links = [...nav.querySelectorAll('a[href][aria-label]')].filter(link =>
		visible(link) && /^(Profile|个人资料|個人資料|個人檔案|プロフィール)$/i.test(link.ariaLabel))
	return links.length === 1 ? handle(links[0]) : ""
}`

func xViewer(ctx context.Context, page pw.Page, events <-chan xEvent, overflow <-chan struct{}) (account, error) {
	if err := navigate(page, "X 首页", "https://x.com/home"); err != nil {
		return account{}, err
	}
	var me account
	var authenticated bool
	poll := time.NewTicker(300 * time.Millisecond)
	defer poll.Stop()
	deadline := time.After(35 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return account{}, ctx.Err()
		case <-overflow:
			return account{}, errors.New("X 页面响应过多，无法确认账号")
		case <-deadline:
			if authenticated {
				return account{}, errors.New("X 首页接口已响应，但未识别到个人资料入口")
			}
			return account{}, errors.New("等待 X 首页的账号或时间线数据超时，请检查登录状态或站点验证")
		case e := <-events:
			if e.isFollowing() {
				continue
			}
			body, err := e.read()
			if err != nil {
				return account{}, err
			}
			if body.Data.Home != nil || body.Data.Viewer != nil {
				authenticated = true
			}
			if v := body.Data.Viewer; v != nil {
				me.ID = v.UserResults.Result.ID
			}
		case <-poll.C:
		}
		if !official(page.URL(), "x.com", "www.x.com") {
			return account{}, errChallenge
		}
		value, err := page.Evaluate(xNavJS)
		if err != nil { // Navigation may replace the execution context.
			continue
		}
		handle, _ := value.(string)
		switch handle {
		case "login!":
			return account{}, errSignedOut
		case "challenge!":
			return account{}, errChallenge
		}
		if authenticated && xHandle.MatchString(handle) {
			me.Name = "@" + handle
			return me, nil
		}
	}
}

// On X's screen-name based layout a direct navigation renders page one
// in the document. Following the site's links requests it as JSON instead.
func openXFollowing(page pw.Page, me account) error {
	profile := "/" + strings.TrimPrefix(me.Name, "@")
	following := profile + "/following"
	tab, err := page.Locator(`a[data-testid="AppTabBar_Profile_Link"]`).IsVisible()
	if err != nil {
		return errors.New("无法识别 X 个人资料入口")
	}
	if tab {
		return navigate(page, "X 关注页", "https://x.com"+following)
	}
	opts := pw.LocatorClickOptions{Timeout: pw.Float(15000)}
	if err := page.Locator(`nav:has(a[href="/home"]) a[href="` + profile + `"]`).Click(opts); err != nil {
		return errors.New("无法从 X 首页打开当前账号的个人资料")
	}
	if !official(page.URL(), "x.com", "www.x.com") {
		return errChallenge
	}
	if err := page.Locator(`main a[href="` + following + `"]`).First().Click(opts); err != nil {
		return errors.New("无法从 X 个人资料打开关注页")
	}
	return nil
}

type xVariables struct{ UserID, ScreenName, Cursor string }

func (e xEvent) variables() (xVariables, error) {
	u, _ := url.Parse(e.res.URL())
	var req struct{ Variables xVariables }
	var err error
	if raw := u.Query().Get("variables"); raw != "" {
		err = json.Unmarshal([]byte(raw), &req.Variables)
	} else {
		err = e.res.Request().PostDataJSON(&req)
	}
	if err != nil || (e.op == "Following" && req.Variables.UserID == "") ||
		(e.op == "followingQuery" && !xHandle.MatchString(req.Variables.ScreenName)) {
		return xVariables{}, errors.New("无法确认 X 关注列表所属的账号")
	}
	return req.Variables, nil
}

func collectX(ctx context.Context, page pw.Page, report progress) (account, []author, error) {
	events, overflow := observeX(page)
	me, err := xViewer(ctx, page, events, overflow)
	if err != nil {
		return account{}, nil, err
	}
	report("已确认账号 %s，正在读取关注名单", me.Name)
	if err := openXFollowing(page, me); err != nil {
		return me, nil, err
	}
	var authors []author
	seen, cursors := map[string]bool{}, map[string]bool{}
	cursor := ""
	unavailable := 0
	wheel := time.NewTicker(850 * time.Millisecond)
	defer wheel.Stop()
	deadline := time.NewTimer(35 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return me, nil, ctx.Err()
		case <-overflow:
			return me, nil, errors.New("X 页面响应过多，无法确认关注列表完整")
		case <-deadline.C:
			return me, nil, fmt.Errorf("等待 X 关注列表第 %d 页超时，未保存不完整的名单", len(cursors)+1)
		case <-wheel.C:
			if !official(page.URL(), "x.com", "www.x.com") {
				return me, nil, errChallenge
			}
			if cursor != "" {
				if err := page.Mouse().Wheel(0, 2400); err != nil {
					return me, nil, errors.New("X 关注页面已关闭或无法滚动")
				}
			}
		case e := <-events:
			if !e.isFollowing() {
				continue
			}
			if err := statusError(e.res.Status()); err != nil {
				return me, nil, err
			}
			vars, err := e.variables()
			if err != nil {
				return me, nil, err
			}
			if vars.Cursor != cursor {
				continue
			}
			data, err := e.read()
			if err != nil {
				return me, nil, err
			}
			id, err := data.followingOwner(me, vars)
			if err != nil {
				return me, nil, err
			}
			me.ID = id
			batch, err := data.following()
			if err != nil {
				return me, nil, err
			}
			for _, user := range batch.users {
				if !seen[user.ID] {
					seen[user.ID] = true
					authors = append(authors, user)
				}
			}
			unavailable += batch.unavailable
			cursors[cursor] = true
			report("关注第 %d 页，合计 %d 位作者", len(cursors), len(authors))
			if batch.end {
				if unavailable > 0 {
					report("另有 %d 个不可用账号", unavailable)
				}
				return me, authors, nil
			}
			if cursors[batch.cursor] {
				return me, nil, errors.New("X 重复返回同一分页，无法确认关注列表完整")
			}
			cursor = batch.cursor
			deadline.Reset(35 * time.Second)
		}
	}
}
