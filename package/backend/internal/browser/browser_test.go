package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"postpock/internal/config"
)

func TestSelectionAndLoginArguments(t *testing.T) {
	for _, tc := range []struct {
		choice, preferred string
		order             []string
	}{
		{"auto", "", []string{"chrome", "msedge"}},
		{"auto", "chrome", []string{"chrome", "msedge"}},
		{"auto", "msedge", []string{"msedge", "chrome"}},
		{"msedge", "chrome", []string{"msedge"}},
		{"chrome", "msedge", []string{"chrome"}},
	} {
		if order := browserOrder(tc.choice, tc.preferred); !slices.Equal(order, tc.order) {
			t.Errorf("choice %s with %s: %v", tc.choice, tc.preferred, order)
		}
	}
	if _, err := executable("other"); err == nil {
		t.Error("accepted unsupported executable")
	}
	profile := filepath.Join(t.TempDir(), "登录 test")
	const address = "https://example.invalid/login"
	args := loginArgs(profile, address)
	if !slices.Contains(args, "--user-data-dir="+profile) || args[len(args)-1] != address {
		t.Fatal("missing dedicated profile or login address")
	}
	for _, arg := range args {
		flag, _, _ := strings.Cut(arg, "=")
		if strings.Contains(flag, "debug") || strings.Contains(flag, "automation") || strings.Contains(flag, "headless") {
			t.Fatalf("ordinary login window received automation flag %q", arg)
		}
	}
}

func TestPrepareSharedDownload(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/npm/playwright-core/-/playwright-core-"+driverVersion+".tgz" {
			t.Errorf("unexpected mirror request %s", r.URL.Path)
		}
		fmt.Fprint(w, "untrusted archive")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	var cfg config.Config
	cfg.Sources.NPM = server.URL + "/npm/"
	cfg.Sources.Node = server.URL + "/node/"
	m := New(t.TempDir(), cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	first, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	run := func(ctx context.Context) <-chan error {
		report := make(chan struct{}, 1)
		finished := make(chan error, 1)
		go func() {
			finished <- m.Prepare(ctx, func(now, total int64) {
				if now > 0 && total == 0 {
					select {
					case report <- struct{}{}:
					default:
					}
				}
			})
		}()
		select {
		case <-ctx.Done():
			t.Fatal("missing driver progress")
		case err := <-finished:
			t.Fatalf("early prepare return: %v", err)
		case <-report:
		}
		return finished
	}
	one := run(first)
	two := run(ctx)
	cancelFirst()
	if err := <-one; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel first: %v", err)
	}
	close(release)
	if err := <-two; err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("accepted tampered mirror package or lost second waiter: %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("concurrent prepares made %d requests", calls.Load())
	}
	if files, err := os.ReadDir(filepath.Dir(m.dir)); err != nil || len(files) != 0 {
		t.Fatalf("leftover partial driver installation: %v %v", files, err)
	}
}

func TestPrepareCancelStopsTransfer(t *testing.T) {
	stopped := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "partial")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(stopped)
	}))
	defer server.Close()
	var cfg config.Config
	cfg.Sources.NPM = server.URL
	m := New(t.TempDir(), cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := m.Prepare(ctx, func(done, total int64) {
		if done > 0 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("prepare: %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Error("download not canceled")
	}
	if installed(m.dir) {
		t.Error("published incomplete driver")
	}
}

func TestRejectProtocolTracing(t *testing.T) {
	t.Setenv("DEBUGP", "1")
	if err := checkDriver(); err == nil {
		t.Fatal("raw browser traffic would be printed")
	}
}

func TestDriverAvailability(t *testing.T) {
	dir := t.TempDir()
	manager := New(dir, config.Config{})
	if DriverInstalled(dir) {
		t.Fatal("reported missing driver as available")
	}
	for i, name := range []string{"node.exe", "package/cli.js", "package/lib/coreBundle.js"} {
		path := filepath.Join(manager.dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		if DriverInstalled(dir) != (i == 2) {
			t.Fatalf("incorrect driver availability after writing %s", name)
		}
	}
}
