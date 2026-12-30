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
	noBody(a, "GET /api/sync/checklists", func(o operation) (any, error) {
		return o.syncLibraries().Checklists(o, strings.Split(o.q.Get("authorIds"), ","))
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
	route(a, "POST /api/sync/checks", func(o operation, in syncing.Scope) (any, error) {
		return o.syncLibraries().Checks(o, in)
	})
	type request struct {
		Items []syncing.Selection `json:"items"`
	}
	for _, name := range []string{"runs", "updates"} {
		route(a, "POST /api/sync/"+name, func(o operation, in request) (any, error) {
			return o.syncLibraries().Submit(o, in.Items, name == "updates")
		})
	}
}
