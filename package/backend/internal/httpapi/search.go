package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"postpock/internal/content"
	"postpock/internal/library"
	"postpock/internal/models"
	"postpock/internal/search"
	"postpock/internal/store"
	"postpock/internal/workspace"
)

type queryModels interface {
	Current(string) models.Spec
	Encode(context.Context, models.Spec, models.Input) ([]float32, error)
}

type searchSession struct {
	dbs        Databases
	models     queryModels
	cache      *search.Cache
	generation uint64
	favorites  bool
}

func (a *API) beginSearch(w http.ResponseWriter, r *http.Request, in any) (searchSession, error) {
	_, generation, _ := a.Databases.Status()
	if _, err := query(r); err != nil {
		return searchSession{}, err
	}
	if err := decode(w, r, in); err != nil {
		return searchSession{}, err
	}
	s := searchSession{dbs: a.Databases, models: a.Models, cache: &a.vectors, generation: generation}
	_, release, err := s.acquire(r.Context())
	if err != nil {
		return searchSession{}, err
	}
	release()
	return s, nil
}

// Never keep a lease while waiting for a model, or for a slow stream
// reader. Recheck the generation on every re-entry, including cache hits.
func (s searchSession) acquire(ctx context.Context) (Services, func(), error) {
	services, release, err := s.dbs.Acquire(ctx)
	if err != nil {
		return Services{}, nil, err
	}
	if _, generation, _ := s.dbs.Status(); generation != s.generation {
		release()
		return Services{}, nil, workspace.ErrSwitching
	}
	return services, release, nil
}

func (s searchSession) vector(ctx context.Context, method string, spec models.Spec, value string, loading func()) (store.Vector, error) {
	v := store.Vector{Model: spec.ID, Threshold: spec.Threshold}
	in := models.Input{Query: true, Loading: loading}
	if method == "picture" {
		services, release, err := s.acquire(ctx)
		if err != nil {
			return v, err
		}
		file, err := services.Files.OpenPicture(ctx, value)
		release()
		if err != nil {
			return v, err
		}
		defer file.Close()
		in.Image = file
		v.Threshold = spec.PictureThreshold
		value = strconv.FormatUint(s.generation, 10) + ":" + value
	} else {
		value = strings.Join(strings.Fields(value), " ")
		in.Text = value
	}
	var err error
	v.Values, err = s.cache.Encode(spec.ID, method, value, func() ([]float32, error) {
		return s.models.Encode(ctx, spec, in)
	})
	if err == nil && s.models.Current(spec.Kind) != spec {
		err = models.ErrGone
	}
	return v, err
}

func (a *API) search(favorites bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in search.WordQuery
		s, err := a.beginSearch(w, r, &in)
		if err != nil {
			writeProblem(w, r, err)
			return
		}
		s.favorites = favorites
		if favorites && len(in.Fields) == 0 {
			in.Fields = []string{"title", "body", "notes", "file", "image"}
		}
		words, err := in.Prepare()
		if err != nil {
			writeProblem(w, r, err)
			return
		}
		s.stream(w, r, in, words)
	}
}

type searchMethod struct {
	name string
	spec models.Spec
}

func (s searchSession) plan(in search.WordQuery) ([]searchMethod, map[string]string) {
	var methods []searchMethod
	skipped := map[string]string{}
	text := content.Normalize(in.Text) != ""
	add := func(name string, enabled bool, missing string, spec models.Spec) {
		switch {
		case !enabled:
			skipped[name] = missing
		case name != "words" && spec.ID == "":
			skipped[name] = "modelMissing"
		default:
			methods = append(methods, searchMethod{name, spec})
		}
	}
	image := s.models.Current("image")
	add("words", text, "noText", models.Spec{})
	add("meaning", text && in.Fuzzy, "disabled", s.models.Current("text"))
	add("scenes", text && slices.Contains(in.Fields, "image"), "disabled", image)
	add("picture", in.PictureID != "", "noImage", image)
	return methods, skipped
}

type searchUpdate struct {
	frame map[string]any
	err   error
}

type exactMatches struct {
	words     search.WordResult
	favorites []search.FavoriteHit
}

