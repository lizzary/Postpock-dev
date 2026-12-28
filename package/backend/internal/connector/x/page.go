package x

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

const (
	home    = "https://x.com/"
	timeout = 35 * time.Second
)

type Platform struct{}

func (Platform) Info() site.Info {
	return site.Info{ID: "x", Name: "X", URL: home, LoginURL: home + "i/flow/login", AuthorURL: home + "{id}",
		Domains: []string{"x.com", "www.x.com", "api.x.com"}, HeadedFallback: true,
		FileDomains: []string{"pbs.twimg.com", "video.twimg.com", "abs.twimg.com"}, ParserVersion: 1, LimitedHistory: true}
}

var postPath = regexp.MustCompile(`^/(?:[A-Za-z0-9_]{1,15}/status(?:es)?|i/web/status)/([0-9]+)(?:/(?:photo|video)/[0-9]+)?/?$`)

func (Platform) PostID(raw string) (string, bool) {
	if !site.Official(raw, "x.com", "www.x.com", "mobile.x.com", "twitter.com", "www.twitter.com", "mobile.twitter.com") {
		return "", false
	}
	u, _ := url.Parse(raw)
	if match := postPath.FindStringSubmatch(u.EscapedPath()); match != nil {
		return match[1], true
	}
	return "", false
}

type response struct {
	op  string
	res pw.Response
}

func (r response) read() (*payload, error) {
	if err := site.Status(r.res.Status()); err != nil {
		return nil, err
	}
	var p payload
	if err := r.res.JSON(&p); err != nil {
		return nil, site.ErrIncomplete
	}
	return &p, p.check()
}

func (r response) variables() (variables, error) {
	u, _ := url.Parse(r.res.URL())
	var req struct{ Variables variables }
	var err error
	if raw := u.Query().Get("variables"); raw != "" {
		err = json.Unmarshal([]byte(raw), &req.Variables)
	} else {
		err = r.res.Request().PostDataJSON(&req)
	}
	v := req.Variables
	if err != nil || (r.op == "Following" && !number.MatchString(v.UserID)) ||
		(r.op == "followingQuery" && !handle.MatchString(v.ScreenName)) {
		return variables{}, site.ErrIncomplete
	}
	return v, nil
}

type stream struct {
	events   chan response
	overflow chan struct{}
	close    func()
}

// 在触发导航前注册，离开步骤时立即移除。Playwright 事件回调不能等页面
// RPC 返回，读取响应体和解析工作交给页面的调用者。
func observe(page pw.Page, ops ...string) stream {
	s := stream{events: make(chan response, 32), overflow: make(chan struct{}, 1)}
	listener := func(r pw.Response) {
		if method := r.Request().Method(); method != "GET" && method != "POST" {
			return
		}
		u, err := url.Parse(r.URL())
		if err != nil {
			return
		}
		web := strings.HasPrefix(u.Path, "/i/api/graphql/") && site.Official(r.URL(), "x.com", "www.x.com")
		direct := strings.HasPrefix(u.Path, "/graphql/") && site.Official(r.URL(), "api.x.com")
		op := path.Base(u.Path)
		if !(web || direct) || !slices.Contains(ops, op) {
			return
		}
		select {
		case s.events <- response{op, r}:
		default:
			select {
			case s.overflow <- struct{}{}:
			default:
			}
		}
	}
	s.close = func() { page.RemoveListener("response", listener) }
	page.OnResponse(listener)
	return s
}

