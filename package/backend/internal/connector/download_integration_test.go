//go:build integration

package connector

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"
)

// Every navigation is resolved to a private HTTPS fixture, even if the
// browser were to follow the intentionally off-site redirect.
func TestDownloadBrowserFallback(t *testing.T) {
	data := bytes.Repeat([]byte{1, 0, 255, 128, 64}, 200000)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "file.test" || r.Header.Get("Cookie") != "sid=browser" || r.Referer() != fileSite.URL {
			t.Errorf("unexpected browser target, cookie or referer: %s", r.Host)
		}
		switch r.URL.Path {
		case "/blocked":
			http.Redirect(w, r, "https://elsewhere.test/foreign", 302)
			return
		case "/html":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<html>challenge</html>")
			return
		case "/file":
			w.Header().Set("Content-Disposition", "attachment; filename=file.bin")
			w.Header().Set("Content-Type", "application/octet-stream")
			if r.Header.Get("Range") != "bytes=200-" {
				t.Error("missing resume header")
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 200-%d/%d", len(data)-1, len(data)))
			w.WriteHeader(206)
			w.Write(data[200:])
		case "/image":
			w.Header().Set("Content-Type", "image/png")
			w.Write(data)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer server.Close()
	driver, err := pw.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Stop()
	b, err := driver.Chromium.Launch(pw.BrowserTypeLaunchOptions{
		Channel:         pw.String(cmp.Or(os.Getenv("POSTPOCK_TEST_BROWSER"), "chrome")),
		ChromiumSandbox: pw.Bool(true), Headless: pw.Bool(true),
		Args: []string{"--no-proxy-server", "--host-resolver-rules=MAP *.test " + server.Listener.Addr().String() + ", MAP * ~NOTFOUND"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	bc, err := b.NewContext(pw.BrowserNewContextOptions{IgnoreHttpsErrors: pw.Bool(true), AcceptDownloads: pw.Bool(false)})
	if err != nil {
		t.Fatal(err)
	}
	defer bc.Close()
	page, err := bc.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()
	if err := page.Context().AddCookies([]pw.OptionalCookie{{Name: "sid", Value: "browser", URL: pw.String("https://file.test/")}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"image", "file", "html", "blocked"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			f := File{URL: "https://file.test/" + name, Size: int64(len(data))}
			path := filepath.Join(t.TempDir(), "out")
			if name == "file" {
				if err := os.WriteFile(path, data[:200], 0600); err != nil {
					t.Fatal(err)
				}
			}
			err := download(ctx, page, fileSite, f, path, new(Limiter), fileTransport(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Cookie") != "sid=browser" || !strings.Contains(r.UserAgent(), "Chrome") {
					t.Error("missing browser credentials")
				}
				status := 403
				if name == "image" {
					status = 200 // disguised challenge, without a content type
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("<html>challenge</html>"))}, nil
			}))
			want := map[string]error{"html": ErrChallenge, "blocked": ErrIncomplete}[name]
			if !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
			got, err := os.ReadFile(path)
			if err != nil || want != nil && len(got) != 0 || want == nil && !bytes.Equal(got, data) {
				t.Fatalf("file size %d: %v", len(got), err)
			}
			if len(page.Context().Pages()) != 1 {
				t.Error("stale download page")
			}
		})
	}
}
