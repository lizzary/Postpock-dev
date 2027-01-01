package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"

	"postpock/internal/access"
	"postpock/internal/connect"
	"postpock/internal/events"
	"postpock/internal/exporting"
	"postpock/internal/host"
	"postpock/internal/indexing"
	"postpock/internal/ingest"
	"postpock/internal/library"
	"postpock/internal/settings"
	"postpock/internal/snapshots"
	"postpock/internal/stats"
	"postpock/internal/store"
	"postpock/internal/syncing"
	"postpock/internal/workspace"
)

// Services belong to one library generation and share a single gate lease.
type Services struct {
	ID, Path    string
	DB          *store.DB
	Bus         *events.Bus
	Members     []Services
	Selected    bool
	Keys        *access.Keys
	Library     *library.Service
	Prefs       *settings.Service
	Files       *ingest.Service
	Exports     *exporting.Service
	Connections *connect.Service
	Sync        *syncing.Service
	Index       *indexing.Service
	Snapshots   *snapshots.Service
	Stats       *stats.Service
}

type Databases interface {
	Acquire(context.Context) (Services, func(), error)
	Switch(context.Context, string) error
	Status() (path string, generation uint64, problem error)
}

// DatabaseReason tells the browser why a library cannot be opened.
func DatabaseReason(err error) string {
	var owner *workspace.Owner
	var same *library.SameAuthors
	switch {
	case err == nil:
		return ""
	case errors.As(err, &owner):
		return "locked"
	case errors.As(err, &same):
		return "sameAuthors"
	case errors.Is(err, workspace.ErrCopy):
		return "copy"
	case errors.Is(err, workspace.ErrMounted):
		return "mounted"
	case errors.Is(err, workspace.ErrClosed):
		return "closed"
	case errors.Is(err, workspace.ErrNested):
		return "nested"
	case errors.Is(err, workspace.ErrOccupied):
		return "occupied"
	case errors.Is(err, host.ErrNetwork):
		return "network"
	case errors.Is(err, host.ErrPath):
		return "invalidPath"
	case errors.Is(err, store.ErrDatabaseVersion):
		return "databaseVersion"
	case errors.Is(err, store.ErrInvalidDatabase):
		return "invalidDatabase"
	case errors.Is(err, os.ErrPermission):
		return "access"
	default:
		return "unavailable"
	}
}

func (a *API) changeDatabase(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := query(r); err != nil {
		return nil, err
	}
	var in struct {
		Path        string   `json:"path"`
		Attachments []string `json:"attachments"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	if in.Path == "" {
		return nil, invalid("path")
	}
	var err error
	if in.Attachments == nil {
		err = a.Databases.Switch(r.Context(), in.Path)
	} else if manager, ok := a.Databases.(Storage); ok {
		err = manager.Configure(r.Context(), DatabaseChange{Path: in.Path, Attachments: in.Attachments})
	} else {
		return nil, workspace.ErrUnavailable
	}
	if err != nil {
		return nil, storageProblem(w, err)
	}
	return a.info(w, r)
}

func storageProblem(w http.ResponseWriter, err error) error {
	if errors.Is(err, workspace.ErrSwitching) || errors.Is(err, workspace.ErrBusy) {
		return err
	}
	if errors.Is(err, library.ErrNotFound) || errors.Is(err, store.ErrDatabaseVersion) {
		return err
	}
	reason := DatabaseReason(err)
	data := map[string]any{"reason": reason}
	p := &problem{status: 400, Code: "invalid", Message: "Cannot use this database directory.", Fields: []string{"path"}, Data: data}
	var same *library.SameAuthors
	if errors.As(err, &same) {
		data["same"] = same
	}
	switch reason {
	case "locked", "invalidDatabase", "occupied", "mounted", "copy", "sameAuthors":
		p.status, p.Code = 409, "conflict"
	case "access", "unavailable":
		w.(*response).cause = err
		p.status, p.Code = 503, "databaseUnavailable"
	}
	return p
}

func query(r *http.Request, allowed ...string) (url.Values, error) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, invalid("query")
	}
	for k, v := range values {
		if !slices.Contains(allowed, k) {
			return nil, invalid("query")
		}
		if len(v) != 1 && k != "ext" || v[0] == "" {
			return nil, invalid(k)
		}
	}
	return values, nil
}

func number(q url.Values, key string) (int, error) {
	if !q.Has(key) {
		return 0, nil
	}
	n, err := strconv.Atoi(q.Get(key))
	if err != nil || n < 1 {
		return 0, invalid(key)
	}
	return n, nil
}

func places(_ http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := query(r); err != nil {
		return nil, err
	}
	return host.ListPlaces()
}

func (a *API) folders(_ http.ResponseWriter, r *http.Request) (any, error) {
	q, err := query(r, "path", "ext", "models")
	if err != nil {
		return nil, err
	}
	count, err := flag(q, "models")
	if err != nil {
		return nil, err
	}
	list, err := host.ListFolders(q.Get("path"), q["ext"])
	if err != nil {
		return nil, folderError(err)
	}
	if count {
		list.Models = a.Models.Installed(list.Path)
		for i := range list.Folders {
			list.Folders[i].Models = a.Models.Installed(list.Folders[i].Path)
		}
	}
	return list, nil
}

func createFolder(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := query(r); err != nil {
		return nil, err
	}
	var in struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	if in.Parent == "" {
		return nil, invalid("parent")
	}
	if in.Name == "" {
		return nil, invalid("name")
	}
	entry, err := host.CreateFolder(in.Parent, in.Name)
	return entry, folderError(err)
}

func folderError(err error) error {
	reason := map[string]any{"reason": DatabaseReason(err)}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, os.ErrNotExist):
		return &problem{status: 404, Code: "notFound", Message: "Folder not found.", Data: reason}
	case errors.Is(err, os.ErrExist):
		return &problem{status: 409, Code: "conflict", Message: "Folder already exists."}
	case errors.Is(err, os.ErrPermission):
		return &problem{status: 403, Code: "forbidden", Message: "Folder access denied.", Data: reason}
	default:
		return &problem{status: 400, Code: "invalid", Message: "Invalid local folder or file extension.", Fields: []string{"path"}, Data: reason}
	}
}
