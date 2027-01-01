package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"unicode"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/doctext"
)

type console struct {
	store          *store
	dir            string
	lines          <-chan string
	browser, proxy string
	headed         bool
}

func readInput(r io.Reader) <-chan string {
	lines := make(chan string)
	go func() {
		defer close(lines)
		s := bufio.NewScanner(r)
		for s.Scan() {
			lines <- strings.TrimSpace(s.Text())
		}
	}()
	return lines
}

func (c console) ask(ctx context.Context, message string) (string, error) {
	fmt.Print(message)
	select {
	case value, ok := <-c.lines:
		if !ok {
			return "", io.EOF
		}
		return value, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (c console) confirm(ctx context.Context) error {
	for {
		value, err := c.ask(ctx, "\n  [回车] 我已登录    [q] 取消    > ")
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("等待登录超过 10 分钟，已取消")
		}
		if err != nil || strings.EqualFold(value, "q") {
			return errors.New("本次登录已取消")
		}
		if value == "" {
			return nil
		}
	}
}

// Platform-provided names must not contain terminal escape sequences.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func report(format string, args ...any) {
	fmt.Println("  " + clean(fmt.Sprintf(format, args...)))
}

func showAuthors(list []author) {
	if len(list) == 0 {
		report("此账号的作者名单为空")
	}
	for i, a := range list {
		source := "关注"
		if a.Following && a.Supporting {
			source = "关注、赞助"
		} else if a.Supporting {
			source = "赞助"
		}
		report("%4d   %s  @%s  ·  %s", i+1, a.Name, a.Handle, source)
	}
}

func (c console) status(site platform) error {
	row, err := c.store.load(site.id)
	if err != nil {
		return err
	}
	if row == nil {
		report("%-8s  未连接", site.label)
		return nil
	}
	state := "已连接"
	if row.expired {
		state = "连接已失效"
	}
	report("%-8s  %s  ·  %s  ·  %d 位作者  ·  上次成功 %s",
		site.label, state, row.Account.Name, len(row.Authors), row.CheckedAt.Local().Format("2006-01-02 15:04"))
	return nil
}

func (c console) execute(ctx context.Context, op string, site platform) error {
	var previous *connection
	choice := c.browser
	switch op {
	case "status":
		return c.status(site)
	case "disconnect":
		if err := c.store.disconnect(site.id); err != nil {
			return err
		}
		report("已删除 %s 的本地会话和作者名单", site.label)
		return nil
	case "authors", "refresh":
		row, err := c.store.load(site.id)
		if err != nil {
			return err
		}
		if row == nil {
			return fmt.Errorf("%s 尚未连接，请先登录", site.label)
		}
		if op == "authors" {
			report("%s · %s 的本地作者名单", site.label, row.Account.Name)
			showAuthors(row.Authors)
			return nil
		}
		previous = row
		if choice == "auto" {
			choice = row.Browser
		}
	case "login":
		// A new login is independent of any previous account or expired state.
	default:
		return errors.New("未知命令，请使用 -h 查看帮助")
	}
	b, err := findBrowser(choice, c.proxy)
	if err != nil {
		return err
	}
	b.headed = c.headed
	result, err := c.store.connect(ctx, site, b, previous, c.confirm, report)
	if !b.headed && errors.Is(err, errChallenge) {
		return fmt.Errorf("%w。可用 -headed 在有界面浏览器中检查", err)
	}
	if err != nil {
		return err
	}
	showAuthors(result.Authors)
	report("%s 已连接  ·  %s  ·  已保存 %d 位作者", site.label, result.Account.Name, len(result.Authors))
	return nil
}

