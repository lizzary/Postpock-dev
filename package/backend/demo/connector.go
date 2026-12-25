package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	pw "github.com/mxschmitt/playwright-go"
)

var (
	errSignedOut = errors.New("平台确认未登录或登录已失效，请重新登录")
	errRateLimit = errors.New("平台限制了请求频率，请稍后刷新")
	errChallenge = errors.New("平台要求额外验证或限制了访问，请在登录窗口检查")
)

type account struct{ ID, Name string }
type author struct {
	ID, Handle, Name      string
	Following, Supporting bool
}

type platform struct {
	id, label, loginURL, domain string
	collect                     func(context.Context, pw.Page, progress) (account, []author, error)
}

type progress func(string, ...any)

func firstNonempty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

var platforms = []platform{
	{"fanbox", "Fanbox", "https://www.fanbox.cc/", "fanbox.cc", collectFanbox},
	{"x", "X", "https://x.com/i/flow/login", "x.com", collectX},
}

func official(raw string, hosts ...string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" && u.Port() != "443" {
		return false
	}
	for _, host := range hosts {
		if strings.EqualFold(u.Hostname(), host) {
			return true
		}
	}
	return false
}

func statusError(code int) error {
	switch code {
	case 200:
		return nil
	case 401:
		return errSignedOut
	case 403:
		return errChallenge
	case 429:
		return errRateLimit
	default:
		return fmt.Errorf("平台返回 HTTP %d，无法完成读取", code)
	}
}

func navigate(page pw.Page, target string) error {
	res, err := page.Goto(target, pw.PageGotoOptions{WaitUntil: pw.WaitUntilStateDomcontentloaded})
	if err != nil || res == nil {
		return errors.New("页面加载失败，请检查网络和代理设置")
	}
	return statusError(res.Status())
}
