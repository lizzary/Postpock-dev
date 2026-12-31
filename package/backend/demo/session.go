package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	backendbrowser "postpock/internal/browser"
)

// Use the development build's driver and media tools when available. Never
// look for executables in the user-selected article or connection directory.
func programDir() string {
	exe, err := os.Executable()
	if err != nil {
		return os.DevNull
	}
	dir := filepath.Dir(exe)
	bin := filepath.Join(dir, "..", "bin")
	if backendbrowser.DriverInstalled(bin) {
		return bin
	}
	return dir
}

func driverOptions() *pw.RunOptions {
	opts := &pw.RunOptions{SkipInstallBrowsers: true, Logger: slog.New(slog.DiscardHandler)}
	if bin := programDir(); os.Getenv("PLAYWRIGHT_DRIVER_PATH") == "" && backendbrowser.DriverInstalled(bin) {
		if d, err := pw.NewDriver(opts); err == nil {
			opts.DriverDirectory = filepath.Join(bin, "dependence", "playwright", d.Version)
		}
	}
	return opts
}

func modeName(headed bool) string {
	if headed {
		return "有界面"
	}
	return "无头"
}

// Start one verification browser, headless by default. A fresh login uses the dedicated profile;
// a later refresh uses only the previously saved, platform-scoped state.
func (b browser) open(driver *pw.Playwright, profile string, previous *connection) (pw.BrowserContext, func(), error) {
	var proxy *pw.Proxy
	if b.proxy != "" {
		proxy = &pw.Proxy{Server: b.proxy}
	}
	if previous == nil {
		if profile == "" {
			return nil, nil, errors.New("缺少专用登录目录")
		}
		bc, err := driver.Chromium.LaunchPersistentContext(profile, pw.BrowserTypeLaunchPersistentContextOptions{
			ExecutablePath: &b.exe, Headless: pw.Bool(!b.headed), ChromiumSandbox: pw.Bool(true),
			AcceptDownloads: pw.Bool(false), Proxy: proxy,
		})
		if err != nil {
			return nil, nil, errors.New("无法接管专用登录目录，请确认窗口已关闭")
		}
		return bc, func() { _ = bc.Close() }, nil
	}

	var state pw.OptionalStorageState
	if err := json.Unmarshal(previous.State, &state); err != nil {
		return nil, nil, errors.New("无法恢复保存的登录状态，请重新登录")
	}
	instance, err := driver.Chromium.Launch(pw.BrowserTypeLaunchOptions{
		ExecutablePath: &b.exe, Headless: pw.Bool(!b.headed), ChromiumSandbox: pw.Bool(true), Proxy: proxy,
	})
	if err != nil {
		return nil, nil, errors.New("后台浏览器启动失败，请检查浏览器和代理设置")
	}
	bc, err := instance.NewContext(pw.BrowserNewContextOptions{StorageState: &state, AcceptDownloads: pw.Bool(false)})
	if err != nil {
		_ = instance.Close()
		return nil, nil, errors.New("后台浏览器无法载入本地会话")
	}
	return bc, func() {
		_ = bc.Close()
		_ = instance.Close()
	}, nil
}

// Keep the target site only. Login redirects can also leave unrelated identity-provider data.
func scopedState(site platform, state *pw.StorageState) (json.RawMessage, error) {
	allowed := map[string]bool{site.domain: true, "www." + site.domain: true, "api." + site.domain: true}
	filtered := pw.StorageState{Cookies: []pw.Cookie{}, Origins: []pw.Origin{}}
	for _, cookie := range state.Cookies {
		if allowed[strings.TrimPrefix(strings.ToLower(cookie.Domain), ".")] {
			filtered.Cookies = append(filtered.Cookies, cookie)
		}
	}
	for _, origin := range state.Origins {
		if official(origin.Origin, site.domain, "www."+site.domain) {
			filtered.Origins = append(filtered.Origins, origin)
		}
	}
	if len(filtered.Cookies) == 0 {
		return nil, errors.New("未找到当前平台可保存的登录状态")
	}
	return json.Marshal(filtered)
}

func readSnapshot(ctx context.Context, bc pw.BrowserContext, site platform, browserName string, report progress) (snapshot, error) {
	var next snapshot
	page, err := bc.NewPage()
	if err != nil {
		return next, errors.New("无法创建后台页面")
	}
	defer page.Close()
	stop := context.AfterFunc(ctx, func() { _ = page.Close() })
	defer stop()
	page.SetDefaultNavigationTimeout(35000)
	me, authors, err := site.collect(ctx, page, report)
	if err != nil {
		return next, err
	}
	if me.ID == "" {
		return next, errors.New("未识别到当前账号，请重新登录")
	}
	state, err := bc.StorageState()
	if err != nil {
		return next, errors.New("读取平台会话失败")
	}
	data, err := scopedState(site, state)
	if err != nil {
		return next, err
	}
	return snapshot{Platform: site.id, Browser: browserName, CheckedAt: time.Now(), Account: me, Authors: authors, State: data}, nil
}

func (s *store) collect(ctx context.Context, bc pw.BrowserContext, site platform, browserName string,
	previous *connection, report progress) (snapshot, error) {
	next, err := readSnapshot(ctx, bc, site, browserName, report)
	if ctx.Err() != nil {
		return snapshot{}, ctx.Err()
	}
	if err != nil {
		if previous != nil && errors.Is(err, errSignedOut) {
			_, dbErr := s.Exec("UPDATE connections SET expired=1 WHERE platform=? AND version=?", site.id, previous.version)
			err = errors.Join(err, dbErr)
		}
		return snapshot{}, err
	}
	if previous != nil && next.Account.ID != previous.Account.ID {
		return snapshot{}, errors.New("刷新时账号发生变化，原有连接已保留。请使用重新登录切换账号")
	}
	if err := s.save(next, previous); err != nil {
		return snapshot{}, fmt.Errorf("本地保存失败: %w", err)
	}
	return next, nil
}

func (s *store) connect(ctx context.Context, site platform, b browser, previous *connection,
	confirm func(context.Context) error, report progress) (snapshot, error) {
	var result snapshot
	report("准备 %s 和 Playwright 驱动，首次运行可能需要下载驱动", b.name)
	if err := pw.Install(driverOptions()); err != nil {
		return result, fmt.Errorf("准备 Playwright 驱动失败: %w", err)
	}
	run := func(profile string) error {
		report("正在使用%s浏览器确认 %s 账号并读取作者列表…", modeName(b.headed), site.label)
		driver, err := pw.Run(driverOptions())
		if err != nil {
			return fmt.Errorf("无法启动 Playwright: %w", err)
		}
		defer driver.Stop()
		bc, closeBrowser, err := b.open(driver, profile, previous)
		if err != nil {
			return err
		}
		defer closeBrowser()
		runCtx, cancel := context.WithTimeout(ctx, 20*time.Minute)
		defer cancel()
		result, err = s.collect(runCtx, bc, site, b.name, previous, report)
		return err
	}
	var err error
	if previous != nil {
		err = run("")
	} else {
		err = b.manual(ctx, site, confirm, report, run)
	}
	return result, err
}
