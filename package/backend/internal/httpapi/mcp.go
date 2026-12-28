package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"postpock/internal/access"
	"postpock/internal/mcpserver"
	"postpock/internal/workspace"
)

// Only these routes use Bearer authentication. Management APIs still need
// the browser session and the ordinary same-origin write checks.
func mcpPath(path string) bool {
	return path == "/mcp" || strings.HasPrefix(path, "/mcp/exports/")
}

func (a *API) mcpRoutes() {
	noBody(a, "GET /api/mcp/keys", func(o operation) (any, error) { return o.Keys.List(o) })
	route(a, "POST /api/mcp/keys", func(o operation, in access.KeyInput) (any, error) { return o.Keys.Save(o, "", in, false) })
	route(a, "PATCH /api/mcp/keys/{id}", func(o operation, in access.KeyInput) (any, error) {
		out, err := o.Keys.Save(o, o.id, in, false)
		return out.Key, err
	})
	noBody(a, "DELETE /api/mcp/keys/{id}", func(o operation) (any, error) { return nil, o.Keys.Delete(o, o.id) })
	noBody(a, "POST /api/mcp/keys/{id}/regenerate", func(o operation) (any, error) { return o.Keys.Save(o, o.id, access.KeyInput{}, true) })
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
		key, err := services.Keys.Authenticate(ctx, token)
		if err != nil {
			release()
			return mcpserver.Scope{}, nil, err
		}
		return mcpserver.Scope{Key: key, Library: services.Library, Files: services.Files, Exports: services.Exports,
			Tasks: a.Tasks, Language: services.Prefs.Snapshot().Language, BaseURL: "http://" + r.Host}, release, nil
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
