package httpapi

import (
	"context"
	"net/url"
	"slices"

	"postpock/internal/snapshots"
)

func flag(q url.Values, key string) (bool, error) {
	switch q.Get(key) {
	case "true":
		return true, nil
	case "", "false":
		return false, nil
	default:
		return false, invalid(key)
	}
}

func deleteCatalog(o operation, kind string) (any, error) {
	save, err := flag(o.q, "snapshot")
	if err != nil {
		return nil, err
	}
	lib, connections, id := o.Library, o.Connections, o.id
	remove := func(ctx context.Context) error {
		drop := func() error { return lib.Delete(ctx, kind, id) }
		if kind == "platform" && o.ID == o.Primary().ID {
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
	noBody(a, "GET /api/snapshots", snapshotList)
	noBody(a, "GET /api/snapshots/{id}/changes", func(o operation) (any, error) { return o.Snapshots.Changes(o, o.id) })
	route(a, "POST /api/snapshots", createSnapshot)
	route(a, "POST /api/snapshots/{id}/load", func(o operation, in loadSnapshot) (any, error) { return o.Snapshots.Load(o, o.id, in.SaveBefore) })
	noBody(a, "DELETE /api/snapshots/{id}", func(o operation) (any, error) {
		confirm, err := flag(o.q, "confirm")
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
			if action == "export" && len(in.IDs) > 0 && len(o.All()) > 1 {
				// An archive has exactly one history. Never combine repositories.
				groups, err := o.Libraries().Partition(o, "snapshot", "ids", in.IDs)
				if err != nil {
					return nil, err
				}
				for i, group := range groups {
					if len(group) == len(in.IDs) {
						return o.All()[i].Snapshots.Transfer(o, in, false)
					}
				}
				return nil, invalid("ids")
			}
			return o.Snapshots.Transfer(o, in, action == "import")
		})
	}
}

// A selected author may already have been deleted. Its baseline still
// belongs to the same repository and may be part of a partial snapshot.
func createSnapshot(o operation, in snapshots.CreateRequest) (any, error) {
	if len(o.All()) == 1 || len(in.AuthorIDs) == 0 {
		return o.Snapshots.Create(in, nil)
	}
	groups, err := o.Libraries().Partition(o, "snapshotAuthor", "authorIds", in.AuthorIDs)
	if err != nil {
		return nil, err
	}
	var accepted snapshots.Accepted
	for i, d := range o.All() {
		ids := groups[i]
		if len(ids) == 0 {
			continue
		}
		job, err := d.Snapshots.Create(snapshots.CreateRequest{Name: in.Name, AuthorIDs: ids}, nil)
		if err != nil {
			return nil, err
		}
		if len(ids) == len(in.AuthorIDs) {
			return job, nil
		}
		if accepted.TaskID == "" {
			accepted.TaskID = job.TaskID
		}
		accepted.TaskIDs = append(accepted.TaskIDs, job.TaskID)
	}
	return accepted, nil
}

func snapshotList(o operation) (any, error) {
	if len(o.All()) == 1 {
		return o.Snapshots.List(o)
	}
	// The top-level current/working baseline belongs to the default target.
	// Each other library keeps its own independent current snapshot.
	type timeline struct {
		snapshots.Timeline
		CurrentByDatabase map[string]*string `json:"currentByDatabase"`
	}
	out := timeline{CurrentByDatabase: make(map[string]*string)}
	for i, d := range o.All() {
		line, err := d.Snapshots.List(o)
		if err != nil {
			return nil, err
		}
		out.CurrentByDatabase[d.ID] = line.CurrentID
		for j := range line.Snapshots {
			line.Snapshots[j].DatabaseID = d.ID
		}
		if i == 0 {
			out.Timeline = line
			continue
		}
		out.Bytes += line.Bytes
		out.Snapshots = append(out.Snapshots, line.Snapshots...)
	}
	slices.SortStableFunc(out.Snapshots, func(a, b snapshots.Snapshot) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}
