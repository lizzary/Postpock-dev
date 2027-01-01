package syncing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/doctext"
	"postpock/internal/events"
	"postpock/internal/filestore"
	"postpock/internal/ingest"
	"postpock/internal/library"
	"postpock/internal/media"
	"postpock/internal/settings"
	"postpock/internal/store"
	"postpock/internal/tasks"
	"postpock/internal/workspace"
)

func TestMain(m *testing.M) {
	if doctext.IsWorker() {
		os.Exit(doctext.RunWorker())
	}
	os.Exit(m.Run())
}

// The test boundary is the page and its HTTP transport. The connector,
// download channel, workspace, scheduler, SQLite and indexes are real.
type platformServer struct {
	count                                             int
	published                                         []time.Time
	pictures, document, profile                       atomic.Bool
	version, asset, denied, read, downloads, attempts atomic.Int32
	updated                                           atomic.Int32
	failList, failRead, failFile                      atomic.Int32
	delay                                             atomic.Int64
	paused                                            atomic.Pointer[pause]
	body                                              atomic.Pointer[map[string]any] // of every post, in place of the usual one
}

type pause struct {
	at      int32
	entered chan struct{}
	resume  chan struct{}
}

func (s *platformServer) pause(at int32) *pause {
	p := &pause{at: at, entered: make(chan struct{}, 16), resume: make(chan struct{})}
	s.paused.Store(p)
	return p
}

func (s *platformServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	w.Header().Set("Content-Type", "application/json")
	var body any
	switch r.URL.Path {
	case "/creator.get":
		if q.Get("creatorId") == "bad" {
			w.WriteHeader(404)
			return
		}
		a := map[string]any{"userId": "81", "name": "Test artist"}
		if s.profile.Load() {
			a["iconUrl"] = "https://i.pximg.net/profile.png"
		}
		body = map[string]any{"creatorId": q.Get("creatorId"), "user": a, "description": "Remote bio"}
	case "/post.paginateCreator":
		if s.failList.Load() > 0 {
			w.WriteHeader(int(s.failList.Load()))
			return
		}
		body = map[string]any{"pageUrls": []string{"https://api.fanbox.cc/post.listCreator?creatorId=" + q.Get("creatorId")}}
	case "/post.listCreator":
		list := []any{}
		for i := 1; i <= s.count; i++ {
			list = append(list, s.record(i, false))
		}
		body = map[string]any{"posts": list}
	case "/post.info":
		n := s.read.Add(1)
		if p := s.paused.Load(); p != nil && n >= p.at {
			select {
			case p.entered <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				return
			case <-p.resume:
			}
		}
		if d := s.delay.Load(); d > 0 {
			time.Sleep(time.Duration(d))
		}
		if c := s.failRead.Load(); c != 0 {
			s.attempts.Add(1)
			if c == 429 {
				w.Header().Set("Retry-After", "1800")
			}
			if c == 200 {
				io.WriteString(w, `{"body":{"changed":true}}`)
				return
			}
			w.WriteHeader(int(c))
			return
		}
		id, _ := strconv.Atoi(q.Get("postId"))
		body = map[string]any{"post": s.record(id, true)}
	case "/file.png", "/profile.png", "/text.txt":
		s.downloads.Add(1)
		if c := s.failFile.Load(); c != 0 && r.URL.Path == "/text.txt" {
			w.WriteHeader(int(c))
			return
		}
		if r.URL.Path == "/text.txt" {
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "searchable attachment")
		} else {
			w.Header().Set("Content-Type", "image/png")
			var buf bytes.Buffer
			n, _ := strconv.Atoi(q.Get("n"))
			png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3+n, 2)))
			w.Write(buf.Bytes())
		}
		return
	default:
		w.WriteHeader(404)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"body": body})
}

