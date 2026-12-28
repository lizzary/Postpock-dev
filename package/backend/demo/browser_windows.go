package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type browser struct {
	name, exe, proxy string
	headed           bool
}

func defaultIsEdge() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, _ := k.GetStringValue("ProgId")
	return strings.HasPrefix(strings.ToLower(v), "msedge")
}

func findBrowser(choice, proxy string) (browser, error) {
	order := []string{"chrome", "msedge"}
	if choice == "auto" {
		if defaultIsEdge() {
			order[0], order[1] = order[1], order[0]
		}
	} else {
		order = []string{choice}
	}
	for _, name := range order {
		var rel string
		switch name {
		case "chrome":
			rel = `Google\Chrome\Application\chrome.exe`
		case "msedge":
			rel = `Microsoft\Edge\Application\msedge.exe`
		default:
			return browser{}, errors.New("浏览器仅支持 auto、chrome 和 msedge")
		}
		for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
			if root == "" {
				continue
			}
			exe := filepath.Join(root, rel)
			if info, err := os.Stat(exe); err == nil && !info.IsDir() {
				return browser{name: name, exe: exe, proxy: proxy}, nil
			}
		}
	}
	return browser{}, errors.New("未找到所选浏览器，请安装 Chrome 或 Edge")
}

func (b browser) loginArgs(profile, target string) []string {
	args := []string{"--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check",
		"--disable-background-mode", "--new-window"}
	if b.proxy != "" {
		args = append(args, "--proxy-server="+b.proxy)
	}
	return append(args, target)
}

var postMessage = windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")
var errStillOpen = errors.New("专用窗口尚未退出，已停止本次登录")

// Ask only visible Chrome/Edge windows of the exact child process to close normally.
var closeLoginWindow = windows.NewCallback(func(hwnd windows.HWND, wanted *uint32) uintptr {
	var owner uint32
	var class [128]uint16
	if _, err := windows.GetWindowThreadProcessId(hwnd, &owner); err == nil && owner == *wanted && windows.IsWindowVisible(hwnd) {
		_, err := windows.GetClassName(hwnd, &class[0], int32(len(class)))
		if err == nil && windows.UTF16ToString(class[:]) == "Chrome_WidgetWin_1" {
			const wmClose = 0x0010
			postMessage.Call(uintptr(hwnd), wmClose, 0, 0)
		}
	}
	return 1
})

func waitForClose(pid uint32, done <-chan error, report progress) error {
	select {
	case err := <-done:
		return err
	default:
		_ = windows.EnumWindows(closeLoginWindow, unsafe.Pointer(&pid))
	}
	help := time.After(3 * time.Second)
	deadline := time.After(60 * time.Second)
	for {
		select {
		case err := <-done:
			return err
		case <-help:
			report("请手动关闭刚打开的专用浏览器的所有窗口，程序正在等待配置保存")
		case <-deadline:
			return errStillOpen
		}
	}
}

func (b browser) manual(ctx context.Context, site platform, confirm func(context.Context) error,
	report progress, afterClose func(string) error) error {
	profile, err := os.MkdirTemp("", "postpock-"+site.id+"-")
	if err != nil {
		return err
	}
	// Only this newly created directory belongs to this attempt. Never accept a profile path from the CLI.
	inUse := false
	defer func() {
		if inUse || os.RemoveAll(profile) != nil {
			report("临时配置未清理，请关闭专用窗口后删除此目录 %s", profile)
		}
	}()

	cmd := exec.Command(b.exe, b.loginArgs(profile, site.loginURL)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法启动登录窗口: %w", err)
	}
	inUse = true
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	report("请在 %s 专用窗口完成 %s 登录，并进入该平台首页", b.name, site.label)
	report("只在官方网站输入密码和验证码。确认或取消后将尝试关闭这个专用窗口。")
	wait, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	confirmed := confirm(wait)
	closeErr := waitForClose(uint32(cmd.Process.Pid), done, report)
	inUse = errors.Is(closeErr, errStillOpen)
	if closeErr != nil {
		return fmt.Errorf("登录窗口未正常关闭: %w", closeErr)
	}
	if confirmed != nil {
		return confirmed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return afterClose(profile)
}
