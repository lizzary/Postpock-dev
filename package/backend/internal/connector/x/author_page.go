package x

import (
	"context"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
)

func onProfile(page pw.Page, name string) bool {
	u := site.HTTPS(page.URL())
	return u != nil && site.Official(page.URL(), "x.com", "www.x.com") && strings.EqualFold(strings.TrimSuffix(u.EscapedPath(), "/"), "/"+name)
}

// A direct load can render tweets without a readable first-page payload.
// When the profile tabs are present, re-enter Posts once through X's own UI.
// Keep the secondary tab's traffic out of the timeline's cursor chain.
func openAuthor(ctx context.Context, page pw.Page, name, detail string, ops []string, profile bool) (initialPage, stream, error) {
	s := observe(page, ops...)
	first, err := openDocument(ctx, page, name, detail)
	if err == nil {
		err = pageAccess(page)
	}
	if err != nil {
		s.close()
		return initialPage{}, stream{}, err
	}
	if detail != "" || first.posts != nil || profile && first.profile != nil {
		return first, s, nil
	}
	select {
	case <-s.ready:
		return first, s, nil
	case <-ctx.Done():
		s.close()
		return initialPage{}, stream{}, ctx.Err()
	case <-time.After(3 * time.Second):
	}
	if err := pageAccess(page); err != nil {
		s.close()
		return initialPage{}, stream{}, err
	}
	if !onProfile(page, name) {
		return first, s, nil
	}
	tabs := func(suffix string) pw.Locator {
		return page.Locator(`main :is([role="tablist"],nav) a[href="/` + name + suffix + `" i]:visible, main a[role="tab"][href="/` + name + suffix + `" i]:visible`).First()
	}
	media := tabs("/media")
	if ok, _ := media.IsVisible(); !ok {
		return first, s, nil
	}
	if ok, _ := tabs("").IsVisible(); !ok || len(s.events) != 0 {
		return first, s, nil
	}
	s.close()
	click := pw.LocatorClickOptions{Timeout: pw.Float(5000)}
	if err := media.Click(click); err != nil {
		return initialPage{}, stream{}, incomplete("作者主页无法切换到媒体标签")
	}
	if err := pageAccess(page); err != nil {
		return initialPage{}, stream{}, err
	}
	if err := ctx.Err(); err != nil {
		return initialPage{}, stream{}, err
	}
	if !onProfile(page, name+"/media") {
		return initialPage{}, stream{}, incomplete("未进入当前作者的媒体标签")
	}
	s = observe(page, ops...)
	if err := tabs("").Click(click); err != nil {
		s.close()
		return initialPage{}, stream{}, incomplete("无法从媒体标签返回作者帖子页")
	}
	if err := pageAccess(page); err != nil {
		s.close()
		return initialPage{}, stream{}, err
	}
	if !onProfile(page, name) {
		s.close()
		return initialPage{}, stream{}, incomplete("返回帖子标签后作者地址不匹配")
	}
	return initialPage{}, s, nil
}

func missingAuthorData(page pw.Page, name string) error {
	if err := pageAccess(page); err != nil {
		return err
	}
	if !onProfile(page, name) {
		return incomplete("作者主页跳转到了其他页面")
	}
	if visible, _ := page.Locator(`main article, main [data-testid="tweet"]`).First().IsVisible(); visible {
		return incomplete("页面已显示帖子，未识别到资料或时间线首屏响应")
	}
	if visible, _ := page.Locator("main").First().IsVisible(); visible {
		return incomplete("作者页已显示，未检测到可见帖子或可识别的首屏响应")
	}
	return incomplete("作者页未显示主体，等待首屏超时")
}
