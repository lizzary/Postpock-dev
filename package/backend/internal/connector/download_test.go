package connector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/host"
)

var fileSite = Info{URL: "https://author.test/", Domains: []string{"author.test"}, FileDomains: []string{"file.test", "cdn.test"}}

type filePage struct{ pw.Page }

func (filePage) Evaluate(string, ...any) (any, error) { return "test-agent", nil }
func (filePage) Context() pw.BrowserContext           { return fileSession{} }

type fileSession struct{ pw.BrowserContext }

func (fileSession) Cookies(urls ...string) ([]pw.Cookie, error) {
	if len(urls) == 1 && strings.HasPrefix(urls[0], "https://file.test/") {
		return []pw.Cookie{{Name: "sid", Value: "scoped"}}, nil
	}
	return nil, nil
}

type fileTransport func(*http.Request) (*http.Response, error)

func (f fileTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// Keep real HTTP framing (including early EOF) while serving both CDN
// hostnames on a private loopback port.
func serveFiles(t *testing.T, handler http.HandlerFunc) fileTransport {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	address, _ := url.Parse(srv.URL)
	return func(req *http.Request) (*http.Response, error) {
		clone := req.Clone(req.Context())
		clone.URL.Scheme, clone.URL.Host = address.Scheme, address.Host
		return srv.Client().Transport.RoundTrip(clone)
	}
}

func TestDownloadResumeAndRestart(t *testing.T) {
	for _, resume := range []bool{true, false} {
		t.Run(fmt.Sprint(resume), func(t *testing.T) {
			var calls atomic.Int32
			const data = "0123456789"
			transport := serveFiles(t, func(w http.ResponseWriter, r *http.Request) {
				if r.UserAgent() != "test-agent" || r.Referer() != "https://author.test/post" || r.Header.Get("Accept-Encoding") != "identity" {
					t.Error("lost browser headers")
				}
				if r.Host == "file.test" {
					if r.Header.Get("Cookie") != "sid=scoped" {
						t.Error("wrong domain cookie")
					}
					http.Redirect(w, r, "https://cdn.test/data", http.StatusFound)
					return
				}
				if r.Host != "cdn.test" || r.Header.Get("Cookie") != "" {
					t.Error("cookie leaked during redirect")
				}
				if calls.Add(1) == 1 {
					w.Header().Set("Content-Length", "10")
					io.WriteString(w, data[:4])
					return
				}
				if r.Header.Get("Range") != "bytes=4-" {
					t.Error("missing restart offset")
				}
				if resume {
					w.Header().Set("Content-Range", "bytes 4-9/10")
					w.WriteHeader(206)
					io.WriteString(w, data[4:])
				} else {
					io.WriteString(w, data)
				}
			})
			path := filepath.Join(t.TempDir(), "out")
			f := File{URL: "https://file.test/item", Referer: "https://author.test/post", Size: 10}
			for _, want := range []error{ErrNetwork, nil} {
				err := download(t.Context(), filePage{}, fileSite, f, path, new(Limiter), transport)
				if !errors.Is(err, want) {
					t.Fatalf("got %v, want %v", err, want)
				}
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != data {
				t.Fatalf("file=%q err=%v", got, err)
			}
		})
	}
}

// A transport may return the final bytes and the error together, then EOF.
type brokenBody struct{ io.Reader }

func (b brokenBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if n > 0 {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}

func TestDownloadInterruptedDuringSniff(t *testing.T) {
	transport := fileTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(brokenBody{strings.NewReader("part")})}, nil
	})
	path := filepath.Join(t.TempDir(), "out")
	f := File{URL: "https://file.test/data"}
	if err := download(t.Context(), filePage{}, fileSite, f, path, new(Limiter), transport); !errors.Is(err, ErrNetwork) {
		t.Fatalf("incomplete response accepted: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "part" {
		t.Fatalf("lost partial response: %q %v", got, err)
	}
}

func TestDownloadRejectsBadResponses(t *testing.T) {
	transport := serveFiles(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad":
			http.Redirect(w, r, "https://file.test.attacker.test/a", 302)
		case "/wrong-range":
			w.Header().Set("Content-Range", "bytes 1-1/2")
			w.WriteHeader(206)
			io.WriteString(w, "A")
		case "/short":
			io.WriteString(w, "A")
		case "/gone":
			w.WriteHeader(410)
		case "/login":
			w.WriteHeader(401)
		case "/limit":
			w.Header().Set("Retry-After", "1000")
			w.WriteHeader(429)
		default:
			t.Error("unvalidated redirect")
		}
	})
	for path, want := range map[string]error{
		"bad": ErrIncomplete, "wrong-range": ErrChecksum, "short": ErrChecksum,
		"gone": ErrGone, "login": ErrSignedOut, "limit": ErrRateLimited,
	} {
		f := File{URL: "https://file.test/" + path + "?sig=secret", Size: 2}
		err := download(t.Context(), filePage{}, fileSite, f, filepath.Join(t.TempDir(), "out"), new(Limiter), transport)
		if !errors.Is(err, want) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("%s: %v", path, err)
		}
		if path == "limit" {
			var rate *RateLimitError
			if !errors.As(err, &rate) || time.Until(rate.ResumeAt) <= 15*time.Minute {
				t.Fatal("missing cooldown")
			}
		}
	}
}

