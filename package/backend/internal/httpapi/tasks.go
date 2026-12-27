package httpapi

import (
	"net/http"

	"postpock/internal/tasks"
)

// Tasks remain available while the library is unavailable or switching.
// The scheduler never acquires a database connection to serve these routes.
func (a *API) taskRoutes() {
	route := func(pattern string, run func(string) (any, error)) {
		a.mux.HandleFunc(pattern, a.endpoint(func(w http.ResponseWriter, r *http.Request) (any, error) {
			if _, err := query(r); err != nil {
				return nil, err
			}
			if r.ContentLength != 0 {
				if err := decode(w, r, &struct{}{}); err != nil {
					return nil, err
				}
			}
			return run(r.PathValue("id"))
		}))
	}
	route("GET /api/tasks", func(string) (any, error) { return a.Tasks.List(), nil })
	route("POST /api/tasks/{id}/cancel", func(id string) (any, error) {
		err := a.Tasks.Cancel(id)
		switch err {
		case tasks.ErrNotFound:
			return nil, notFound
		case tasks.ErrConflict:
			return nil, &problem{status: http.StatusConflict, Code: "conflict", Message: "Task is no longer cancelable."}
		}
		return nil, err
	})
	route("DELETE /api/tasks/history", func(string) (any, error) {
		a.Tasks.ClearHistory()
		return nil, nil
	})
}
