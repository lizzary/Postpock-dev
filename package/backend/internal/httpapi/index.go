package httpapi

import (
	"errors"
	"net/http"

	"postpock/internal/host"
	"postpock/internal/indexing"
	"postpock/internal/models"
	"postpock/internal/workspace"
)

type downloadModel struct {
	Reset bool `json:"reset"`
}

type dismissReminder struct {
	Never bool `json:"never"`
}

// Model selection and download jobs are shared by the open libraries. Waiting for
// inference to finish while holding a library lease would invert the lock
// order of an index commit. Bind serializes selection with library changes.
func modelRoute[T any](a *API, pattern string, run func(*http.Request, T) (any, error)) {
	a.mux.HandleFunc(pattern, a.endpoint(func(w http.ResponseWriter, r *http.Request) (any, error) {
		_, generation, _ := a.Databases.Status()
		if _, err := query(r); err != nil {
			return nil, err
		}
		var input T
		if r.ContentLength != 0 {
			if err := decode(w, r, &input); err != nil {
				return nil, err
			}
		}
		// Check primary health without holding the lease during inference.
		_, release, err := a.Databases.Acquire(r.Context())
		if err != nil {
			return nil, err
		}
		release()
		if _, current, _ := a.Databases.Status(); current != generation {
			return nil, workspace.ErrSwitching
		}
		return run(r, input)
	}))
}

// The directory belongs to the program and can be set even without an open library.
func (a *API) changeModelDirectory(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := query(r); err != nil {
		return nil, err
	}
	var in struct {
		Path string `json:"path"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	if err := a.Models.SetDirectory(r.Context(), in.Path); err != nil {
		if errors.Is(err, models.ErrDirectory) && !host.DiskFull(err) {
			return nil, folderError(err)
		}
		return nil, err
	}
	return a.info(w, r)
}

func (a *API) indexRoutes() {
	a.mux.HandleFunc("PUT /api/models/directory", a.endpoint(a.changeModelDirectory))
	modelRoute(a, "GET /api/models", func(_ *http.Request, _ struct{}) (any, error) {
		a.Models.Refresh()
		return a.Models.List(), nil
	})
	modelRoute(a, "POST /api/models/{id}/download", func(r *http.Request, in downloadModel) (any, error) {
		return a.Models.Download(r.Context(), r.PathValue("id"), in.Reset)
	})
	modelRoute(a, "PUT /api/models/{id}/use", func(r *http.Request, _ struct{}) (any, error) {
		if err := a.Models.Use(r.Context(), r.PathValue("id")); err != nil {
			return nil, err
		}
		return a.Models.List(), nil
	})
	modelRoute(a, "DELETE /api/models/{id}", func(r *http.Request, _ struct{}) (any, error) {
		return nil, a.Models.Delete(r.Context(), r.PathValue("id"))
	})
	noBody(a, "GET /api/index", func(o operation) (any, error) { return o.indexes().Overview(o) })
	noBody(a, "GET /api/index/posts", func(o operation) (any, error) {
		parts, err := flag(o, "parts")
		if err != nil {
			return nil, err
		}
		platform, author := o.q.Get("platformId"), o.q.Get("authorId")
		platforms, err := o.platformMap()
		if err != nil {
			return nil, err
		}
		if platforms == nil {
			return o.Index.Posts(o, platform, author, parts)
		}
		return o.indexes().Posts(o, platforms, platform, author, parts)
	}, "platformId", "authorId", "parts")
	noBody(a, "GET /api/index/posts/{id}/files", func(o operation) (any, error) { return o.Index.Files(o, o.id) })
	route(a, "POST /api/index/runs", func(o operation, in indexing.Request) (any, error) { return o.indexes().Submit(o, in) })
	route(a, "PATCH /api/index/settings", func(o operation, in indexing.Patch) (any, error) { return o.Index.Update(o, in) })
	route(a, "POST /api/index/reminder/dismiss", func(o operation, in dismissReminder) (any, error) {
		for i, s := range o.All() {
			if err := s.Index.Dismiss(o, i == 0 && in.Never); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
}

func (s Services) indexes() indexing.Collection {
	all := s.All()
	services := make(indexing.Collection, len(all))
	for i, member := range all {
		services[i] = member.Index
	}
	return services
}
