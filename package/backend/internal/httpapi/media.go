package httpapi

import (
	"math/rand/v2"
	"strconv"

	"postpock/internal/library"
	"postpock/internal/search"
)

type noteRequest struct {
	Notes []library.Note `json:"notes"`
}

func (a *API) mediaRoutes() {
	route(a, "PUT /api/files/{id}/notes", func(o operation, in noteRequest) (any, error) {
		return o.Library.SaveNotes(o, o.id, in.Notes)
	})
	route(a, "POST /api/media/query", func(o operation, in search.MediaQuery) (any, error) {
		if err := in.Validate(); err != nil {
			return nil, err
		}
		in.TextModel, in.ImageModel = a.Models.Current("text").ID, a.Models.Current("image").ID
		return in.RunAll(o, o.Libraries())
	})
	a.mux.HandleFunc("POST /api/media/search", a.searchMedia)
	route(a, "POST /api/media/items", func(o operation, in idList) (any, error) {
		items, err := o.Libraries().MediaItems(o, in.IDs)
		if err != nil {
			return nil, err
		}
		for i, item := range items {
			db := o.Services
			if item.DatabaseID != "" {
				db, err = o.ByID(item.DatabaseID)
				if err != nil {
					return nil, err
				}
			}
			db.Index.ResolveMedia(&items[i])
		}
		return items, nil
	})
	noBody(a, "GET /api/media/picks", func(o operation) (any, error) {
		limit, err := number(o.q, "limit")
		if err != nil {
			return nil, err
		}
		seed := rand.Int64()
		if o.q.Has("seed") {
			seed, err = strconv.ParseInt(o.q.Get("seed"), 10, 64)
			if err != nil {
				return nil, invalid("seed")
			}
		}
		return search.MediaPicksAll(o, o.Libraries(), seed, limit)
	}, "seed", "limit")
}
