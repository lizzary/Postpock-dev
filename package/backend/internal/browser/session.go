package browser

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"path/filepath"
	"sync"

	pw "github.com/mxschmitt/playwright-go"
)

// Session owns one browser and driver. Each operation gets a separate page.
type Session interface {
	NewPage() (pw.Page, error)
	State() ([]byte, error)
	Close()
}

type session struct {
	driver   *pw.Playwright
	instance pw.Browser
	context  pw.BrowserContext
	once     sync.Once
}

var startMu sync.Mutex

func startDriver(dir string) (*pw.Playwright, error) {
	// In playwright-go v0.6401.0, setting Stderr also redirects the standard
	// logger. Restore it before another start, without concurrently resetting
	// the binding's global logger while another platform is using it.
	startMu.Lock()
	defer startMu.Unlock()
	defer log.SetOutput(log.Writer())
	return pw.Run(&pw.RunOptions{DriverDirectory: dir, Stdout: io.Discard, Stderr: io.Discard})
}

// Launch uses a dedicated profile for the login handoff or restores a filtered
// state in a fresh context. The caller owns the session after launch returns.
func (m *Manager) Launch(ctx context.Context, choice, profile string, state []byte, headed bool) (Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	exe, err := executable(choice)
	if err != nil {
		return nil, err
	}
	var previous pw.OptionalStorageState
	if profile == "" {
		if json.Unmarshal(state, &previous) != nil || len(previous.Cookies) == 0 {
			return nil, errors.New("invalid browser state")
		}
	} else if !filepath.IsAbs(profile) || len(state) != 0 {
		return nil, errors.New("invalid login profile")
	}
	if err := checkDriver(); err != nil {
		return nil, err
	}
	driver, err := startDriver(m.dir)
	if err != nil {
		return nil, errors.New("start Playwright driver")
	}
	if err := ctx.Err(); err != nil {
		_ = driver.Stop()
		return nil, err
	}
	// Stop the driver to interrupt a pending launch. Do not leave a cancellation
	// callback attached to a shared browser after handing it to the lease pool.
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = driver.Stop()
		close(stopped)
	})
	s := &session{driver: driver}
	if profile != "" {
		s.context, err = driver.Chromium.LaunchPersistentContext(profile, pw.BrowserTypeLaunchPersistentContextOptions{
			ExecutablePath: &exe, Headless: pw.Bool(!headed), ChromiumSandbox: pw.Bool(true),
			AcceptDownloads: pw.Bool(false), Timeout: pw.Float(35000),
		})
	} else {
		s.instance, err = driver.Chromium.Launch(pw.BrowserTypeLaunchOptions{
			ExecutablePath: &exe, Headless: pw.Bool(!headed), ChromiumSandbox: pw.Bool(true), Timeout: pw.Float(35000),
		})
		if err == nil {
			s.context, err = s.instance.NewContext(pw.BrowserNewContextOptions{
				StorageState: &previous, AcceptDownloads: pw.Bool(false),
			})
		}
	}
	if !stop() {
		<-stopped
		return nil, ctx.Err()
	}
	if ctx.Err() != nil {
		s.Close()
		return nil, ctx.Err()
	}
	// Playwright errors may contain URLs, request data and profile paths.
	if err != nil {
		s.Close()
		return nil, errors.New("open browser context")
	}
	s.context.SetDefaultNavigationTimeout(35000)
	return s, nil
}

func (s *session) NewPage() (pw.Page, error) {
	page, err := s.context.NewPage()
	if err != nil {
		return nil, errors.New("open platform page")
	}
	return page, nil
}

func (s *session) State() ([]byte, error) {
	state, err := s.context.StorageState()
	if err != nil {
		return nil, errors.New("read browser state")
	}
	return json.Marshal(state)
}

func (s *session) Close() {
	s.once.Do(func() {
		if s.context != nil {
			_ = s.context.Close()
		}
		if s.instance != nil {
			_ = s.instance.Close()
		}
		_ = s.driver.Stop()
	})
}
