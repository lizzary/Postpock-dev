package connector

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/internal/site"
	"postpock/internal/host"
)

var ErrChecksum = errors.New("下载文件的大小或范围不匹配")

type DiskFullError struct{ Missing int64 }

func (e *DiskFullError) Error() string {
	return fmt.Sprintf("磁盘空间不足，还需要 %d 字节", e.Missing)
}

func checkSpace(path string, need int64) error {
	free, err := host.FreeSpace(filepath.Dir(path))
	if err != nil {
		return err
	}
	if need > 0 && uint64(need) > free {
		return &DiskFullError{Missing: need - int64(free)}
	}
	return nil
}

// Download writes only to the caller's private temporary path. The caller
// retries with the same path and removes the partial file on final failure.
func Download(ctx context.Context, page pw.Page, info Info, f File, path string, limit *Limiter) error {
	return download(ctx, page, info, f, path, limit, http.DefaultTransport)
}

type fileTransfer struct {
	page      pw.Page
	transport http.RoundTripper
	limit     *Limiter
	file      File
	agent     string
	out       *os.File
}

func openPartial(path string) (*os.File, error) {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if !errors.Is(err, os.ErrExist) {
		return out, err
	}
	original, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !original.Mode().IsRegular() {
		return nil, host.ErrPath
	}
	out, err = os.OpenFile(path, os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if actual, err := out.Stat(); err != nil || !os.SameFile(original, actual) || host.CheckSingleLink(out) != nil {
		out.Close()
		return nil, host.ErrPath
	}
	return out, nil
}

func download(ctx context.Context, page pw.Page, info Info, f File, path string, limit *Limiter, transport http.RoundTripper) error {
	if err := context.Cause(ctx); err != nil {
		return err
	}
	f.Referer = cmp.Or(f.Referer, info.URL)
	if f.Size < 0 || !site.Official(f.URL, info.FileDomains...) || !site.Official(f.Referer, info.Domains...) {
		return ErrIncomplete
	}
	out, err := openPartial(path)
	if err != nil {
		if host.DiskFull(err) {
			return &DiskFullError{Missing: max(1, f.Size)}
		}
		return err
	}
	defer out.Close()
	stat, err := out.Stat()
	if err != nil {
		return err
	}
	if err := checkSpace(path, f.Size-stat.Size()); err != nil {
		return err
	}
	ua, err := page.Evaluate("() => navigator.userAgent")
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	agent, _ := ua.(string)
	if err != nil || agent == "" {
		return ErrNetwork
	}
	transfer := fileTransfer{page: page, transport: transport, limit: limit, file: f, agent: agent, out: out}
	// RoundTrip deliberately avoids automatic redirects. Every hop, including a
	// redirect from the browser, is checked and receives only its own cookies.
	target := f.URL
	browser := false
	for range 10 {
		if !site.Official(target, info.FileDomains...) {
			return ErrIncomplete
		}
		if err := limit.Wait(ctx); err != nil {
			return err
		}
		next, err := transfer.fetch(ctx, target, browser)
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		if errors.Is(err, ErrChallenge) && !browser {
			target, browser = f.URL, true
			continue
		}
		if err != nil {
			return err
		}
		if next == "" {
			return out.Sync()
		}
		target = next
	}
	return ErrNetwork
}

func (t *fileTransfer) request(ctx context.Context, target string, browser bool, offset int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, ErrIncomplete
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", t.agent)
	req.Header.Set("Referer", t.file.Referer)
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	if browser {
		return browserResponse(t.page, req)
	}
	cookies, err := t.page.Context().Cookies(target)
	if err != nil {
		return nil, ErrNetwork
	}
	for _, c := range cookies {
		cookie := &http.Cookie{Name: c.Name, Value: c.Value}
		if cookie.Valid() == nil {
			req.AddCookie(cookie)
		}
	}
	resp, err := t.transport.RoundTrip(req)
	if err != nil {
		// Transport errors can include the signed URL.
		return nil, ErrNetwork
	}
	return resp, nil
}

const idleTimeout = 90 * time.Second

func (t *fileTransfer) fetch(parent context.Context, target string, browser bool) (string, error) {
	offset, err := t.out.Seek(0, io.SeekEnd)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	timer := time.AfterFunc(idleTimeout, cancel)
	defer timer.Stop()
	resp, err := t.request(ctx, target, browser, offset)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	h := resp.Header
	if h.Get("X-Rate-Limit-Remaining") == "0" || resp.StatusCode == 429 {
		at := RetryAfter(h.Get("Retry-After"))
		if reset, e := strconv.ParseInt(h.Get("X-Rate-Limit-Reset"), 10, 64); e == nil && time.Unix(reset, 0).After(at) {
			at = time.Unix(reset, 0)
		}
		t.limit.Until(at)
		if resp.StatusCode == 429 {
			if at.IsZero() {
				return "", ErrRateLimited
			}
			return target, nil
		}
	}
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
		location := h.Get("Location")
		u, err := site.HTTPS(target).Parse(location)
		if err != nil || location == "" {
			return "", ErrIncomplete
		}
		return u.String(), nil
	case 404, 410:
		return "", ErrGone
	case 416:
		if offset == 0 {
			return "", ErrChecksum
		}
		if h.Get("Content-Range") == fmt.Sprintf("bytes */%d", offset) && (t.file.Size == 0 || t.file.Size == offset) {
			return "", nil
		}
		return target, t.out.Truncate(0)
	case 200, 206:
		return "", saveResponse(ctx, timer, t.out, t.file, offset, resp)
	default:
		return "", site.Status(resp.StatusCode)
	}
}