func (c console) menu(ctx context.Context) error {
	for ctx.Err() == nil {
		fmt.Println("\n  PostPock    连接与同步演示  ·  X 首次获取 v3\n  ──────────────────────────────────────────────────────")
		report("当前浏览器模式  %s    [h] 切换模式", modeName(c.headed))
		for _, site := range platforms {
			if err := c.status(site); err != nil {
				report("%s  %v", site.label, err)
			}
		}
		fmt.Print(`
                  Fanbox       X
  登录或换号        1          2
  刷新作者          3          4
  本地名单          5          6
  断开连接          7          8

  [9] X 获取文章列表并选择拉取    [0] X 本地文章列表与正文

`)
		answer, err := c.ask(ctx, "  输入编号，按 q 退出    > ")
		if err != nil || strings.EqualFold(answer, "q") {
			return nil
		}
		switch strings.ToLower(answer) {
		case "h":
			c.headed = !c.headed
			continue
		case "9", "0":
			op := "flow"
			if answer == "0" {
				op = "posts"
			}
			if err := c.articles(ctx, op, nil); err != nil {
				report("X  ·  %v", err)
			}
			continue
		}
		if len(answer) != 1 || answer[0] < '1' || answer[0] > '8' {
			continue
		}
		i := int(answer[0] - '1')
		site := platforms[i%2]
		op := []string{"login", "refresh", "authors", "disconnect"}[i/2]
		if op == "disconnect" {
			answer, err = c.ask(ctx, "  删除 "+site.label+" 的本地会话与名单？[y/N] ")
			if err != nil || !strings.EqualFold(answer, "y") {
				continue
			}
		}
		if err := c.execute(ctx, op, site); err != nil {
			report("%s  ·  %v", site.label, err)
		}
	}
	return nil
}

func run() error {
	if os.Getenv("DEBUGP") != "" || os.Getenv("PLAYWRIGHT_CLI_PATH") != "" || os.Getenv("PLAYWRIGHT_NODEJS_PATH") != "" {
		return errors.New("请清除 DEBUGP、PLAYWRIGHT_CLI_PATH 和 PLAYWRIGHT_NODEJS_PATH 后重试")
	}
	var c console
	var dir string
	flag.StringVar(&c.browser, "browser", "auto", "auto、chrome 或 msedge")
	flag.BoolVar(&c.headed, "headed", false, "显示校验、刷新、获取列表和拉取的窗口，默认使用无头模式")
	flag.StringVar(&c.proxy, "proxy", "", "可选浏览器代理，例如 http://127.0.0.1:7890")
	flag.StringVar(&dir, "data-dir", "data", "演示连接和文章库目录")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, `PostPock 连接与同步演示  ·  Windows
  postpock-demo [选项]                         进入交互菜单
  postpock-demo [选项] login fanbox|x          登录或切换账号
  postpock-demo [选项] refresh fanbox|x        复用会话，刷新作者
  postpock-demo [选项] authors fanbox|x        查看本地名单
  postpock-demo [选项] status [fanbox|x]       查看本地状态
  postpock-demo [选项] disconnect fanbox|x     删除该平台本地连接与名单
  postpock-demo [选项] list x 作者 [范围]     获取文章列表，范围为 7、30（默认）、all 或 since
  postpock-demo [选项] posts x 作者 [文章ID]  查看本地文章列表或已拉取的正文
  postpock-demo [选项] pull x 作者 文章ID...  从列表拉取选中文章
  作者可填关注名单中的编号或 @用户名
  postpock-demo setup                          预装 Playwright 驱动`)
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 1 && flag.Arg(0) == "setup" {
		return pw.Install(driverOptions())
	}
	if c.proxy != "" {
		u, err := url.Parse(c.proxy)
		if err != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" ||
			(u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
			return errors.New("代理地址仅支持无账号密码的 http、https 或 socks5 地址")
		}
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	c.dir = dir
	c.store, err = openStore(dir)
	if err != nil {
		return err
	}
	defer c.store.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if flag.NArg() == 0 {
		report("数据目录  %s", dir)
		c.lines = readInput(os.Stdin)
		return c.menu(ctx)
	}
	if flag.NArg() == 1 && flag.Arg(0) == "status" {
		return errors.Join(c.status(platforms[0]), c.status(platforms[1]))
	}
	if flag.NArg() >= 3 && strings.EqualFold(flag.Arg(1), "x") {
		switch op := flag.Arg(0); op {
		case "list", "posts", "pull":
			return c.articles(ctx, op, flag.Args()[2:])
		}
	}
	if flag.NArg() == 2 {
		for _, site := range platforms {
			if strings.EqualFold(site.id, flag.Arg(1)) {
				if flag.Arg(0) == "login" {
					c.lines = readInput(os.Stdin)
				}
				return c.execute(ctx, flag.Arg(0), site)
			}
		}
	}
	return errors.New("请指定命令和平台 fanbox 或 x，使用 -h 查看帮助")
}

func main() {
	if doctext.IsWorker() {
		os.Exit(doctext.RunWorker())
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "  "+clean(err.Error()))
		os.Exit(1)
	}
}