func (s *platformServer) record(i int, detail bool) map[string]any {
	v := s.version.Load()
	m := map[string]any{"id": strconv.Itoa(i), "creatorId": "artist", "user": map[string]any{"userId": "81"},
		"title": fmt.Sprintf("Original %d v%d", i, v), "type": "article", "feeRequired": 300, "isRestricted": int32(i) == s.denied.Load(),
		"publishedDatetime": "2026-01-02T03:04:05Z", "updatedDatetime": time.Unix(1700000000+int64(s.updated.Load()), 0).UTC()}
	if len(s.published) > 0 {
		m["publishedDatetime"] = s.published[i-1]
	}
	if detail {
		blocks := []any{map[string]any{"type": "p", "text": "first paragraph"}}
		body := map[string]any{}
		if s.pictures.Load() {
			id := fmt.Sprintf("pic%d", s.asset.Load())
			blocks = append(blocks, map[string]any{"type": "image", "imageId": id})
			body["imageMap"] = map[string]any{id: map[string]any{"id": id, "originalUrl": fmt.Sprintf("https://downloads.fanbox.cc/file.png?sig=%d", v)}}
		}
		if s.document.Load() {
			blocks = append(blocks, map[string]any{"type": "file", "fileId": "doc"})
			body["fileMap"] = map[string]any{"doc": map[string]any{"id": "doc", "url": "https://downloads.fanbox.cc/text.txt", "name": "words", "extension": "txt"}}
		}
		body["blocks"] = append(blocks, map[string]any{"type": "p", "text": "last paragraph"})
		m["body"] = body
		if custom := s.body.Load(); custom != nil {
			m["body"] = *custom
		}
	}
	return m
}

// write makes a post of these blocks: text, or a picture as "#3".
func (s *platformServer) write(blocks ...string) {
	list, images := []any{}, map[string]any{}
	for _, b := range blocks {
		if n, ok := strings.CutPrefix(b, "#"); ok {
			id := "custom" + n
			images[id] = map[string]any{"id": id, "originalUrl": "https://downloads.fanbox.cc/file.png?n=" + n}
			list = append(list, map[string]any{"type": "image", "imageId": id})
			continue
		}
		list = append(list, map[string]any{"type": "p", "text": b})
	}
	s.body.Store(&map[string]any{"blocks": list, "imageMap": images})
}

type transport struct {
	target *url.URL
	inner  http.RoundTripper
}

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Hostname() {
	case "api.fanbox.cc", "downloads.fanbox.cc", "i.pximg.net":
	default:
		return nil, fmt.Errorf("unexpected host %s", r.URL.Hostname())
	}
	copy := r.Clone(r.Context())
	copy.URL.Scheme, copy.URL.Host = t.target.Scheme, t.target.Host
	return t.inner.RoundTrip(copy)
}

type mockSession struct{}

