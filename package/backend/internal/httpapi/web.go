package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
)

const (
	Missing    = "missingFrontend"
	NoIndex    = "missingIndex"
	Unreadable = "unreadable"
)

type Web struct {
	Served bool   `json:"served"`
	Reason string `json:"reason,omitempty"`
	Detail string `json:"-"`
}

func (a *API) Web() Web {
	f, err := os.OpenInRoot(a.webDir, "index.html")
	if errors.Is(err, fs.ErrNotExist) {
		if _, dirErr := os.Stat(a.webDir); errors.Is(dirErr, fs.ErrNotExist) {
			return Web{Reason: Missing}
		}
		return Web{Reason: NoIndex}
	}
	if err == nil {
		defer f.Close()
		var info fs.FileInfo
		info, err = f.Stat()
		if err == nil && !info.Mode().IsRegular() {
			return Web{Reason: Unreadable, Detail: "index.html is not a regular file"}
		}
	}
	if err != nil {
		return Web{Reason: Unreadable, Detail: err.Error()}
	}
	return Web{Served: true}
}

const policy = "default-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'"

// The bundled page applies the saved theme before loading the main script.
// Only allow the exact inline scripts shipped in the local index.
var inlineScript = regexp.MustCompile("(?is)<script>(.*?)</script>")

func indexPolicy(html []byte) string {
	csp := policy
	for _, match := range inlineScript.FindAllSubmatch(html, -1) {
		hash := sha256.Sum256(bytes.ReplaceAll(match[1], []byte("\r\n"), []byte("\n")))
		csp += " 'sha256-" + base64.StdEncoding.EncodeToString(hash[:]) + "'"
	}
	// Built-in SVG banners and local previews exist only in the browser.
	return csp + "; img-src 'self' data: blob:; media-src 'self' blob:"
}

func (a *API) static(w http.ResponseWriter, r *http.Request) {
	if dataPath(r.URL.Path) || (r.Method != "GET" && r.Method != "HEAD") {
		writeProblem(w, r, notFound)
		return
	}
	w.Header().Set("Content-Security-Policy", policy)
	if web := a.Web(); !web.Served {
		writeProblem(w, r, &problem{status: 404, Code: "notFound", Message: "API only: the web app is unavailable.", Data: web})
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
		writeProblem(w, r, notFound)
		return
	}
	f, err := os.OpenInRoot(a.webDir, name)
	if errors.Is(err, fs.ErrNotExist) && path.Ext(name) == "" {
		name = "index.html"
		f, err = os.OpenInRoot(a.webDir, name)
	}
	if err != nil {
		writeProblem(w, r, notFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeProblem(w, r, notFound)
		return
	}
	if name == "index.html" {
		html, err := io.ReadAll(f)
		if err != nil {
			writeProblem(w, r, err)
			return
		}
		w.Header().Set("Content-Security-Policy", indexPolicy(html))
		http.ServeContent(w, r, name, info.ModTime(), bytes.NewReader(html))
		return
	}
	http.ServeContent(w, r, name, info.ModTime(), f)
}
