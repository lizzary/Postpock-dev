package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"postpock/internal/access"
	"postpock/internal/events"
)

func (a *API) stream(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		writeProblem(w, r, notFound)
		return
	}
	sub := a.Events.Subscribe()
	defer sub.Close()
	token := sessionID(r)
	expired, ok := a.Access.Authorize(token)
	if !ok {
		writeProblem(w, r, access.ErrUnauthorized)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	ctrl := http.NewResponseController(w)
	send := func(frame string) bool {
		// A stalled tab must not hold the server open during shutdown.
		ctrl.SetWriteDeadline(time.Now().Add(5 * time.Second))
		defer ctrl.SetWriteDeadline(time.Time{})
		if _, err := fmt.Fprint(w, frame); err != nil {
			return false
		}
		return ctrl.Flush() == nil
	}
	push := func() bool {
		status := a.status(r, token)
		// A password change both invalidates sessions and publishes access.
		// Either wakeup may win, but a revoked stream gets one last frame.
		final := false
		select {
		case <-expired:
			status = a.status(r, token)
			final = true
		default:
		}
		data, err := json.Marshal(status)
		if err != nil {
			panic(err)
		}
		return send("event: access\ndata: "+string(data)+"\n\n") && !final
	}
	if !push() {
		return
	}
	emit := func(topic string, value any) bool {
		select {
		case <-expired:
			push()
			return false
		default:
		}
		data, err := json.Marshal(value)
		if err != nil {
			panic(err)
		}
		return send("event: " + topic + "\ndata: " + string(data) + "\n\n")
	}
	multi := false
	pushLibraryValue := func(topic string) bool {
		services, release, err := a.Databases.Acquire(r.Context())
		if err != nil {
			return true
		}
		multi = len(services.Members) > 1
		var value any
		switch topic {
		case events.Index:
			value, err = services.indexes().Overview(r.Context())
			if err != nil {
				release()
				a.Logger.Error("Read index overview", "error", err)
				return true
			}
		case events.Connections:
			value = services.Connections.List()
		default:
			value = services.Prefs.Snapshot()
		}
		release()
		return emit(topic, value)
	}
	// Also sent while no primary is open: the page offers the others then.
	pushDatabases := func() bool {
		m, ok := a.Databases.(Storage)
		if !ok {
			return true
		}
		list, err := readDatabases(r.Context(), m)
		return err != nil || emit(events.Databases, list)
	}
	initial := func() bool {
		return pushDatabases() && pushLibraryValue(events.Settings) && pushLibraryValue(events.Connections) && emit(events.Tasks, a.Tasks.List()) &&
			(a.Models == nil || emit(events.Models, a.Models.Snapshot()) &&
				(a.Models.GPU == nil || emit(events.GPU, a.Models.GPU.Snapshot())) && pushLibraryValue(events.Index))
	}
	if !initial() {
		return
	}
	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-a.stopping:
			return
		case <-expired:
			push()
			return
		case <-heartbeat.C:
			if !send(": heartbeat\n\n") {
				return
			}
		case <-sub.Ready():
			for _, c := range sub.Drain() {
				if !multi {
					c.DatabaseID = ""
				}
				switch c.Topic {
				case events.Access:
					if !push() {
						return
					}
				case events.Settings, events.Connections:
					if !pushLibraryValue(c.Topic) {
						return
					}
				case events.Tasks:
					if !emit(c.Topic, a.Tasks.List()) {
						return
					}
				case events.Models:
					if !emit(c.Topic, a.Models.Snapshot()) {
						return
					}
				case events.GPU:
					if !emit(c.Topic, a.Models.GPU.Snapshot()) {
						return
					}
				case events.Library, events.Favorites, events.MCPKeys, events.Checklists, events.Index, events.Snapshots, events.Stats:
					affected := struct {
						DatabaseID string   `json:"databaseId,omitempty"`
						AuthorIDs  []string `json:"authorIds,omitempty"`
						PostIDs    []string `json:"postIds,omitempty"`
					}{c.DatabaseID, c.AuthorIDs, c.PostIDs}
					if c.Topic != events.Index && !emit(c.Topic, affected) {
						return
					}
					if c.Topic == events.Index || c.Topic == events.Library {
						if !pushLibraryValue(events.Index) || !emit("indexStatus", affected) {
							return
						}
					}
					if (c.Topic == events.Library || c.Topic == events.Favorites) && !emit(events.Snapshots, affected) {
						return
					}
				case events.Databases:
					// Settings, accounts and coverage follow the open libraries.
					if !initial() {
						return
					}
				case events.Reset:
					if !emit(c.Topic, struct {
						DatabaseID string `json:"databaseId,omitempty"`
					}{c.DatabaseID}) || !initial() {
						return
					}
				}
			}
		}
	}
}
