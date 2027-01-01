package httpapi

import (
	"cmp"
	"slices"
	"strings"

	"postpock/internal/library"
	"postpock/internal/syncing"
)

func (s Services) syncLibraries() syncing.Collection {
	var libraries syncing.Collection
	for _, db := range s.All() {
		libraries = append(libraries, db.Sync)
	}
	return libraries
}

func (a *API) syncRoutes() {
	noBody(a, "GET /api/sync/scope", func(o operation) (any, error) {
		scope, err := o.syncLibraries().Scope(o)
		if err != nil || len(o.All()) == 1 {
			return scope, err
		}
		display, err := o.Libraries().VisiblePlatforms(o)
		if err != nil {
			return nil, err
		}
		// A display alias can affect rank and label, never the connector ID.
		byID := make(map[string]library.Platform)
		for _, p := range display.Platforms {
			byID[p.ID] = p
		}
		for i, p := range scope {
			scope[i].Name = byID[display.DisplayID(p.ID)].Name
		}
		slices.SortStableFunc(scope, func(a, b syncing.Platform) int {
			return cmp.Compare(byID[display.DisplayID(a.ID)].Position, byID[display.DisplayID(b.ID)].Position)
		})
		return scope, nil
	})
	noBody(a, "GET /api/sync/lists", func(o operation) (any, error) {
		return o.syncLibraries().PostLists(o, strings.Split(o.q.Get("authorIds"), ","))
	}, "authorIds")
	type ignoreRequest struct {
		Items   []syncing.Target `json:"items"`
		Ignored *bool            `json:"ignored"`
	}
	route(a, "PUT /api/sync/ignored", func(o operation, in ignoreRequest) (any, error) {
		if in.Ignored == nil {
			return nil, library.InvalidField("ignored")
		}
		changed, err := o.syncLibraries().SetIgnored(o, in.Items, *in.Ignored)
		return map[string][]syncing.Target{"changed": changed}, err
	})
	route(a, "POST /api/sync/lists", func(o operation, in syncing.Scope) (any, error) {
		return o.syncLibraries().FetchLists(o, in)
	})
	type request struct {
		Items []syncing.Selection `json:"items"`
	}
	for _, name := range []string{"runs", "updates"} {
		route(a, "POST /api/sync/"+name, func(o operation, in request) (any, error) {
			return o.syncLibraries().Submit(o, in.Items, name == "updates")
		})
	}
	noBody(a, "GET /api/sync/updates", func(o operation) (any, error) {
		return o.syncLibraries().Updates(o)
	})
	noBody(a, "GET /api/sync/updates/{id}", func(o operation) (any, error) {
		update, err := o.Library.Update(o, o.id)
		if err != nil {
			return nil, err
		}
		for _, post := range []*library.Post{&update.Current, &update.Proposed} {
			if *post, err = o.presentPost(*post, nil); err != nil {
				return nil, err
			}
		}
		return update, nil
	})
	type decision struct {
		Items []library.UpdateRef `json:"items"`
	}
	route(a, "POST /api/sync/updates/apply", func(o operation, in decision) (any, error) {
		return o.syncLibraries().Apply(o, in.Items)
	})
	route(a, "POST /api/sync/updates/discard", func(o operation, in decision) (any, error) {
		return nil, o.syncLibraries().Discard(o, in.Items)
	})
}
