package httpapi

import (
	"context"

	"postpock/internal/snapshots"
)

func flag(o operation, key string) (bool, error) {
	switch o.q.Get(key) {
	case "true":
		return true, nil
	case "", "false":
		return false, nil
	default:
		return false, invalid(key)
	}
}

func deleteCatalog(o operation, kind string) (any, error) {
	save, err := flag(o, "snapshot")
	if err != nil {
		return nil, err
	}
	lib, connections, id := o.Library, o.Connections, o.id
	remove := func(ctx context.Context) error {
		drop := func() error { return lib.Delete(ctx, kind, id) }
		if kind == "platform" {
			return connections.Reset(id, drop)
		}
		return drop()
	}
	if save {
		if _, err := lib.Deletion(o, kind, id); err != nil {
			return nil, err
		}
		return o.Snapshots.Create(snapshots.CreateRequest{Name: "Before deleting " + kind + " " + id}, remove)
	}
	return nil, remove(o)
}

type loadSnapshot struct {
	SaveBefore bool `json:"saveBefore"`
}

func (a *API) snapshotRoutes() {
	a.mux.HandleFunc("GET /api/snapshots/{id}/previews/{fileId}", a.snapshotPreview)
	noBody(a, "GET /api/snapshots", func(o operation) (any, error) { return o.Snapshots.List(o) })
	noBody(a, "GET /api/snapshots/{id}/changes", func(o operation) (any, error) { return o.Snapshots.Changes(o, o.id) })
	route(a, "POST /api/snapshots", func(o operation, in snapshots.CreateRequest) (any, error) { return o.Snapshots.Create(in, nil) })
	route(a, "POST /api/snapshots/{id}/load", func(o operation, in loadSnapshot) (any, error) { return o.Snapshots.Load(o, o.id, in.SaveBefore) })
	noBody(a, "DELETE /api/snapshots/{id}", func(o operation) (any, error) {
		confirm, err := flag(o, "confirm")
		if err != nil {
			return nil, err
		}
		cleared, err := o.Snapshots.Visibility(o, o.id, true, confirm)
		return map[string]bool{"cleared": cleared}, err
	}, "confirm")
	noBody(a, "POST /api/snapshots/{id}/restore", func(o operation) (any, error) {
		_, err := o.Snapshots.Visibility(o, o.id, false, false)
		return nil, err
	})
	route(a, "POST /api/snapshots/inspect", func(o operation, in struct {
		Path string `json:"path"`
	}) (any, error) {
		return o.Snapshots.Inspect(o, in.Path)
	})
	for _, action := range []string{"export", "import"} {
		route(a, "POST /api/snapshots/"+action, func(o operation, in snapshots.ArchiveRequest) (any, error) {
			return o.Snapshots.Transfer(o, in, action == "import")
		})
	}
}
