package httpapi

import (
	"context"
	"net/http"

	"postpock/internal/workspace"
)

type DatabaseChange struct {
	Path, Mount, Detach, Promote string
	Attachments                  []string
}

type DatabaseInfo struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	Primary   bool   `json:"primary"`
	Available bool   `json:"available"`
	Problem   string `json:"problem,omitempty"`
}

type Storage interface {
	Databases
	Configure(context.Context, DatabaseChange) error
	DatabasesList(context.Context) ([]DatabaseInfo, error)
	SyncSettings(context.Context, []string, bool) error
}

func (a *API) storageRoutes() {
	register := func(pattern string, edit func(Storage, http.ResponseWriter, *http.Request) error) {
		a.mux.HandleFunc(pattern, a.endpoint(func(w http.ResponseWriter, r *http.Request) (any, error) {
			if _, err := query(r); err != nil {
				return nil, err
			}
			m, ok := a.Databases.(Storage)
			if !ok {
				return nil, workspace.ErrUnavailable
			}
			if edit != nil {
				if err := edit(m, w, r); err != nil {
					return nil, err
				}
			}
			list, err := m.DatabasesList(r.Context())
			if err != nil {
				return nil, err
			}
			id := ""
			if len(list) > 0 {
				id = list[0].ID
			}
			return map[string]any{"primaryId": id, "databases": list}, nil
		}))
	}
	register("GET /api/database", nil)
	register("POST /api/database/mount", func(m Storage, w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Path string `json:"path"`
		}
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if in.Path == "" {
			return invalid("path")
		}
		return applyChange(m, w, r, DatabaseChange{Mount: in.Path})
	})
	register("DELETE /api/database/mount/{id}", func(m Storage, w http.ResponseWriter, r *http.Request) error {
		return applyChange(m, w, r, DatabaseChange{Detach: r.PathValue("id")})
	})
	register("PUT /api/database/primary", func(m Storage, w http.ResponseWriter, r *http.Request) error {
		var in struct {
			ID string `json:"id"`
		}
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if in.ID == "" {
			return invalid("id")
		}
		return applyChange(m, w, r, DatabaseChange{Promote: in.ID})
	})
	register("POST /api/database/sync", func(m Storage, w http.ResponseWriter, r *http.Request) error {
		var in struct {
			IDs []string `json:"ids"`
			All bool     `json:"all"`
		}
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if in.All == (len(in.IDs) > 0) {
			return invalid("ids")
		}
		return m.SyncSettings(r.Context(), in.IDs, in.All)
	})
}

func applyChange(m Storage, w http.ResponseWriter, r *http.Request, c DatabaseChange) error {
	if err := m.Configure(r.Context(), c); err != nil {
		return storageProblem(w, err)
	}
	return nil
}
