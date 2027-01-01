package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connect"
	"postpock/internal/connector"
)

// One interactive operation uses a fixed browser mode, even on failure.
// As in connect.Batch, each read gets a new page in the same browser context.
type articleSession struct {
	connector.Platform
	store    *store
	previous *connection
	target   author
	bc       pw.BrowserContext
}

func (s *articleSession) Context(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}

func (s *articleSession) current(ctx context.Context) error {
	var ok bool
	err := s.store.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM connections WHERE platform='x' AND version=? AND expired=0)", s.previous.version).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return connect.ErrConflict
	}
	return nil
}

func (s *articleSession) Read(ctx context.Context, read func(context.Context, pw.Page) error) error {
	if err := s.current(ctx); err != nil {
		return err
	}
	page, err := s.bc.NewPage()
	if err != nil {
		return connector.ErrNetwork
	}
	closePage := sync.OnceFunc(func() { _ = page.Close() })
	defer closePage()
	stop := context.AfterFunc(ctx, closePage)
	defer stop()
	err = read(ctx, page)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, connector.ErrSignedOut) {
		_, dbErr := s.store.ExecContext(ctx, "UPDATE connections SET expired=1 WHERE platform='x' AND version=?", s.previous.version)
		return errors.Join(err, dbErr)
	}
	// The scheduler exposes only the public error code. Show the connector's
	// fixed diagnostic before it is reduced to "incomplete".
	if errors.Is(err, connector.ErrIncomplete) && err != connector.ErrIncomplete {
		report("错误详情  ·  %v", err)
	}
	if err != nil {
		return err
	}
	return s.current(ctx)
}

func (s *articleSession) Verify(ctx context.Context) error {
	report("正在核对 X 账号…")
	return s.Read(ctx, func(ctx context.Context, page pw.Page) error {
		me, err := s.Account(ctx, page)
		if err != nil {
			return err
		}
		want := s.previous.Account
		if me.ID != "" && me.ID != want.ID || me.ID == "" && (me.Handle == "" || !strings.EqualFold("@"+me.Handle, want.Name)) {
			report("X 当前账号与演示登录账号不一致，请重新登录")
			return connect.ErrConflict
		}
		report("账号核对通过")
		return nil
	})
}

func (s *articleSession) RosterID(ctx context.Context, handle string) (string, error) {
	if s.target.ID == "" || !strings.EqualFold(s.target.Handle, handle) {
		return "", connector.ErrIncomplete
	}
	return s.target.ID, s.current(ctx)
}

func (s *articleSession) ProfileFor(ctx context.Context, page pw.Page, target connector.Author) (connector.Profile, error) {
	report("首次获取，正在核对作者资料和时间线归属…")
	profile, err := connector.ReadProfile(ctx, s.Platform, page, target)
	if err != nil {
		return connector.Profile{}, err
	}
	if profile.ID != s.target.ID {
		report("作者 ID 与关注名单不一致，请刷新名单后重试")
		return connector.Profile{}, connector.ErrIncomplete
	}
	report("作者 ID 与关注名单一致")
	return profile, nil
}

func (s *articleSession) Posts(ctx context.Context, page pw.Page, a connector.Author, span connector.PostRange, limit *connector.Limiter, progress func(int)) ([]connector.Post, error) {
	if a.ID != s.target.ID {
		return nil, connector.ErrIncomplete
	}
	report("正在读取 X 时间线首屏…")
	pages := 0
	posts, err := s.Platform.Posts(ctx, page, a, span, limit, func(n int) {
		pages++
		report("时间线第 %d 页，范围内累计 %d 篇", pages, n)
		if progress != nil {
			progress(n)
		}
	})
	if err == nil {
		report("时间线读取完成，正在处理资料图片和本地文章列表…")
	}
	return posts, err
}

func (c console) withBrowser(ctx context.Context, s *articleSession, run func() error) error {
	choice := c.browser
	if choice == "auto" {
		choice = s.previous.Browser
	}
	b, err := findBrowser(choice, c.proxy)
	if err != nil {
		return err
	}
	b.headed = c.headed
	report("X  ·  %s  ·  固定使用%s模式", b.name, modeName(b.headed))
	opts := driverOptions()
	if err := pw.Install(opts); err != nil {
		return errors.New("准备 Playwright 驱动失败，请检查网络或运行 setup")
	}
	driver, err := pw.Run(opts)
	if err != nil {
		return errors.New("无法启动 Playwright 驱动")
	}
	defer driver.Stop()
	bc, closeBrowser, err := b.open(driver, "", s.previous)
	if err != nil {
		return errors.New("无法打开已登录的浏览器，请检查浏览器或重新登录")
	}
	defer closeBrowser()
	bc.SetDefaultNavigationTimeout(35000)
	s.bc = bc

	// The CLI runs one operation at a time. Match its browser proxy on the
	// connector's file channel and restore the process default after shutdown.
	if c.proxy != "" {
		proxy, err := url.Parse(c.proxy)
		if err != nil {
			return errors.New("无效的代理地址")
		}
		old := http.DefaultTransport
		base, ok := old.(*http.Transport)
		if !ok {
			return errors.New("无法为文件下载设置代理")
		}
		transport := base.Clone()
		transport.Proxy = http.ProxyURL(proxy)
		http.DefaultTransport = transport
		defer func() { http.DefaultTransport = old; transport.CloseIdleConnections() }()
	}
	if err := run(); err != nil {
		return err
	}
	if err := s.current(ctx); err != nil {
		return err
	}
	state, err := bc.StorageState()
	if err != nil {
		return errors.New("任务已完成，但无法读取更新后的会话")
	}
	next := s.previous.snapshot
	next.State, err = scopedState(platforms[1], state)
	if err != nil {
		return err
	}
	if err := s.store.save(next, s.previous); err != nil {
		return fmt.Errorf("任务已完成，但保存会话失败，%w", err)
	}
	return nil
}