func (mockSession) Context(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func (mockSession) Verify(ctx context.Context) error                 { return ctx.Err() }
func (mockSession) RosterID(context.Context, string) (string, error) { return "", nil }
func (mockSession) Read(ctx context.Context, fn func(context.Context, pw.Page) error) error {
	return fn(ctx, mockPage{ctx: ctx})
}

type mockPage struct {
	pw.Page
	ctx context.Context
}
type mockBrowser struct{ pw.BrowserContext }

func (mockBrowser) Cookies(...string) ([]pw.Cookie, error) { return nil, nil }
func (mockPage) Context() pw.BrowserContext                { return mockBrowser{} }
func (mockPage) URL() string                               { return "https://www.fanbox.cc/" }
func (mockPage) Evaluate(string, ...any) (any, error)      { return "test-browser", nil }

type response struct {
	pw.Response
	status  int
	headers map[string]string
	data    []byte
}

func (r response) Status() int                { return r.status }
func (r response) Headers() map[string]string { return r.headers }
func (r response) Body() ([]byte, error)      { return r.data, nil }

func (p mockPage) ExpectResponse(target any, cb func() error, _ ...pw.PageExpectResponseOptions) (pw.Response, error) {
	if err := cb(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(p.ctx, "GET", target.(string), nil)
	if err != nil {
		return nil, err
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	data, err := io.ReadAll(r.Body)
	return response{status: r.StatusCode, data: data, headers: map[string]string{"content-type": r.Header.Get("Content-Type"), "retry-after": r.Header.Get("Retry-After")}}, err
}

type fixture struct {
	*Service
	files   *ingest.Service
	remote  *platformServer
	id, dir string
	close   func()
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T, n int) *fixture {
	t.Helper()
	return setupServer(t, &platformServer{count: n})
}

func setupServer(t *testing.T, remote *platformServer) *fixture {
	t.Helper()
	srv := httptest.NewServer(remote)
	t.Cleanup(srv.Close)
	address, err := url.Parse(srv.URL)
	must(t, err)
	old := http.DefaultTransport
	http.DefaultTransport = transport{address, srv.Client().Transport}
	t.Cleanup(func() { http.DefaultTransport = old })
	f := &fixture{remote: remote, dir: t.TempDir()}
	f.open(t)
	t.Cleanup(func() { f.close() })
	a, err := f.lib.SaveAuthor(t.Context(), "author_01ARZ3NDEKTSV4RRFFQ69G5FAV", true, library.AuthorInput{Handle: new("artist"), PlatformID: new("fanbox"), Name: new("My artist")}, nil)
	must(t, err)
	f.id = a.ID
	return f
}

func (f *fixture) open(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	d, err := workspace.Reserve(f.dir)
	must(t, err)
	db, err := store.Open(ctx, d.File(), 4)
	must(t, err)
	must(t, d.Prepare())
	gate, bus, log := workspace.NewGate(), &events.Bus{}, slog.New(slog.DiscardHandler)
	queue := tasks.New(4, bus, log)
	prefs, err := settings.Open(ctx, db, bus, nil)
	must(t, err)
	lib := library.New(db, d.Root, bus, log)
	processor := &filestore.Processor{Root: d.Root, Media: media.New(f.dir), Tasks: queue, Log: log}
	files := ingest.New(lib, processor, gate)
	f.files = files
	files.Activate()
	f.Service = New(db, lib, processor, NewPlatforms(prefs, nil), gate, bus)
	f.sites["fanbox"].open = func(context.Context) (Session, error) { return mockSession{}, nil }
	f.close = func() {
		must(t, queue.Shutdown(context.Background()))
		files.Close()
		lib.Wait()
		must(t, db.Close())
		must(t, d.Close())
	}
}

func (f *fixture) await(t *testing.T, id string) tasks.View {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		for _, v := range f.queue.List() {
			if v.ID == id && v.Finished != nil {
				return v
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("task did not finish")
	return tasks.View{}
}

func (f *fixture) list(t *testing.T) tasks.View {
	t.Helper()
	a, err := f.FetchLists(t.Context(), Scope{AuthorIDs: []string{f.id}})
	must(t, err)
	return f.await(t, a.TaskIDs[0])
}

func (f *fixture) items(t *testing.T) []Item {
	t.Helper()
	rows, err := f.PostLists(t.Context(), []string{f.id})
	must(t, err)
	if len(rows) != 1 || rows[0].FetchedAt == nil || len(rows[0].Items) == 0 {
		t.Fatalf("empty post list: %+v", rows)
	}
	return rows[0].Items
}

func (f *fixture) selected() []Selection {
	var out []Selection
	for i := 1; i <= f.remote.count; i++ {
		out = append(out, Selection{AuthorID: f.id, RemoteID: strconv.Itoa(i)})
	}
	return out
}

func (f *fixture) submit(t *testing.T, items []Selection, update bool) tasks.View {
	t.Helper()
	a, err := f.Submit(t.Context(), items, update)
	must(t, err)
	return f.await(t, a.TaskIDs[0])
}

func (f *fixture) sync(t *testing.T) tasks.View   { t.Helper(); return f.submit(t, f.selected(), false) }
func (f *fixture) update(t *testing.T) tasks.View { t.Helper(); return f.submit(t, f.selected(), true) }

// apply confirms everything that waits, just as it is listed.
func (f *fixture) apply(t *testing.T) Applied {
	t.Helper()
	list, err := Collection{f.Service}.Updates(t.Context())
	must(t, err)
	var refs []library.UpdateRef
	for _, u := range list {
		refs = append(refs, library.UpdateRef{PostID: u.Post.ID, ID: u.ID, Revision: u.Post.Revision})
	}
	out, err := Collection{f.Service}.Apply(t.Context(), refs)
	must(t, err)
	return out
}
