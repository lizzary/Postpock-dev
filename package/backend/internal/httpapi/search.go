package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"

	"postpock/internal/search"
	"postpock/internal/workspace"
)

func (a *API) search(w http.ResponseWriter, r *http.Request) {
	_, generation, _ := a.Databases.Status()
	if _, err := query(r); err != nil {
		writeProblem(w, r, err)
		return
	}
	var input search.WordQuery
	if err := decode(w, r, &input); err != nil {
		writeProblem(w, r, err)
		return
	}
	words, err := input.Prepare()
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	ctx := r.Context()
	services, release, err := a.Databases.Acquire(ctx)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	release = sync.OnceFunc(release)
	defer release()
	if _, current, _ := a.Databases.Status(); current != generation {
		writeProblem(w, r, workspace.ErrSwitching)
		return
	}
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
	skipped := map[string]string{"meaning": "disabled", "scenes": "disabled", "picture": "noImage"}
	if input.Fuzzy {
		skipped["meaning"] = "modelMissing"
	}
	if slices.Contains(input.Fields, "image") {
		skipped["scenes"] = "modelMissing"
	}
	if !send(map[string]any{"type": "start", "running": []string{"words"}, "skipped": skipped}) ||
		!send(map[string]string{"type": "status", "method": "words", "status": "searching"}) {
		return
	}
	result, err := words.Run(ctx, services.Library)
	release() // A slow reader must not prevent a library switch.
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		w.(*response).cause = err
		if !send(map[string]string{"type": "status", "method": "words", "status": "failed", "code": "internal"}) {
			return
		}
	} else if !send(struct {
		Type   string `json:"type"`
		Method string `json:"method"`
		search.WordResult
	}{"result", "words", result}) {
		return
	}
	send(map[string]string{"type": "end"})
}
