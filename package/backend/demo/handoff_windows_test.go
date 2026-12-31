//go:build windowtest

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"
)

// Explicitly opt in to one visible browser window. This uses only a loopback fixture.
func TestManualHandoff(t *testing.T) {
	b, err := findBrowser(firstNonempty(os.Getenv("POSTPOCK_TEST_BROWSER"), "auto"), "http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{}, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/ready", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("postpock_fixture"); err == nil && c.Value == "ordinary" {
			select {
			case ready <- struct{}{}:
			default:
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "postpock_fixture", Value: "ordinary", Path: "/", MaxAge: 120, HttpOnly: true})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<title>PostPock · 本机窗口测试</title><p>正在检查窗口交接，完成后将自动关闭此窗口。</p><script>fetch('/ready')</script>`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var attempt string
	err = b.manual(ctx, platform{id: "fixture", label: "本地测试", loginURL: server.URL},
		func(ctx context.Context) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ready:
				return nil
			}
		}, t.Logf, func(profile string) error {
			attempt = profile
			driver, err := pw.Run()
			if err != nil {
				return err
			}
			defer driver.Stop()
			bc, closeBrowser, err := b.open(driver, profile, nil)
			if err != nil {
				return err
			}
			defer closeBrowser()
			cookies, err := bc.Cookies(server.URL)
			if err != nil {
				return err
			}
			for _, c := range cookies {
				if c.Name == "postpock_fixture" && c.Value == "ordinary" {
					return nil
				}
			}
			return errors.New("temporary login marker was not persisted")
		})
	if err != nil {
		t.Fatal(err)
	}
	if attempt == "" {
		t.Fatal("missing handoff")
	}
	if _, err := os.Stat(attempt); !os.IsNotExist(err) {
		t.Fatal("temporary profile remains")
	}
}
