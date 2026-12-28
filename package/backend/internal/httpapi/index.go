package httpapi

import (
	"net/http"

	"postpock/internal/indexing"
	"postpock/internal/workspace"
)

type downloadModel struct {
	Reset bool `json:"reset"`
}

type dismissReminder struct {
	Never bool `json:"never"`
}

// Model files and their download jobs belong to the process. Waiting for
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
		if _, current, _ := a.Databases.Status(); current != generation {
			return nil, workspace.ErrSwitching
		}
		return run(r, input)
	}))
}

func (a *API) indexRoutes() {
	modelRoute(a, "GET /api/models", func(_ *http.Request, _ struct{}) (any, error) { return a.Models.List(), nil })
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
	noBody(a, "GET /api/index", func(o operation) (any, error) { return o.Index.Overview(o) })
	noBody(a, "GET /api/index/posts", func(o operation) (any, error) {
		parts, err := flag(o, "parts")
		if err != nil {
			return nil, err
		}
		return o.Index.Posts(o, o.q.Get("platformId"), o.q.Get("authorId"), parts)
	}, "platformId", "authorId", "parts")
	noBody(a, "GET /api/index/posts/{id}/files", func(o operation) (any, error) { return o.Index.Files(o, o.id) })
	route(a, "POST /api/index/runs", func(o operation, in indexing.Request) (any, error) { return o.Index.Submit(o, in) })
	route(a, "PATCH /api/index/settings", func(o operation, in indexing.Patch) (any, error) { return o.Index.Update(o, in) })
	route(a, "POST /api/index/reminder/dismiss", func(o operation, in dismissReminder) (any, error) { return nil, o.Index.Dismiss(o, in.Never) })
}
