package httpapi

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattn/go-sqlite3"

	"postpock"
	"postpock/internal/library"
)

const origin = "http://127.0.0.1:6180"

func request(t *testing.T, a *API, r *http.Request, want int) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != want || !strings.HasPrefix(w.Header().Get("X-Request-ID"), "req_") {
		t.Fatalf("%s %s: %d want %d, headers %v, body %.250s", r.Method, r.URL.Path, w.Code, want, w.Header(), w.Body.String())
	}
	if want >= 400 {
		var p problem
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.Code == "" || p.Message == "" {
			t.Fatalf("bad error: %s", w.Body)
		}
	}
	return w
}

func TestHostOriginAndSize(t *testing.T) {
	a := accessAPI(t, t.TempDir())
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"localhost:6180", host + ":6180", "[::1]:6180"} {
		request(t, a, httptest.NewRequest("GET", "http://"+addr+"/api/info", nil), 200)
	}
	for _, addr := range []string{"127.0.0.1.example:6180", "outside.invalid:6180", "127.0.0.1:6181", "localhost", "192.0.2.44:6180"} {
		r := httptest.NewRequest("GET", origin+"/api/access", nil)
		r.Host = addr
		request(t, a, r, 403)
	}
	for _, source := range []string{"", "null", "https://127.0.0.1:6180", "http://localhost:6180", origin + ".invalid", origin + "/path", "http://127.0.0.1:6181"} {
		r := httptest.NewRequest("PUT", origin+"/api/access/mcp", strings.NewReader(`{"enabled":true}`))
		if source != "" {
			r.Header.Set("Origin", source)
		}
		request(t, a, r, 403)
	}
	r := httptest.NewRequest("GET", origin+"/api/access", nil)
	r.Header.Add("Origin", origin)
	r.Header.Add("Origin", origin)
	request(t, a, r, 403)
	for _, length := range []int64{maxBody + 1, -1} {
		r := httptest.NewRequest("POST", origin+"/api/setup", strings.NewReader(strings.Repeat(" ", maxBody)+"{}"))
		r.ContentLength = length
		r.Header.Set("Origin", origin)
		request(t, a, r, 413)
	}
	if state := a.Access.State(""); !state.FirstRun || state.MCPEnabled {
		t.Fatal("rejected write took effect")
	}
}

