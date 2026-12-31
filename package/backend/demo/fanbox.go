package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"time"

	pw "github.com/mxschmitt/playwright-go"
)

const fanboxViewerJS = `() => {
	const node = document.querySelector('meta[name="metadata"]')
	if (!node) return null
	const meta = JSON.parse(node.content)
	const user = meta.context?.user
	return { loggedIn: meta.urlContext?.user?.isLoggedIn,
		id: String(user?.userId ?? ""), name: user?.name ?? "" }
}`

func collectFanbox(ctx context.Context, page pw.Page, report progress) (account, []author, error) {
	if err := navigate(page, "Fanbox 首页", "https://www.fanbox.cc/"); err != nil {
		return account{}, nil, err
	}
	if !official(page.URL(), "www.fanbox.cc", "fanbox.cc") {
		return account{}, nil, errChallenge
	}
	value, err := page.Evaluate(fanboxViewerJS)
	view, _ := value.(map[string]any)
	loggedIn, known := view["loggedIn"].(bool)
	if err != nil || !known {
		return account{}, nil, errors.New("无法识别 Fanbox 登录状态，可能需要页面验证或站点已改版")
	}
	if !loggedIn {
		return account{}, nil, errSignedOut
	}
	id, _ := view["id"].(string)
	name, _ := view["name"].(string)
	if id == "" {
		return account{}, nil, errors.New("Fanbox 未返回当前账号 ID")
	}
	me := account{ID: id, Name: firstNonempty(name, id)}
	report("已确认账号 %s，正在读取关注和赞助名单", me.Name)
	authors, err := fanboxAuthors(ctx, func(target string) (json.RawMessage, error) {
		return fanboxRead(page, target)
	}, report)
	return me, authors, err
}

func fanboxRead(page pw.Page, target string) (json.RawMessage, error) {
	value, err := page.Evaluate(`async target => {
		const r = await fetch(target, {credentials: "include", redirect: "error",
			cache: "no-store", signal: AbortSignal.timeout(30000)})
		return JSON.stringify({status: r.status, body: r.ok ? (await r.json()).body : null})
	}`, target)
	raw, ok := value.(string)
	var response struct {
		Status int
		Body   json.RawMessage
	}
	if err != nil || !ok || json.Unmarshal([]byte(raw), &response) != nil {
		return nil, errors.New("Fanbox 列表请求失败，请检查网络或站点验证")
	}
	return response.Body, statusError(response.Status)
}

var creatorHandle = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type fanboxEntry struct {
	CreatorID string
	User      struct{ Name string }
}

func fanboxAuthors(ctx context.Context, read func(string) (json.RawMessage, error), report progress) ([]author, error) {
	var authors []author
	index := map[string]int{}
	for _, list := range []struct {
		endpoint, label string
		supporting      bool
	}{
		{"creator.listFollowing", "关注", false},
		{"plan.listSupporting", "赞助", true},
	} {
		path := "/" + list.endpoint
		target := "https://api.fanbox.cc" + path
		seen := map[string]bool{}
		for target != "" {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			u, err := url.Parse(target)
			if err != nil || !official(target, "api.fanbox.cc") || u.EscapedPath() != path || u.Fragment != "" || seen[target] {
				return nil, fmt.Errorf("Fanbox %s列表返回无效或重复分页", list.label)
			}
			seen[target] = true
			body, err := read(target)
			if err != nil {
				return nil, fmt.Errorf("读取%s列表: %w", list.label, err)
			}
			var items []fanboxEntry
			target = ""
			if json.Unmarshal(body, &items) != nil {
				var part struct {
					Creators, Plans, Items []fanboxEntry
					NextURL                string
				}
				if json.Unmarshal(body, &part) != nil {
					return nil, fmt.Errorf("无法解析 Fanbox %s列表", list.label)
				}
				items = part.Creators
				if list.supporting {
					items = part.Plans
				}
				if items == nil {
					items = part.Items
				}
				target = part.NextURL
			}
			if items == nil {
				return nil, fmt.Errorf("Fanbox %s列表缺少作者数组", list.label)
			}
			for _, item := range items {
				id := item.CreatorID
				if !creatorHandle.MatchString(id) {
					return nil, fmt.Errorf("Fanbox %s列表存在无效的作者 ID", list.label)
				}
				pos, exists := index[id]
				if !exists {
					pos = len(authors)
					index[id] = pos
					authors = append(authors, author{ID: id, Handle: id})
				}
				a := &authors[pos]
				a.Name = firstNonempty(a.Name, item.User.Name)
				a.Following = a.Following || !list.supporting
				a.Supporting = a.Supporting || list.supporting
			}
			report("%s第 %d 页，合计 %d 位作者", list.label, len(seen), len(authors))
			if target != "" {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(250 * time.Millisecond):
				}
			}
		}
	}
	for i := range authors {
		authors[i].Name = firstNonempty(authors[i].Name, authors[i].Handle)
	}
	return authors, nil
}
