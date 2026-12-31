package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"

	pw "github.com/mxschmitt/playwright-go"
)

var (
	errSignedOut = errors.New("平台确认未登录或登录已失效，请重新登录")
	errRateLimit = errors.New("平台限制了请求频率，请稍后刷新")
	errChallenge = errors.New("平台要求额外验证或限制了访问")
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
		return fmt.Errorf("HTTP 401，%w", errSignedOut)
	case 403:
		return fmt.Errorf("HTTP 403，%w", errChallenge)
	case 429:
		return fmt.Errorf("HTTP 429，%w", errRateLimit)
	default:
		return fmt.Errorf("平台返回 HTTP %d，无法完成读取", code)
	}
}

var chromiumErrorCode = regexp.MustCompile(`\bnet::ERR_[A-Z0-9_]+\b`)

// Playwright errors include the full navigation URL and may contain account data.
func navigationError(err error) error {
	switch {
	case err == nil:
		return errors.New("浏览器未返回主文档响应")
	case errors.Is(err, pw.ErrTimeout):
		return errors.New("等待页面响应或加载完成超时")
	case errors.Is(err, pw.ErrTargetClosed):
		return errors.New("浏览器窗口已关闭")
	}
	if code := chromiumErrorCode.FindString(err.Error()); code != "" {
		return fmt.Errorf("浏览器报告 %s", code)
	}
	return errors.New("浏览器未能完成页面导航")
}

func navigate(page pw.Page, label, target string) error {
	// For an empty HTTP error response Chromium can emit "response" and
	// then fail Goto with ERR_HTTP_RESPONSE_CODE_FAILURE and no Response.
	var failedStatus atomic.Int32
	main := page.MainFrame()
	onResponse := func(r pw.Response) {
		req := r.Request()
		if r.Status() >= 400 && req.IsNavigationRequest() && req.Frame() == main && r.URL() == target {
			failedStatus.Store(int32(r.Status()))
		}
	}
	page.OnResponse(onResponse)
	defer page.RemoveListener("response", onResponse)

	res, err := page.Goto(target, pw.PageGotoOptions{WaitUntil: pw.WaitUntilStateDomcontentloaded})
	if err == nil && res != nil {
		err = statusError(res.Status())
	} else if code := failedStatus.Load(); code != 0 {
		err = statusError(int(code))
	} else {
		err = navigationError(err)
	}
	if err != nil {
		return fmt.Errorf("%s加载失败，%w", label, err)
	}
	return nil
}
