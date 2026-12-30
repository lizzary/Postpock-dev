package httpapi

func (a *API) connectionRoutes() {
	const base = "/api/connections/{id}"
	noBody(a, "GET /api/connections", func(o operation) (any, error) { return o.Connections.List(), nil })
	noBody(a, "POST "+base+"/sign-in", func(o operation) (any, error) { return o.Connections.SignIn(o.id) })
	noBody(a, "POST "+base+"/sign-in/continue", func(o operation) (any, error) { return o.Connections.Continue(o.id) })
	noBody(a, "DELETE "+base+"/sign-in", func(o operation) (any, error) { return nil, o.Connections.Cancel(o.id) })
	noBody(a, "DELETE "+base, func(o operation) (any, error) { return nil, o.Connections.Disconnect(o, o.id) })
	noBody(a, "GET "+base+"/authors", func(o operation) (any, error) { return o.Connections.AuthorsIn(o, o.id, o.DB) })
	noBody(a, "POST "+base+"/authors/refresh", func(o operation) (any, error) { return o.Connections.Refresh(o.id) })
	route(a, "POST "+base+"/authors/add", func(o operation, in idList) (any, error) {
		return o.Connections.AddTo(o, o.id, in.IDs, o.DB, o.Bus)
	})
}
