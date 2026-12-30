package httpapi

import "postpock/internal/connect"

// Each library keeps its own account and login progress for a connector.
func (s Services) connectionStatuses() []connect.Status {
	var list []connect.Status
	for _, db := range s.All() {
		status := db.Connections.List()
		for i := range status {
			status[i].DatabaseID = db.ID
		}
		list = append(list, status...)
	}
	return list
}

func (a *API) connectionRoutes() {
	const base = "/api/connections/{id}"
	noBody(a, "GET /api/connections", func(o operation) (any, error) { return o.connectionStatuses(), nil })
	noBody(a, "POST "+base+"/sign-in", func(o operation) (any, error) { return o.Connections.SignIn(o.id) })
	noBody(a, "POST "+base+"/sign-in/continue", func(o operation) (any, error) { return o.Connections.Continue(o.id) })
	noBody(a, "DELETE "+base+"/sign-in", func(o operation) (any, error) { return nil, o.Connections.Cancel(o.id) })
	noBody(a, "DELETE "+base, func(o operation) (any, error) { return nil, o.Connections.Disconnect(o, o.id) })
	noBody(a, "GET "+base+"/authors", func(o operation) (any, error) { return o.Connections.Authors(o, o.id) })
	noBody(a, "POST "+base+"/authors/refresh", func(o operation) (any, error) { return o.Connections.Refresh(o.id) })
	route(a, "POST "+base+"/authors/add", func(o operation, in idList) (any, error) {
		return o.Connections.Add(o, o.id, in.IDs)
	})
}