func TestDownloadBeforeTransfer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := Download(ctx, nil, fileSite, File{}, path, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, f := range []File{
		{URL: "https://author.test/"}, {URL: "http://file.test/"},
		{URL: "https://file.test/", Referer: "https://author.test.evil.test/"},
	} {
		if err := Download(t.Context(), nil, fileSite, f, path, nil); !errors.Is(err, ErrIncomplete) {
			t.Fatal(err)
		}
	}
	f := File{URL: "https://file.test/", Size: math.MaxInt64}
	var full *DiskFullError
	if err := Download(t.Context(), nil, fileSite, f, path, nil); !errors.As(err, &full) || full.Missing <= 0 {
		t.Fatal(err)
	}
	if err := os.Link(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	if err := Download(t.Context(), nil, fileSite, f, path, nil); !errors.Is(err, host.ErrPath) {
		t.Fatal(err)
	}
}

func TestDownloadCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	transport := serveFiles(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
	})
	f := File{URL: "https://file.test/file"}
	if err := download(ctx, filePage{}, fileSite, f, filepath.Join(t.TempDir(), "out"), new(Limiter), transport); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// POSTPOCK_TEST_LARGE=1 opts into writing just over a GiB and a 30s outage.
func TestDownloadOneGiBResume(t *testing.T) {
	if os.Getenv("POSTPOCK_TEST_LARGE") != "1" {
		t.Skip("large file opt-in")
	}
	const size, cut = (1 << 30) + 1, 64 << 20
	prefix := bytes.Repeat([]byte{0x8f}, 1<<20)
	suffix := bytes.Repeat([]byte{0x46}, 1<<20)
	transport := serveFiles(t, func(w http.ResponseWriter, r *http.Request) {
		left := cut
		block := prefix
		if pos := r.Header.Get("Range"); pos == "" {
			w.Header().Set("Content-Length", fmt.Sprint(size))
		} else {
			if pos != fmt.Sprintf("bytes=%d-", cut) {
				t.Errorf("wrong range: %s", pos)
				return
			}
			left = size - cut
			block = suffix
			w.Header().Set("Content-Length", fmt.Sprint(left))
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", cut, size-1, size))
			w.WriteHeader(206)
		}
		for left > 0 {
			n, err := w.Write(block[:min(left, len(block))])
			if err != nil {
				return
			}
			left -= n
		}
	})
	path := filepath.Join(t.TempDir(), "large")
	f := File{URL: "https://file.test/large", Size: size}
	if err := download(t.Context(), filePage{}, fileSite, f, path, new(Limiter), transport); !errors.Is(err, ErrNetwork) {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Second)
	if err := download(t.Context(), filePage{}, fileSite, f, path, new(Limiter), transport); err != nil {
		t.Fatal(err)
	}
	if stat, err := os.Stat(path); err != nil || stat.Size() != size {
		t.Fatal("wrong final size", err)
	}
	src, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	buf := make([]byte, len(prefix))
	for pos := 0; pos < size; pos += len(buf) {
		want := prefix
		if pos >= cut {
			want = suffix
		}
		n := min(len(buf), size-pos)
		if _, err := io.ReadFull(src, buf[:n]); err != nil || !bytes.Equal(buf[:n], want[:n]) {
			t.Fatalf("wrong file content at offset %d: %v", pos, err)
		}
	}
}