var byteRange = regexp.MustCompile(`^bytes ([0-9]+)-([0-9]+)/([0-9]+)$`)

func rangeSize(header string, offset, length int64) (int64, error) {
	m := byteRange.FindStringSubmatch(header)
	if m == nil {
		return 0, ErrChecksum
	}
	start, e1 := strconv.ParseInt(m[1], 10, 64)
	end, e2 := strconv.ParseInt(m[2], 10, 64)
	total, e3 := strconv.ParseInt(m[3], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || start != offset || end < start || end >= total ||
		length >= 0 && length != end-start+1 {
		return 0, ErrChecksum
	}
	return total, nil
}

func saveResponse(ctx context.Context, timer *time.Timer, out *os.File, f File, offset int64, r *http.Response) error {
	buf := make([]byte, 128<<10)
	var n int
	var readErr error
	// A real HTML attachment is allowed. A returned challenge page must never
	// replace a previous partial download or reach the media directory.
	ext := strings.TrimPrefix(strings.ToLower(f.Extension), ".")
	htmlFile := (ext == "htm" || ext == "html") && strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Disposition")), "attachment")
	if !htmlFile {
		mime := strings.ToLower(r.Header.Get("Content-Type"))
		if strings.HasPrefix(mime, "text/html") || strings.HasPrefix(mime, "application/xhtml+xml") {
			return ErrChallenge
		}
		if r.StatusCode == 200 || offset == 0 {
			// Keep any read error together with these bytes. A small unknown-size
			// file can be interrupted before the first 512 bytes arrive.
			for n < 512 && readErr == nil {
				var count int
				count, readErr = r.Body.Read(buf[n:])
				n += count
			}
			if n == 0 && readErr != io.EOF {
				return ErrNetwork
			}
			if strings.HasPrefix(http.DetectContentType(buf[:n]), "text/html") {
				return ErrChallenge
			}
		}
	}
	total := r.ContentLength
	if r.StatusCode == 206 {
		var err error
		total, err = rangeSize(r.Header.Get("Content-Range"), offset, total)
		if err != nil {
			return err
		}
	} else if offset > 0 {
		// The origin ignored Range. Start over instead of appending a full copy.
		if err := out.Truncate(0); err != nil {
			return err
		}
		if _, err := out.Seek(0, io.SeekStart); err != nil {
			return err
		}
		offset = 0
	}
	if f.Size > 0 {
		if total >= 0 && total != f.Size {
			return ErrChecksum
		}
		total = f.Size
	}
	if err := checkSpace(out.Name(), total-offset); err != nil {
		return err
	}
	for {
		if ctx.Err() != nil {
			return ErrNetwork
		}
		if n > 0 {
			if total >= 0 && int64(n) > total-offset {
				return ErrChecksum
			}
			if wrote, writeErr := out.Write(buf[:n]); writeErr != nil {
				if host.DiskFull(writeErr) {
					return &DiskFullError{Missing: max(total-offset, int64(n)) - int64(wrote)}
				}
				return writeErr
			}
			offset += int64(n)
		}
		if readErr == io.EOF {
			if total >= 0 && total != offset {
				return ErrChecksum
			}
			return nil
		}
		if readErr != nil {
			return ErrNetwork
		}
		timer.Reset(idleTimeout)
		n, readErr = r.Body.Read(buf)
	}
}
