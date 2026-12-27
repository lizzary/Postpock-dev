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
		return in.Run(o, o.Library)
	})
	route(a, "POST /api/media/items", func(o operation, in idList) (any, error) {
		return o.Library.MediaItems(o, in.IDs)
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
		return search.MediaPicks(o, o.Library, seed, limit)
	}, "seed", "limit")
}
