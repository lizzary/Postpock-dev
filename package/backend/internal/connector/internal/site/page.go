package site

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"

	pw "github.com/mxschmitt/playwright-go"
)

func HTTPS(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" && u.Port() != "443" {
		return nil
	}
	return u
}

func Official(raw string, hosts ...string) bool {
	u := HTTPS(raw)
	if u == nil {
		return false
	}
	for _, h := range hosts {
		if strings.EqualFold(h, u.Hostname()) {
			return true
		}
	}
	return false
}

// 返回名单用的公开图片地址，丢弃查询参数和片段。
func Image(raw string, hosts ...string) string {
	if !Official(raw, hosts...) {
		return ""
	}
	path, _, _ := strings.Cut(raw, "?")
	path, _, _ = strings.Cut(path, "#")
	return path
}

func Status(status int) error {
	var reason error
	switch status {
	case 200:
		return nil
	case 401:
		reason = ErrSignedOut
	case 403:
		reason = ErrChallenge
	case 429:
		reason = ErrRateLimited
	default:
		reason = ErrNetwork
	}
	return fmt.Errorf("HTTP %d: %w", status, reason)
}

// 空白 403 可能让 Goto 在主文档收到响应后直接报错。错误只保留分类和状态码，
// Playwright 原始错误可能包含账号、请求地址和签名参数。
func Navigate(ctx context.Context, page pw.Page, target string, hosts ...string) error {
	_, err := NavigateResponse(ctx, page, target, hosts...)
	return err
}

// Some layouts embed the first page in the main response and remove its
// script tags before the document is ready. Don't request that page twice.
func NavigateResponse(ctx context.Context, page pw.Page, target string, hosts ...string) (pw.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !Official(target, hosts...) {
		return nil, ErrChallenge
	}
	main := page.MainFrame()
	var failure atomic.Int32
	observe := func(r pw.Response) {
		if r.Status() >= 400 && r.Request().IsNavigationRequest() && r.Request().Frame() == main && Official(r.URL(), hosts...) {
			failure.Store(int32(r.Status()))
		}
	}
	page.OnResponse(observe)
	defer page.RemoveListener("response", observe)
	r, err := page.Goto(target, pw.PageGotoOptions{WaitUntil: pw.WaitUntilStateDomcontentloaded, Timeout: pw.Float(35000)})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || r == nil {
		if code := failure.Load(); code != 0 {
			return nil, Status(int(code))
		}
		return nil, ErrNetwork
	}
	if !Official(r.URL(), hosts...) || !Official(page.URL(), hosts...) {
		return nil, ErrChallenge
	}
	return r, Status(r.Status())
}