func (s searchSession) stream(w http.ResponseWriter, r *http.Request, in search.WordQuery, words search.Words) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	encoder := json.NewEncoder(w)
	send := func(frame any) bool {
		if ctx.Err() != nil {
			return false
		}
		controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
		defer controller.SetWriteDeadline(time.Time{})
		return encoder.Encode(frame) == nil && controller.Flush() == nil
	}
	methods, skipped := s.plan(in)
	running := make([]string, len(methods))
	for i, m := range methods {
		running[i] = m.name
	}
	if !send(map[string]any{"type": "start", "running": running, "skipped": skipped}) || ctx.Err() != nil {
		return
	}

	// Each method can publish loading, searching and one final frame.
	// A slow network reader must not stall a model's loading callback.
	updates := make(chan searchUpdate, 3*len(methods))
	publish := func(update searchUpdate) {
		select {
		case updates <- update:
		case <-ctx.Done():
		}
	}
	var tasks sync.WaitGroup
	// Queue the words result before meaning, even when the query vector
	// is cached. Its full set of matched post keys is needed for exclusion.
	ready := make(chan exactMatches, 1)
	for _, m := range methods {
		tasks.Go(func() {
			status := func(state string) {
				publish(searchUpdate{frame: map[string]any{"type": "status", "method": m.name, "status": state}})
			}
			frame := map[string]any{"type": "result", "method": m.name}
			exact, err := s.runMethod(ctx, m, in, words, ready, status, frame)
			if err != nil {
				frame = map[string]any{"type": "status", "method": m.name, "status": "failed", "code": searchError(err)}
			}
			publish(searchUpdate{frame, err})
			if m.name == "words" {
				ready <- exact
			}
		})
	}
	go func() { tasks.Wait(); close(updates) }()
	for {
		select {
		case <-ctx.Done():
			return
		case update, ok := <-updates:
			if !ok {
				send(map[string]string{"type": "end"})
				return
			}
			if update.err != nil && update.frame["code"] == "internal" {
				w.(*response).cause = errors.Join(w.(*response).cause, update.err)
			}
			if !send(update.frame) {
				return
			}
		}
	}
}

func (s searchSession) runMethod(ctx context.Context, m searchMethod, in search.WordQuery, words search.Words, ready <-chan exactMatches, status func(string), frame map[string]any) (exactMatches, error) {
	var exact exactMatches
	var v store.Vector
	if m.name != "words" {
		value := in.Text
		if m.name == "picture" {
			value = in.PictureID
		}
		var err error
		v, err = s.vector(ctx, m.name, m.spec, value, func() { status("loading") })
		if err != nil {
			return exact, err
		}
	}
	status("searching")
	if m.name == "meaning" {
		select {
		case exact = <-ready:
		case <-ctx.Done():
			return exact, ctx.Err()
		}
	}
	services, release, err := s.acquire(ctx)
	if err != nil {
		return exact, err
	}
	defer release()
	var hasPictures bool
	switch {
	case s.favorites:
		var hits []search.FavoriteHit
		if m.name == "words" {
			hits, err = words.FavoriteWords(ctx, services.Library)
			exact.favorites = hits
		} else {
			hits, err = words.FavoriteVectors(ctx, services.Library, v, m.name == "meaning", exact.favorites)
		}
		frame["total"], frame["favorites"] = len(hits), hits
		hasPictures = len(hits) > 0
	case m.name == "words":
		exact.words, err = words.Run(ctx, services.Library)
		frame["total"], frame["posts"], frame["authors"] = exact.words.Total, exact.words.Posts, exact.words.Authors
	case m.name == "meaning":
		var hits search.MeaningResult
		hits, err = words.Meaning(ctx, services.Library, v, exact.words)
		frame["total"], frame["posts"] = hits.Total, hits.Posts
	default:
		var images []search.ImageHit
		images, err = words.Images(ctx, services.Library, v, m.name == "picture")
		frame["images"] = images
		hasPictures = len(images) > 0
	}
	if m.name == "picture" && err == nil {
		if !hasPictures {
			hasPictures, err = words.HasIndexedPictures(ctx, services.Library, v.Model, s.favorites)
		}
		frame["hasIndexedPictures"] = hasPictures
	}
	if m.name != "words" && err == nil && s.models.Current(m.spec.Kind) != m.spec {
		err = models.ErrGone
	}
	return exact, err
}

func searchError(err error) string {
	var field library.InvalidField
	switch {
	case errors.Is(err, models.ErrGone):
		return "modelGone"
	case errors.Is(err, models.ErrMemory):
		return "modelMemory"
	case errors.Is(err, models.ErrGPU):
		return "gpuUnavailable"
	case errors.Is(err, models.ErrRuntime):
		return "modelRuntime"
	case errors.Is(err, workspace.ErrSwitching):
		return "switching"
	case errors.Is(err, library.ErrNotFound):
		return "notFound"
	case errors.As(err, &field):
		return "invalid"
	default:
		return "internal"
	}
}
