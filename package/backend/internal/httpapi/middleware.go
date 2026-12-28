package httpapi

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"postpock/internal/access"
)

type response struct {
	http.ResponseWriter
	status int
	code   string
	cause  error
}

func (w *response) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *response) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(p)
	if err != nil {
		w.cause = err
	}
	return n, err
}

func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (a *API) ServeHTTP(out http.ResponseWriter, r *http.Request) {
	start := time.Now()
	id := "req_" + ulid.Make().String()
	w := &response{ResponseWriter: out}
	w.Header().Set("X-Request-ID", id)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	defer func() {
		failure := recover()
		if failure != nil && failure != http.ErrAbortHandler {
			// Panic values can contain request data. Keep just the stack.
			w.cause = fmt.Errorf("panic handling request: %s", debug.Stack())
			if w.status == 0 {
				writeProblem(w, r, w.cause)
			}
		}
		level := slog.LevelInfo
		if w.status >= 400 {
			level = slog.LevelWarn
		}
		if w.status >= 500 || w.cause != nil {
			level = slog.LevelError
		}
		// Only route patterns are safe to log. Raw paths and queries may contain secrets.
		attrs := []any{"requestId", id, "method", r.Method, "route", r.Pattern, "status", w.status, "duration", time.Since(start)}
		if w.code != "" {
			attrs = append(attrs, "code", w.code)
		}
		if w.cause != nil {
			attrs = append(attrs, "error", w.cause)
		}
		a.Logger.Log(r.Context(), level, "HTTP request", attrs...)
		if failure == http.ErrAbortHandler {
			panic(http.ErrAbortHandler)
		}
	}()
	if !a.network.Load().allowed[strings.ToLower(r.Host)] || !validOrigin(r) {
		writeProblem(w, r, &problem{status: 403, Code: "forbidden", Message: "Host or origin is not allowed."})
		return
	}
	if dataPath(r.URL.Path) && !mcpPath(r.URL.Path) {
		public := r.Method == "POST" && r.URL.Path == "/api/session" ||
			(r.Method == "GET" || r.Method == "HEAD") && r.URL.Path == "/api/access"
		token := sessionID(r)
		_, ok := a.Access.Authorize(token)
		if !ok && !public {
			writeProblem(w, r, access.ErrUnauthorized)
			return
		}
		if ok && token != "" {
			if state := a.Access.State(token); state.PasswordEnabled && !state.LoginRequired {
				setSession(w, token)
			}
		}
	}
	if r.ContentLength > maxBody && !(r.Method == http.MethodPost && r.URL.Path == "/api/uploads") {
		writeProblem(w, r, tooLarge)
		return
	}
	if (r.Method == "GET" || r.Method == "HEAD") && r.ContentLength != 0 {
		writeProblem(w, r, invalid("body"))
		return
	}
	a.mux.ServeHTTP(w, r)
}

func validOrigin(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return r.Method == "GET" || r.Method == "HEAD" || r.Method == "OPTIONS" || mcpPath(r.URL.Path)
	}
	return len(origins) == 1 && strings.EqualFold(origins[0], "http://"+r.Host)
}

func dataPath(path string) bool {
	section, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	return section == "api" || section == "media" || section == "mcp"
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if len(data) > 1024 {
		w.Header().Add("Vary", "Accept-Encoding")
		if acceptsGzip(r.Header.Values("Accept-Encoding")) {
			w.Header().Set("Content-Encoding", "gzip")
			w.WriteHeader(status)
			gz := gzip.NewWriter(w)
			// response.Write records transport errors for both JSON and streams.
			gz.Write(data)
			gz.Close()
			return
		}
	}
	w.WriteHeader(status)
	w.Write(data)
}

func acceptsGzip(headers []string) bool {
	for _, header := range headers {
		for item := range strings.SplitSeq(strings.ToLower(header), ",") {
			name, params, found := strings.Cut(item, ";")
			if strings.TrimSpace(name) != "gzip" {
				continue
			}
			if !found {
				return true
			}
			q, err := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(params), "q="), 64)
			return err == nil && q > 0 && q <= 1
		}
	}
	return false
}
