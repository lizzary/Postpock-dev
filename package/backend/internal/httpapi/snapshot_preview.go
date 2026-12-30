package httpapi

import (
	"bytes"
	"errors"
	"net/http"
	"time"

	"postpock/internal/media"
)

func (a *API) snapshotPreview(w http.ResponseWriter, r *http.Request) {
	data, mime, err := a.readSnapshotPreview(r)
	if err != nil {
		if errors.Is(err, media.ErrNoPreview) {
			err = notFound
		}
		writeProblem(w, r, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

func (a *API) readSnapshotPreview(r *http.Request) ([]byte, string, error) {
	q, err := query(r, "databaseId")
	if err != nil {
		return nil, "", err
	}
	free, err := a.Tasks.Compute(r.Context())
	if err != nil {
		return nil, "", err
	}
	defer free()
	services, release, err := a.Databases.Acquire(r.Context())
	if err != nil {
		return nil, "", err
	}
	defer release()
	if id := q.Get("databaseId"); id != "" {
		services, err = services.ByID(id)
	} else if len(services.All()) > 1 {
		services, err = services.Owner(r.Context(), "snapshot", r.PathValue("id"))
	}
	if err != nil {
		return nil, "", err
	}
	return services.Snapshots.Preview(r.Context(), r.PathValue("id"), r.PathValue("fileId"))
}
