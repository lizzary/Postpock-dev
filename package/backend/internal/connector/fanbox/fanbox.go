package fanbox

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

const (
	home = "https://www.fanbox.cc/"
	api  = "https://api.fanbox.cc"
)

var (
	handle = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	post   = regexp.MustCompile(`^/posts/([0-9]+)/?$`)
)

type Platform struct{}

func (Platform) Info() site.Info {
	return site.Info{ID: "fanbox", Name: "Fanbox", URL: home, LoginURL: home, AuthorURL: home + "@{id}",
		Domains: []string{"fanbox.cc", "www.fanbox.cc", "api.fanbox.cc"}, ParserVersion: 1,
		FileDomains: []string{"downloads.fanbox.cc", "fanbox.pixiv.net", "i.pximg.net", "s.pximg.net", "pixiv.pximg.net"}}
}

func (Platform) PostID(raw string) (string, bool) {
	u := site.HTTPS(raw)
	if u == nil {
		return "", false
	}
	host, path := strings.ToLower(u.Hostname()), u.EscapedPath()
	if host == "www.fanbox.cc" || host == "fanbox.cc" {
		name, rest, ok := strings.Cut(strings.TrimPrefix(path, "/@"), "/")
		if !ok || !strings.HasPrefix(path, "/@") || !handle.MatchString(name) {
			return "", false
		}
		path = "/" + rest
	} else if name, ok := strings.CutSuffix(host, ".fanbox.cc"); !ok || name == "api" || !handle.MatchString(name) {
		return "", false
	}
	if match := post.FindStringSubmatch(path); match != nil {
		return match[1], true
	}
	return "", false
}

func (Platform) Account(ctx context.Context, page pw.Page) (site.Account, error) {
	if err := site.Navigate(ctx, page, home, "www.fanbox.cc", "fanbox.cc"); err != nil {
		return site.Account{}, err
	}
	value, err := page.Evaluate(`() => {
		const tag = document.querySelector('meta[name="metadata"]')
		if (!tag) return null
		const meta = JSON.parse(tag.content), user = meta.context?.user
		return { loggedIn: meta.urlContext?.user?.isLoggedIn,
			id: String(user?.userId ?? ""), name: user?.name }
	}`)
	if ctx.Err() != nil {
		return site.Account{}, ctx.Err()
	}
	view, _ := value.(map[string]any)
	loggedIn, known := view["loggedIn"].(bool)
	if err != nil || !known {
		return site.Account{}, site.ErrChallenge
	}
	if !loggedIn {
		return site.Account{}, site.ErrSignedOut
	}
	id, _ := view["id"].(string)
	name, _ := view["name"].(string)
	if id == "" {
		return site.Account{}, site.ErrIncomplete
	}
	return site.Account{ID: id, Name: cmp.Or(name, id)}, nil
}

// 只在平台页面中发带凭证的 API 请求，禁止分页地址重定向。
func read(ctx context.Context, page pw.Page, target string, limit *site.Limiter) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !site.Official(target, "api.fanbox.cc") {
		return nil, site.ErrChallenge
	}
	for {
		if limit != nil {
			if err := limit.Wait(ctx); err != nil {
				return nil, err
			}
		}
		if !site.Official(page.URL(), "www.fanbox.cc", "fanbox.cc") {
			if err := site.Navigate(ctx, page, home, "www.fanbox.cc", "fanbox.cc"); err != nil {
				return nil, err
			}
		}
		// Observe the browser response directly. Retry-After isn't exposed to
		// cross-origin scripts unless the server explicitly permits it.
		response, err := page.ExpectResponse(target, func() error {
			_, err := page.Evaluate(`async target => {
				const r = await fetch(target, {credentials:"include", redirect:"error",
					cache:"no-store", signal:AbortSignal.timeout(30000)})
				if (r.ok) await r.arrayBuffer()
			}`, target)
			return err
		}, pw.PageExpectResponseOptions{Timeout: pw.Float(35000)})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil || response == nil {
			return nil, site.ErrNetwork
		}
		switch response.Status() {
		case 404, 410:
			return nil, site.ErrGone
		case 429:
			if retry := site.RetryAfter(response.Headers()["retry-after"]); limit != nil && retry.After(time.Now()) {
				limit.Until(retry)
				continue
			}
		}
		if err := site.Status(response.Status()); err != nil {
			return nil, err
		}
		if strings.HasPrefix(strings.ToLower(response.Headers()["content-type"]), "text/html") {
			return nil, site.ErrChallenge
		}
		raw, err := response.Body()
		if err != nil {
			return nil, site.ErrNetwork
		}
		var data struct{ Body json.RawMessage }
		if json.Unmarshal(raw, &data) != nil || data.Body == nil {
			return nil, site.ErrIncomplete
		}
		return data.Body, nil
	}
}

type creator struct {
	CreatorID     string
	Description   string
	CoverImageURL string
	User          struct {
		UserID        json.Number
		Name, IconURL string
	}
}

func publicImage(raw string) string {
	return site.Image(raw, Platform{}.Info().FileDomains...)
}

func (c creator) author() site.Author {
	return site.Author{ID: c.User.UserID.String(), Name: c.User.Name, Handle: c.CreatorID, AvatarURL: publicImage(c.User.IconURL)}
}

func (Platform) Profile(ctx context.Context, page pw.Page, name string) (site.Profile, error) {
	if err := ctx.Err(); err != nil {
		return site.Profile{}, err
	}
	if !handle.MatchString(name) {
		return site.Profile{}, site.ErrIncomplete
	}
	body, err := read(ctx, page, api+"/creator.get?creatorId="+url.QueryEscape(name), nil)
	if err != nil {
		return site.Profile{}, err
	}
	return parseProfile(body, name)
}

func parseProfile(body []byte, name string) (site.Profile, error) {
	var c creator
	if unpack(body, "creator", &c) != nil {
		return site.Profile{}, site.ErrIncomplete
	}
	a := c.author()
	if !numericID.MatchString(a.ID) || !strings.EqualFold(a.Handle, name) || !handle.MatchString(a.Handle) {
		return site.Profile{}, site.ErrIncomplete
	}
	a.Name = cmp.Or(a.Name, a.Handle)
	return site.Profile{Author: a, URL: home + "@" + a.Handle, Bio: c.Description, HeaderURL: publicImage(c.CoverImageURL)}, nil
}
