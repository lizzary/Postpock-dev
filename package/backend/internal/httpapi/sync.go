package httpapi

import (
	"strings"

	"postpock/internal/library"
	"postpock/internal/syncing"
)

func (a *API) syncRoutes() {
	noBody(a, "GET /api/sync/scope", func(o operation) (any, error) { return o.Sync.Scope(o) })
	noBody(a, "GET /api/sync/checklists", func(o operation) (any, error) {
		return o.Sync.Checklists(o, strings.Split(o.q.Get("authorIds"), ","))
	}, "authorIds")
	type ignoreRequest struct {
		Items   []syncing.Target `json:"items"`
		Ignored *bool            `json:"ignored"`
	}
	route(a, "PUT /api/sync/ignored", func(o operation, in ignoreRequest) (any, error) {
		if in.Ignored == nil {
			return nil, library.InvalidField("ignored")
		}
		changed, err := o.Sync.SetIgnored(o, in.Items, *in.Ignored)
		return map[string][]syncing.Target{"changed": changed}, err
	})
	route(a, "POST /api/sync/checks", func(o operation, in syncing.Scope) (any, error) {
		return o.Sync.Checks(o, in)
	})
	type request struct {
		Items []syncing.Selection `json:"items"`
	}
	for _, name := range []string{"runs", "updates"} {
		route(a, "POST /api/sync/"+name, func(o operation, in request) (any, error) {
			return o.Sync.Submit(o, in.Items, name == "updates")
		})
	}
}
