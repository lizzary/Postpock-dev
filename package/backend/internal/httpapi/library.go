package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"postpock/internal/ingest"
	"postpock/internal/library"
	"postpock/internal/settings"
	"postpock/internal/workspace"
)

// Read the body before entering the gate. Check the generation again in
// case a slow client was still sending an edit during a switch.
type operation struct {
	context.Context
	id string
	q  url.Values
	Services
}

func route[T any](a *API, pattern string, run func(operation, T) (any, error), keys ...string) {
	keys = append(keys, "databaseId")
	a.mux.HandleFunc(pattern, a.endpoint(func(w http.ResponseWriter, r *http.Request) (any, error) {
		_, generation, _ := a.Databases.Status()
		q, err := query(r, keys...)
		if err != nil {
			return nil, err
		}
		var in T
		if _, empty := any(in).(struct{}); !empty || r.ContentLength != 0 {
			if err := decode(w, r, &in); err != nil {
				return nil, err
			}
		}
		if profile, ok := any(in).(library.AuthorInput); ok {
			for _, id := range profile.Pictures() {
				if id != nil && strings.HasPrefix(*id, "upload_") {
					free, err := a.Tasks.Compute(r.Context())
					if err != nil {
						return nil, err
					}
					defer free()
					break
				}
			}
		}
		services, release, err := a.Databases.Acquire(r.Context())
		if err != nil {
			return nil, err
		}
		defer release()
		if _, current, _ := a.Databases.Status(); current != generation {
			return nil, workspace.ErrSwitching
		}
		o := operation{r.Context(), r.PathValue("id"), q, services}
		if err := o.selectDatabase(pattern, in); err != nil {
			return nil, err
		}
		return run(o, in)
	}))
}

func (o operation) presentPost(post library.Post, err error) (library.Post, error) {
	if err == nil && len(o.Members) > 1 {
		post.DatabaseID = o.ID
		for _, d := range o.Members {
			if d.ID != o.ID {
				d.Library.ResolveMissing(o, &post)
			}
		}
	}
	return post, err
}

func noBody(a *API, pattern string, run func(operation) (any, error), keys ...string) {
	route(a, pattern, func(o operation, _ struct{}) (any, error) { return run(o) }, keys...)
}

type idList struct {
	IDs []string `json:"ids"`
}
type undoRequest struct {
	Token string `json:"token"`
}

func (a *API) databaseRoutes() {
	a.mux.HandleFunc("PUT /api/database", a.endpoint(a.changeDatabase))
	noBody(a, "GET /api/settings", func(o operation) (any, error) { return o.Prefs.Snapshot(), nil })
	route(a, "PATCH /api/settings", func(o operation, in settings.Patch) (any, error) { return o.Prefs.Update(o, in) })
	noBody(a, "GET /api/home", func(o operation) (any, error) { return o.Libraries().Home(o) })
	noBody(a, "GET /api/platforms", func(o operation) (any, error) {
		m, err := o.Libraries().VisiblePlatforms(o)
		if err != nil {
			return nil, err
		}
		return m.Platforms, nil
	})
	route(a, "POST /api/platforms", savePlatform)
	route(a, "PATCH /api/platforms/{id}", savePlatform)
	route(a, "PUT /api/platforms/order", func(o operation, in idList) (any, error) {
		o.Selected = false
		return o.Libraries().OrderPlatforms(o, in.IDs)
	})

	noBody(a, "GET /api/authors", func(o operation) (any, error) { return o.Libraries().Authors(o) })
	route(a, "POST /api/authors", saveAuthor)
	noBody(a, "GET /api/authors/{id}", readAuthor)
	route(a, "PATCH /api/authors/{id}", saveAuthor)
	for _, kind := range []string{"author", "platform"} {
		path := "/api/" + kind + "s/{id}"
		noBody(a, "GET "+path+"/deletion", func(o operation) (any, error) { return o.Library.Deletion(o, kind, o.id) })
		noBody(a, "DELETE "+path, func(o operation) (any, error) { return deleteCatalog(o, kind) }, "snapshot")
	}

	noBody(a, "GET /api/authors/{id}/posts", postList, "page", "pageSize", "sort", "order", "idsOnly")
	route(a, "POST /api/authors/{id}/posts", func(o operation, in library.NewPost) (any, error) { return o.Files.Create(o, o.id, in) })
	route(a, "POST /api/posts/import", func(o operation, in ingest.ImportRequest) (any, error) {
		m, err := o.platformMap()
		if err != nil {
			return nil, err
		}
		if m != nil {
			in.PlatformID, err = m.LocalPlatform(o.ID, in.PlatformID)
			if err != nil {
				return nil, err
			}
		}
		return o.Files.Import(o, in, "")
	})
	a.mux.HandleFunc("GET /api/posts/import/files", a.endpoint(importFiles))
	noBody(a, "GET /api/posts/{id}", func(o operation) (any, error) { return o.presentPost(o.Library.Post(o, o.id)) })
	route(a, "PATCH /api/posts/{id}", func(o operation, in library.PostPatch) (any, error) {
		p, accepted, err := o.Files.Update(o, o.id, in)
		if accepted.TaskID != "" {
			return accepted, err
		}
		return o.presentPost(p, err)
	})
	route(a, "POST /api/posts/delete", deletePosts)
	route(a, "POST /api/posts/restore", restorePosts)
	noBody(a, "POST /api/posts/{id}/views", func(o operation) (any, error) { return nil, o.Library.RecordView(o, o.id) })
	noBody(a, "GET /api/posts/random", randomPost, "authorId")
	noBody(a, "GET /api/posts/covers", func(o operation) (any, error) {
		limit, err := number(o.q, "limit")
		if err != nil {
			return nil, err
		}
		return postCovers(o, limit)
	}, "authorId", "limit")
	noBody(a, "GET /api/views/{id}", func(o operation) (any, error) {
		c, err := viewLibraries(o)
		if err != nil {
			return nil, err
		}
		return c.View(o, o.id)
	})
	route(a, "PUT /api/views/{id}", func(o operation, in json.RawMessage) (any, error) {
		c, err := viewLibraries(o)
		if err != nil {
			return nil, err
		}
		return nil, c.SaveView(o, o.id, in)
	})
}

// Searching a drive does not involve the library, so it must not hold its gate.
func importFiles(_ http.ResponseWriter, r *http.Request) (any, error) {
	q, err := query(r, "path")
	if err != nil {
		return nil, err
	}
	found, err := ingest.FindMarkdown(r.Context(), q.Get("path"))
	return found, folderError(err)
}

func postList(o operation) (any, error) {
	var q library.PostQuery
	var err error
	if q.Page, err = number(o.q, "page"); err != nil {
		return nil, err
	}
	if q.PageSize, err = number(o.q, "pageSize"); err != nil {
		return nil, err
	}
	q.Sort, q.Order = o.q.Get("sort"), o.q.Get("order")
	switch o.q.Get("idsOnly") {
	case "true":
		q.IDsOnly = true
	case "", "false":
	default:
		return nil, invalid("idsOnly")
	}
	return o.Library.Posts(o, o.id, q)
}
