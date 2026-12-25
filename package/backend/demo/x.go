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
		u, err := url.Parse(r.URL())
		if err != nil || !official(r.URL(), "x.com", "www.x.com") || !strings.HasPrefix(u.Path, "/i/api/graphql/") {
			return
		}
		op := path.Base(u.Path)
		switch op {
		case "HomeTimeline", "HomeLatestTimeline", "Viewer", "Following":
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
	const profile = document.querySelector('[data-testid="AppTabBar_Profile_Link"]')
	const button = document.querySelector('[data-testid="SideNav_AccountSwitcher_Button"]')
	if (!profile?.getClientRects().length || !button?.getClientRects().length) return ""
	return new URL(profile.href, location.href).pathname.replace(/^\/|\/$/g, "")
}`

func xViewer(ctx context.Context, page pw.Page, events <-chan xEvent, overflow <-chan struct{}) (account, error) {
	if err := navigate(page, "https://x.com/home"); err != nil {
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
			return account{}, errors.New("未能确认 X 账号，请检查网络、登录状态或站点验证")
		case e := <-events:
			if e.op == "Following" {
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

type xVariables struct{ UserID, Cursor string }

func (e xEvent) variables() (xVariables, error) {
	u, _ := url.Parse(e.res.URL())
	var req struct{ Variables xVariables }
	var err error
	if raw := u.Query().Get("variables"); raw != "" {
		err = json.Unmarshal([]byte(raw), &req.Variables)
	} else {
		err = e.res.Request().PostDataJSON(&req)
	}
	if err != nil || req.Variables.UserID == "" {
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
	target := "https://x.com/" + strings.TrimPrefix(me.Name, "@") + "/following"
	if err := navigate(page, target); err != nil {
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
			if e.op != "Following" {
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
			if id := data.Data.User.Result.ID; (id != "" && id != vars.UserID) || (me.ID != "" && vars.UserID != me.ID) {
				return me, nil, errors.New("X 关注名单的账号与登录账号不一致")
			}
			me.ID = vars.UserID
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
