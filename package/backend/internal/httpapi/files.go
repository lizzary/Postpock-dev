package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"
	"time"

	"postpock/internal/host"
	"postpock/internal/media"
)

func (a *API) fileRoutes() {
	a.mux.HandleFunc("POST /api/uploads", a.endpoint(a.upload))
	a.mux.HandleFunc("GET /api/uploads/{uploadId}/preview", a.serveFile)
	noBody(a, "DELETE /api/uploads/{id}", func(o operation) (any, error) { return nil, o.Files.Discard(o.id) })
	a.mux.HandleFunc("GET /media/{fileId}", a.serveFile)
	a.mux.HandleFunc("GET /media/{fileId}/{size}", a.serveFile)
	a.mux.HandleFunc("GET /media/{fileId}/frames/{atMs}", a.serveFile)
	a.mux.HandleFunc("GET /api/files/{id}/download", a.serveFile)
}

func (a *API) upload(w http.ResponseWriter, r *http.Request) (any, error) {
	q, err := query(r, "name", "databaseId", "authorId", "postId")
	if err != nil {
		return nil, err
	}
	if q.Get("name") == "" {
		return nil, invalid("name")
	}
	services, release, err := a.Databases.Acquire(r.Context())
	if err != nil {
		return nil, err
	}
	if id := q.Get("databaseId"); id != "" {
		services, err = services.ByID(id)
	}
	if author := q.Get("authorId"); err == nil && author != "" {
		services, err = services.Owner(r.Context(), "author", author)
	}
	if post := q.Get("postId"); err == nil && post != "" {
		services, err = services.Owner(r.Context(), "post", post)
	}
	release()
	if err != nil {
		return nil, err
	}
	if r.ContentLength > 0 && services.Path != "" {
		dir := services.Path
		free, err := host.FreeSpace(dir)
		if err == nil && uint64(r.ContentLength) > free {
			return nil, &problem{status: 507, Code: "diskFull", Message: "Not enough free disk space.", Data: map[string]uint64{"additionalBytes": uint64(r.ContentLength) - free}}
		}
	}
	// The ordinary JSON read deadline is too short for a multi-GB stream.
	input := &uploadReader{r.Body, http.NewResponseController(w)}
	result, err := services.Files.Upload(r.Context(), q.Get("name"), input)
	if errors.Is(err, context.Canceled) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, invalid("body")
	}
	return result, err
}

type uploadReader struct {
	src  io.Reader
	ctrl *http.ResponseController
}

func (r *uploadReader) Read(buf []byte) (int, error) {
	r.ctrl.SetReadDeadline(time.Now().Add(time.Minute))
	return r.src.Read(buf)
}

func (a *API) serveFile(w http.ResponseWriter, r *http.Request) {
	if err := a.streamFile(w, r); err != nil {
		writeProblem(w, r, err)
	}
}

func (a *API) openFile(r *http.Request, id, size string) (io.ReadSeeker, string, string, error) {
	preview := r.PathValue("uploadId")
	if size != "" || preview != "" {
		switch size {
		case "", "small", "medium", "large":
		default:
			return nil, "", "", invalid("size")
		}
		free, err := a.Tasks.Compute(r.Context())
		if err != nil {
			return nil, "", "", err
		}
		defer free()
	}
	services, release, err := a.Databases.Acquire(r.Context())
	if err != nil {
		return nil, "", "", err
	}
	defer release()
	if dbID := r.URL.Query().Get("databaseId"); dbID != "" {
		services, err = services.ByID(dbID)
	} else if len(services.All()) > 1 {
		if preview != "" {
			services, err = services.uploadOwner(preview)
		} else {
			services, err = services.Owner(r.Context(), "file", id)
		}
	}
	if err != nil {
		return nil, "", "", err
	}
	if preview != "" {
		return services.Files.OpenPreview(r.Context(), preview)
	}
	if raw := r.PathValue("atMs"); raw != "" {
		at, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || at < 0 {
			return nil, "", "", invalid("atMs")
		}
		data, err := services.Library.FrameThumbnail(r.Context(), id, at)
		return bytes.NewReader(data), "frame.jpg", "image/jpeg", err
	}
	return services.Files.Open(r.Context(), id, size)
}

func (a *API) streamFile(w http.ResponseWriter, r *http.Request) error {
	if _, err := query(r, "databaseId"); err != nil {
		return err
	}
	size := r.PathValue("size")
	id := r.PathValue("fileId")
	download := r.PathValue("id") != ""
	if download {
		id = r.PathValue("id")
	}
	// An open Windows file remains readable across a deletion. No shared
	// gate or compute slot should be kept for the duration of the download.
	f, name, typ, err := a.openFile(r, id, size)
	if errors.Is(err, media.ErrNoPreview) {
		return &problem{status: 404, Code: "notFound", Message: "No preview is available.", Data: map[string]string{"reason": "noPreview"}}
	}
	if err != nil {
		return err
	}
	var modified time.Time
	if file, ok := f.(*os.File); ok {
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return err
		}
		modified = info.ModTime()
	}
	// Upload previews retain the middleware's no-store policy.
	if r.PathValue("uploadId") == "" && r.PathValue("atMs") == "" {
		visibility := "public"
		if a.Access.State(sessionID(r)).PasswordEnabled {
			visibility = "private"
		}
		w.Header().Set("Cache-Control", visibility+", max-age=31536000, immutable")
		w.Header().Set("ETag", strconv.Quote(id+"-"+size))
	}
	if download || !media.Inline(typ) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		typ = "application/octet-stream"
	} else {
		// A standalone browser player embeds this URL as its media source.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; base-uri 'none'")
	}
	w.Header().Set("Content-Type", typ)
	http.ServeContent(w, r, name, modified, f)
	return nil
}
