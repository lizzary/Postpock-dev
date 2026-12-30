package httpapi

import (
	"math/rand/v2"
	"net/http"
	"strconv"

	"postpock/internal/content"
	"postpock/internal/library"
	"postpock/internal/models"
	"postpock/internal/search"
)

type noteRequest struct {
	Notes []library.Note `json:"notes"`
}

func (a *API) mediaRoutes() {
	route(a, "PUT /api/files/{id}/notes", func(o operation, in noteRequest) (any, error) {
		return o.Library.SaveNotes(o, o.id, in.Notes)
	})
	a.mux.HandleFunc("POST /api/media/query", a.endpoint(a.mediaQuery))
	route(a, "POST /api/media/items", func(o operation, in idList) (any, error) {
		items, err := o.Libraries().MediaItems(o, in.IDs)
		if err != nil {
			return nil, err
		}
		image, text := a.Models.Current("image"), a.Models.Current("text")
		status := func(db Services, id, current, model, selected string) string {
			switch {
			case db.Index != nil && db.Index.Queued(id):
				return "queued"
			case current == "indexed" && model != selected:
				return "stale"
			}
			return current
		}
		for i, item := range items {
			db := o.Services
			if item.DatabaseID != "" {
				db, err = o.ByID(item.DatabaseID)
				if err != nil {
					return nil, err
				}
			}
			items[i].IndexStatus = status(db, item.ID, item.IndexStatus, item.IndexModel, image.ID)
			if item.NotesIndex != "" {
				items[i].NotesIndex = status(db, item.Post.ID, item.NotesIndex, item.NotesModel, text.ID)
			}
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

func (a *API) mediaQuery(w http.ResponseWriter, r *http.Request) (any, error) {
	var in search.MediaQuery
	s, err := a.beginSearch(w, r, &in)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	ctx := r.Context()
	var image, text models.Spec
	if in.PictureID != "" {
		image = s.models.Current("image")
		if image.ID == "" {
			return nil, models.ErrGone
		}
		in.Picture, err = s.vector(ctx, "picture", image, in.PictureID, nil)
		if err != nil {
			return nil, err
		}
	}
	if in.Fuzzy && content.Normalize(in.Text) != "" {
		if text = s.models.Current("text"); text.ID != "" {
			in.Meaning, err = s.vector(ctx, "meaning", text, in.Text, nil)
			if err != nil {
				return nil, err
			}
		}
	}
	services, release, err := s.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	out, err := in.RunAll(ctx, services.Libraries())
	if err == nil && (image.ID != "" && s.models.Current("image") != image || text.ID != "" && s.models.Current("text") != text) {
		return nil, models.ErrGone
	}
	return out, err
}
