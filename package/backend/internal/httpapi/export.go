package httpapi

import (
	"io"
	"net/http"
	"strconv"
	"time"

	"postpock/internal/exporting"
	"postpock/internal/library"
	"postpock/internal/tasks"
)

type selection struct {
	FileIDs []string `json:"fileIds"`
}

func (s Services) exportServices() exporting.Collection {
	var out exporting.Collection
	for _, db := range s.All() {
		out = append(out, db.Exports)
	}
	return out
}

func (a *API) exportRoutes() {
	route(a, "POST /api/exports/options", func(o operation, in exporting.OptionsRequest) (any, error) {
		return o.exportServices().Options(o, in, o.Prefs.Snapshot().Language)
	})
	route(a, "POST /api/exports/day-posts", func(o operation, in exporting.DayRequest) (any, error) {
		return o.exportServices().DayPosts(o, in)
	})
	route(a, "POST /api/exports/preview", func(o operation, in exporting.Request) (any, error) {
		return o.exportServices().Preview(o, in, o.Prefs.Snapshot().Language, time.Now())
	})
	route(a, "POST /api/exports", func(o operation, in exporting.Request) (any, error) {
		return o.exportServices().SubmitForKey(o, in, o.Prefs.Snapshot().Language, "")
	})
	route(a, "POST /api/downloads", func(o operation, in selection) (any, error) {
		token, err := o.exportServices().Register(o, in.FileIDs)
		return map[string]string{"token": token}, err
	})
	a.mux.HandleFunc("GET /api/downloads/{token}", a.archive)
	a.mux.HandleFunc("GET /api/exports/{taskId}/archive", a.archive)
}

func (a *API) archive(w http.ResponseWriter, r *http.Request) {
	if _, err := query(r); err != nil {
		writeProblem(w, r, err)
		return
	}
	services, release, err := a.Databases.Acquire(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	id := r.PathValue("taskId")
	var reader io.ReadSeekCloser
	if id != "" {
		reader, err = a.Tasks.Download(r.Context(), id)
		switch err {
		case tasks.ErrNotFound:
			err = library.ErrNotFound
		case tasks.ErrConflict:
			err = library.ErrConflict
		}
	} else {
		id = r.PathValue("token")
		reader, err = services.exportServices().Open(r.Context(), id)
	}
	release()
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	serveArchive(w, r, id, reader)
}

func serveArchive(w http.ResponseWriter, r *http.Request, id string, reader io.ReadSeekCloser) {
	defer func() {
		// ServeContent has already sent Content-Length. Never append an
		// error page or complete a truncated archive as a successful GET.
		if err := reader.Close(); err != nil {
			w.(*response).cause = err
			panic(http.ErrAbortHandler)
		}
	}()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="PostPock.zip"`)
	w.Header().Set("ETag", strconv.Quote(id))
	http.ServeContent(w, r, "PostPock.zip", time.Time{}, reader)
}
