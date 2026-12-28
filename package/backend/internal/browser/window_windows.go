// Package browser runs dedicated login windows and Playwright sessions.
package browser

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"postpock/internal/host"
)

type Window interface {
	Done() <-chan struct{}
	Close()
}

type loginWindow struct {
	process *os.Process
	done    chan struct{}
	closing sync.Once
}

func (w *loginWindow) Done() <-chan struct{} { return w.done }
func (w *loginWindow) Close() {
	// Cancellation may arrive between process creation and the first visible
	// window. Once a close message is posted, leave any dialog to the user.
	w.closing.Do(func() {
		go func() {
			deadline := time.NewTimer(3 * time.Second)
			defer deadline.Stop()
			for !host.CloseBrowserWindows(w.process) {
				select {
				case <-w.done:
					return
				case <-deadline.C:
					return
				case <-time.After(100 * time.Millisecond):
				}
			}
		}()
	})
}

func browserOrder(choice, preferred string) []string {
	if choice != "auto" {
		return []string{choice}
	}
	if preferred == "msedge" {
		return []string{"msedge", "chrome"}
	}
	return []string{"chrome", "msedge"}
}

func executable(choice string) (string, error) {
	var relative string
	switch choice {
	case "chrome":
		relative = `Google\Chrome\Application\chrome.exe`
	case "msedge":
		relative = `Microsoft\Edge\Application\msedge.exe`
	default:
		return "", errors.New("unsupported browser")
	}
	paths := []string{host.RegisteredBrowser(filepath.Base(relative))}
	for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		if dir := os.Getenv(key); filepath.IsAbs(dir) {
			paths = append(paths, filepath.Join(dir, relative))
		}
	}
	for _, candidate := range paths {
		if st, err := os.Stat(candidate); err == nil && st.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", errors.New("browser executable missing")
}

func (m *Manager) Choose(preferred string) (string, error) {
	if preferred != "chrome" && preferred != "msedge" {
		preferred = host.DefaultBrowser()
	}
	for _, name := range browserOrder(m.choice, preferred) {
		if _, err := executable(name); err == nil {
			return name, nil
		}
	}
	return "", errors.New("Chrome or Edge installation required")
}

func loginArgs(profile, loginURL string) []string {
	// Keep this a normal browser. Automation flags would change the login flow.
	return []string{
		"--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check",
		"--disable-background-mode", "--new-window", loginURL,
	}
}

// Open takes an attempt's new, dedicated profile, never the user's existing one.
func (m *Manager) Open(choice, profile, loginURL string) (Window, error) {
	exe, err := executable(choice)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(profile) {
		return nil, errors.New("missing dedicated login profile")
	}
	cmd := exec.Command(exe, loginArgs(profile, loginURL)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return nil, errors.New("start login window")
	}
	w := &loginWindow{process: cmd.Process, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(w.done)
	}()
	return w, nil
}