const navigation = `() => {
	if (/^\/(account\/access|i\/flow\/challenge)/.test(location.pathname)) return "challenge!"
	const visible = node => node?.getClientRects().length
	const form = document.querySelector('input[autocomplete="username"], input[name="password"], [data-testid="LoginForm_Login_Button"]')
	if (/^\/(login|i\/flow\/login)(\/|$)/.test(location.pathname) || visible(form)) return "login!"
	const profile = document.querySelector('a[data-testid="AppTabBar_Profile_Link"]')
	const account = document.querySelector('[data-testid="SideNav_AccountSwitcher_Button"]')
	const handle = a => a.origin === location.origin ? a.pathname.replace(/^\/|\/$/g, "") : ""
	if (visible(profile) && visible(account)) return handle(profile)
	const nav = document.querySelector('nav a[href="/home"]')?.closest("nav")
	if (!visible(nav)) return ""
	const links = [...nav.querySelectorAll('a[href][aria-label]')].filter(a =>
		visible(a) && /^(Profile|个人资料|個人資料|個人檔案|プロフィール)$/i.test(a.ariaLabel))
	return links.length === 1 ? handle(links[0]) : ""
}`

func (Platform) Account(ctx context.Context, page pw.Page) (site.Account, error) {
	if err := ctx.Err(); err != nil {
		return site.Account{}, err
	}
	s := observe(page, "HomeTimeline", "HomeLatestTimeline", "Viewer")
	defer s.close()
	if err := site.Navigate(ctx, page, home+"home", "x.com", "www.x.com"); err != nil {
		return site.Account{}, err
	}
	poll := time.NewTicker(300 * time.Millisecond)
	defer poll.Stop()
	deadline := time.After(timeout)
	authenticated := false
	var me site.Account
	for {
		select {
		case <-ctx.Done():
			return site.Account{}, ctx.Err()
		case <-s.overflow:
			return site.Account{}, site.ErrIncomplete
		case <-deadline:
			return site.Account{}, site.ErrIncomplete
		case e := <-s.events:
			p, err := e.read()
			if err != nil {
				return site.Account{}, err
			}
			if p.Data.Home != nil {
				authenticated = true
			}
			if v := p.Data.Viewer; v != nil && v.UserResults.Result != nil {
				u := v.UserResults.Result
				if number.MatchString(u.id()) {
					authenticated = true
					me = site.Account{ID: u.id(), Handle: cmp.Or(u.Core.Handle, u.Legacy.Handle), Name: cmp.Or(u.Core.Name, u.Legacy.Name)}
				}
			}
		case <-poll.C:
		}
		if !site.Official(page.URL(), "x.com", "www.x.com") {
			return site.Account{}, site.ErrChallenge
		}
		// 重定向期间当前文档可能被替换。
		value, err := page.Evaluate(navigation)
		if err != nil {
			continue
		}
		name, _ := value.(string)
		switch name {
		case "login!":
			return site.Account{}, site.ErrSignedOut
		case "challenge!":
			return site.Account{}, site.ErrChallenge
		}
		if authenticated && handle.MatchString(name) {
			if me.Handle != "" && !strings.EqualFold(me.Handle, name) {
				return site.Account{}, site.ErrIncomplete
			}
			me.Handle = name
			me.Name = cmp.Or(me.Name, "@"+name)
			return me, nil
		}
	}
}

func (Platform) Profile(ctx context.Context, page pw.Page, name string) (site.Profile, error) {
	if err := ctx.Err(); err != nil {
		return site.Profile{}, err
	}
	if !handle.MatchString(name) {
		return site.Profile{}, site.ErrIncomplete
	}
	s := observe(page, "UserByScreenName", "profileQuery", "userByScreenNameQuery")
	defer s.close()
	first, err := openDocument(ctx, page, name, "")
	if err != nil {
		return site.Profile{}, err
	}
	if first.profile != nil {
		return first.profile.profile(name)
	}
	select {
	case <-ctx.Done():
		return site.Profile{}, ctx.Err()
	case <-time.After(timeout):
		return site.Profile{}, site.ErrIncomplete
	case <-s.overflow:
		return site.Profile{}, site.ErrIncomplete
	case e := <-s.events:
		p, err := e.read()
		if err != nil {
			return site.Profile{}, err
		}
		return p.profile(name)
	}
}
