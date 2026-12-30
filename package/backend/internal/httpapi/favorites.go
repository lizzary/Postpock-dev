package httpapi

import "postpock/internal/library"

func (a *API) favoriteRoutes() {
	noBody(a, "GET /api/favorites", func(o operation) (any, error) {
		return o.Libraries().Favorites(o, o.q.Get("sort"), o.q.Get("kind"))
	}, "sort", "kind")
	route(a, "PATCH /api/favorites", func(o operation, in library.FavoriteChange) (any, error) {
		return nil, o.Libraries().ChangeFavorites(o, in)
	})
	route(a, "POST /api/favorites/items", func(o operation, in idList) (any, error) {
		return o.Libraries().FavoriteItems(o, in.IDs)
	})
	route(a, "PUT /api/favorites/order", func(o operation, in idList) (any, error) {
		o.Selected = false
		return nil, o.Libraries().OrderFavorites(o, in.IDs)
	})
	a.mux.HandleFunc("POST /api/favorites/search", a.search(true))
}