func TestInfoAndWebRoot(t *testing.T) {
	dir := t.TempDir()
	a := accessAPI(t, dir)
	a.Version = postpock.Version()
	get := func(name string, code int) *httptest.ResponseRecorder {
		return request(t, a, httptest.NewRequest("GET", origin+name, nil), code)
	}
	if a.Web().Reason != Missing || !strings.Contains(get("/", 404).Body.String(), Missing) {
		t.Fatal("missing web app not reported")
	}
	if err := os.Mkdir(a.webDir, 0700); err != nil {
		t.Fatal(err)
	}
	put := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(a.webDir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("app.js", "export default 42")
	if a.Web().Reason != NoIndex {
		t.Fatalf("missing index: %+v", a.Web())
	}
	get("/app.js", 404)
	const page = "<html><script>const theme='dark'</script></html>"
	put("index.html", page)
	for _, name := range []string{"/", "/index.html", "/authors/1"} {
		w := get(name, 200)
		csp := w.Header().Get("Content-Security-Policy")
		if w.Body.String() != page || !strings.Contains(csp, "script-src 'self' 'sha256-") ||
			!strings.Contains(csp, "img-src 'self' data: blob:; media-src 'self' blob:") {
			t.Errorf("index %s: %v", name, w.Header())
		}
	}
	get("/media/image", 503)
	for _, name := range []string{"/api/unknown", "/missing.js", "/media/unknown/other/path", "/mcp", "/config.toml", "/..%5Cconfig.toml", "/%2e%2e/config.toml"} {
		get(name, 404)
	}
	var info struct {
		Version, ProgramDir string
		Web                 Web
		FreeBytes           uint64
		Dependencies        map[string]bool
	}
	if err := json.Unmarshal(get("/api/info", 200).Body.Bytes(), &info); err != nil || !info.Web.Served || info.Version != a.Version || info.ProgramDir != dir || info.FreeBytes == 0 {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	for _, name := range []string{"ffmpeg", "ffprobe", "onnxRuntime", "playwright"} {
		if installed, ok := info.Dependencies[name]; !ok || installed {
			t.Fatalf("expected missing %s in empty program directory: %v", name, info.Dependencies)
		}
	}
	request(t, a, httptest.NewRequest("GET", origin+"/api/info", strings.NewReader("{}")), 400)
	client := accessClient{api: a, addr: "127.0.0.1:4312"}
	client.call(t, "POST /api/setup", `{"password":"locked"}`, 200)
	get("/api/info", 401)
	get("/api/events", 401)
	get("/", 200)
	if got := get("/app.js", 200).Body.String(); got != "export default 42" {
		t.Fatalf("asset: %q", got)
	}
	r := httptest.NewRequest("GET", origin+"/api/info", nil)
	r.AddCookie(client.cookie)
	cookies := request(t, a, r, 200).Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value != client.cookie.Value || cookies[0].MaxAge != 30*86400 {
		t.Fatal("active session cookie was not renewed")
	}
	if err := os.Rename(a.webDir, a.webDir+".offline"); err != nil {
		t.Fatal(err)
	}
	if a.Web().Reason != Missing {
		t.Fatal("frontend removal not detected")
	}
	if err := os.MkdirAll(filepath.Join(a.webDir, "index.html"), 0700); err != nil {
		t.Fatal(err)
	}
	if a.Web().Reason != Unreadable {
		t.Fatal("non-file index not detected")
	}
	get("/", 404)
}

func TestCompressionRecoveryAndLogs(t *testing.T) {
	a := accessAPI(t, t.TempDir())
	var logs bytes.Buffer
	a.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	a.mux.HandleFunc("GET /api/panic", func(w http.ResponseWriter, r *http.Request) { panic("privateValue") })
	r := httptest.NewRequest("GET", origin+"/api/panic?q=privateValue", nil)
	r.Header.Set("Authorization", "Bearer privateValue")
	w := request(t, a, r, 500)
	if !strings.Contains(logs.String(), w.Header().Get("X-Request-ID")) || strings.Contains(logs.String()+w.Body.String(), "privateValue") || !strings.Contains(w.Body.String(), "internal") {
		t.Fatal("missing request ID or sensitive data in response or log")
	}
	for _, tc := range []struct {
		size     int
		encoding string
		gzip     bool
	}{
		{1022, "gzip", false}, {1023, "gzip", true}, {2048, "br, gzip;q=0", false}, {2048, "br, GZip;q=0.7", true}, {2048, "", false},
	} {
		rr := httptest.NewRecorder()
		r := httptest.NewRequest("GET", origin, nil)
		r.Header.Set("Accept-Encoding", tc.encoding)
		value := strings.Repeat("a", tc.size)
		writeJSON(&response{ResponseWriter: rr}, r, 200, value)
		if (rr.Header().Get("Content-Encoding") == "gzip") != tc.gzip {
			t.Fatalf("compression mismatch: %+v", tc)
		}
		var reader io.Reader = rr.Body
		if tc.gzip {
			gz, err := gzip.NewReader(reader)
			if err != nil {
				t.Fatal(err)
			}
			defer gz.Close()
			reader = gz
		}
		var decoded string
		if err := json.NewDecoder(reader).Decode(&decoded); err != nil || decoded != value {
			t.Fatalf("bad output: %v", err)
		}
	}
}

// Snapshots are unpacked to be read. Calling them damaged when there was no room
// for that would send the user looking in the wrong place.
func TestFullDiskIsNotDamage(t *testing.T) {
	for _, tt := range []struct {
		cause error
		code  string
	}{
		{errors.New("missing original"), "checksum"},
		{sqlite3.Error{Code: sqlite3.ErrFull}, "diskFull"},
	} {
		w := httptest.NewRecorder()
		writeProblem(&response{ResponseWriter: w}, httptest.NewRequest("GET", origin+"/api/snapshots", nil), fmt.Errorf("%w: %w", library.ErrSnapshotChecksum, tt.cause))
		var p problem
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.Code != tt.code {
			t.Fatalf("%v reported as %s: %v", tt.cause, p.Code, err)
		}
	}
}

func TestListenPortRange(t *testing.T) {
	var held []net.Listener
	defer func() {
		for _, ln := range held {
			ln.Close()
		}
	}()
	for base := 20000; base < 60000; base += 10 {
		held = nil
		for n := base; n < base+10; n++ {
			ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", n))
			if err != nil {
				break
			}
			held = append(held, ln)
		}
		if len(held) == 10 {
			break
		}
		for _, ln := range held {
			ln.Close()
		}
	}
	if len(held) != 10 {
		t.Fatal("no available test port range")
	}
	base := held[0].Addr().(*net.TCPAddr).Port
	if ln, err := Listen(base, false); err == nil {
		ln.Close()
		t.Fatal("listened outside the ten-port range")
	} else if !strings.Contains(err.Error(), fmt.Sprintf("%d–%d (10 attempts)", base, base+9)) {
		t.Fatal(err)
	}
	held[1].Close()
	ln, err := Listen(base, false)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if addr := ln.Addr().(*net.TCPAddr); !addr.IP.IsLoopback() || addr.Port != base+1 {
		t.Errorf("wanted loopback and one retry, got %s", addr)
	}
	all, err := Listen(0, true)
	if err != nil {
		t.Fatal(err)
	}
	defer all.Close()
	if !all.Addr().(*net.TCPAddr).IP.IsUnspecified() {
		t.Fatalf("not listening on all adapters: %s", all.Addr())
	}
}
