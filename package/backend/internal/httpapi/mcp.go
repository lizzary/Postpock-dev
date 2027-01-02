package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"postpock/internal/access"
	"postpock/internal/events"
	"postpock/internal/mcpserver"
	"postpock/internal/store"
	"postpock/internal/workspace"
)

// Only these routes use Bearer authentication. Management APIs still need
// the browser session and the ordinary same-origin write checks.
func mcpPath(path string) bool {
	return path == "/mcp" || strings.HasPrefix(path, "/mcp/exports/")
}

func (s Services) keyStore() *access.Keys {
	if len(s.Members) < 2 {
		return s.Primary().Keys
	}
	attached := make([]*store.DB, 0, len(s.Members)-1)
	for _, db := range s.Members[1:] {
		attached = append(attached, db.DB)
	}
	return s.Primary().Keys.WithAttachments(attached)
}

func (a *API) mcpRoutes() {
	refresh := func() {
		err := a.Access.BindMCP(func(ctx context.Context) (*access.Keys, func(), error) {
			services, release, err := a.Databases.Acquire(ctx)
			return services.Keys, release, err
		})
		if err != nil && !errors.Is(err, workspace.ErrUnavailable) {
			a.Logger.Warn("Read MCP setting", "error", err)
		}
	}
	refresh()
	a.Events.OnChange(func(c events.Change) {
		if (c.Topic == events.Reset || c.Topic == events.Databases) && c.DatabaseID == "" {
			before := a.Access.State("").MCPEnabled
			refresh()
			if before != a.Access.State("").MCPEnabled {
				a.Events.Publish(events.Change{Topic: events.Access})
			}
		}
	})

	noBody(a, "GET /api/mcp/keys", func(o operation) (any, error) { return o.keyStore().List(o) })
	route(a, "POST /api/mcp/keys", func(o operation, in access.KeyInput) (any, error) { return o.keyStore().Save(o, "", in, false) })
	route(a, "PATCH /api/mcp/keys/{id}", func(o operation, in access.KeyInput) (any, error) {
		out, err := o.keyStore().Save(o, o.id, in, false)
		return out.Key, err
	})
	noBody(a, "DELETE /api/mcp/keys/{id}", func(o operation) (any, error) { return nil, o.keyStore().Delete(o, o.id) })
	noBody(a, "POST /api/mcp/keys/{id}/regenerate", func(o operation) (any, error) { return o.keyStore().Save(o, o.id, access.KeyInput{}, true) })
	a.mux.HandleFunc("/mcp", a.mcpRequest)
	a.mux.HandleFunc("GET /mcp/exports/{taskId}", a.mcpRequest)
}

func (a *API) mcpRequest(w http.ResponseWriter, r *http.Request) {
	if !a.Access.State("").MCPEnabled {
		writeProblem(w, r, notFound)
		return
	}
	if _, err := query(r); err != nil {
		writeProblem(w, r, err)
		return
	}
	unauthorized := func() {
		w.Header().Set("WWW-Authenticate", `Bearer realm="PostPock"`)
		writeProblem(w, r, &problem{status: http.StatusUnauthorized, Code: "unauthorized", Message: "A valid MCP key is required."})
	}
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || len(r.Header.Values("Authorization")) != 1 || !strings.EqualFold(scheme, "Bearer") || token == "" {
		unauthorized()
		return
	}
	_, generation, _ := a.Databases.Status()
	acquire := func(ctx context.Context) (mcpserver.Scope, func(), error) {
		if !a.Access.State("").MCPEnabled {
			return mcpserver.Scope{}, nil, access.ErrUnauthorized
		}
		services, release, err := a.Databases.Acquire(ctx)
		if err != nil {
			return mcpserver.Scope{}, nil, err
		}
		if _, current, _ := a.Databases.Status(); current != generation {
			release()
			return mcpserver.Scope{}, nil, workspace.ErrSwitching
		}
		enabled, err := services.Keys.Enabled(ctx)
		if err != nil || !enabled {
			release()
			if err == nil {
				err = access.ErrUnauthorized
			}
			return mcpserver.Scope{}, nil, err
		}
		keys := services.keyStore()
		key, err := keys.Authenticate(ctx, token)
		if err != nil {
			release()
			return mcpserver.Scope{}, nil, err
		}
		scope := mcpserver.Scope{Key: key, Keys: keys, Tasks: a.Tasks, Language: services.Prefs.Snapshot().Language, BaseURL: "http://" + r.Host}
		for _, db := range services.All() {
			scope.Members = append(scope.Members, mcpserver.Member{Library: db.Library, Files: db.Files, Exports: db.Exports})
		}
		scope.Member = scope.Members[0]
		scope.Owner = func(ctx context.Context, kind, id string) (string, error) {
			db, err := services.Owner(ctx, kind, id)
			return db.ID, err
		}
		return scope, release, nil
	}
	scope, release, err := acquire(r.Context())
	if errors.Is(err, access.ErrUnauthorized) {
		unauthorized()
		return
	}
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if id := r.PathValue("taskId"); id != "" {
		reader, err := scope.Download(r.Context(), id)
		release()
		if err != nil {
			writeProblem(w, r, err)
			return
		}
		serveArchive(w, r, id, reader)
		return
	}
	release()
	mcpserver.Handler(a.Version, scope.Key, acquire, a.Logger, maxBody).ServeHTTP(w, r)
}
