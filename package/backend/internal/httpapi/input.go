package httpapi

import (
	"bytes"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"postpock/internal/access"
	"postpock/internal/connect"
	"postpock/internal/exporting"
	"postpock/internal/host"
	"postpock/internal/indexing"
	"postpock/internal/ingest"
	"postpock/internal/library"
	"postpock/internal/models"
	"postpock/internal/settings"
	"postpock/internal/snapshots"
	"postpock/internal/store"
	"postpock/internal/syncing"
	"postpock/internal/workspace"
)

const maxBody = 8 << 20

type problem struct {
	status  int
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Fields  []string `json:"fields,omitempty"`
	Data    any      `json:"data,omitempty"`
}

func (p *problem) Error() string { return p.Message }

var (
	tooLarge = &problem{status: 413, Code: "tooLarge", Message: "Request body exceeds 8 MiB."}
	notFound = &problem{status: 404, Code: "notFound", Message: "Resource not found."}
)

func invalid(field string) *problem {
	return &problem{status: 400, Code: "invalid", Message: "Invalid request field.", Fields: []string{field}}
}

func writeProblem(w http.ResponseWriter, r *http.Request, err error) {
	var p *problem
	var limit *access.RateLimitError
	var field library.InvalidField
	var setting settings.InvalidField
	var issues exporting.Problems
	var busy models.Busy
	switch {
	case errors.As(err, &p):
	case errors.As(err, &limit):
		w.Header().Set("Retry-After", strconv.Itoa(limit.RetryAfter))
		p = &problem{status: 429, Code: "rateLimited", Message: "Too many attempts.", Data: map[string]int{"retryAfter": limit.RetryAfter}}
	case errors.Is(err, access.ErrUnauthorized):
		p = &problem{status: 401, Code: "unauthorized", Message: "A valid session or password is required."}
	case errors.Is(err, access.ErrPasswordLength):
		p = &problem{status: 400, Code: "invalid", Message: "Password must contain 4 to 128 characters.", Fields: []string{"password"}}
	case errors.Is(err, store.ErrDatabaseVersion):
		p = &problem{status: 422, Code: "databaseVersion", Message: err.Error(), Data: map[string]any{"reason": "databaseVersion", "version": store.VersionOf(err)}}
	// Reading a snapshot unpacks it first. Without room for that it is not damaged.
	case host.DiskFull(err), store.DiskFull(err):
		p = &problem{status: 507, Code: "diskFull", Message: "Not enough free disk space."}
	case snapshots.ErrorCode(err) != "":
		p = &problem{status: 422, Code: snapshots.ErrorCode(err), Message: err.Error(), Data: snapshots.Details(err)}
	case errors.As(err, &field):
		p = invalid(string(field))
	case errors.As(err, &setting):
		p = invalid(string(setting))
	case errors.As(err, &issues):
		p = invalid("template")
		p.Data = map[string]any{"problems": issues}
	case errors.Is(err, connect.ErrInvalidIDs):
		p = invalid("ids")
	case errors.Is(err, connect.ErrNotConnected):
		p = &problem{status: 409, Code: "notConnected", Message: "Connect this platform first."}
	case errors.Is(err, connect.ErrExpired):
		p = &problem{status: 409, Code: "connectionExpired", Message: "Sign in to this platform again."}
	case errors.Is(err, models.ErrDirectory):
		errors.As(folderError(err), &p)
	case errors.As(err, &busy):
		p = &problem{status: 409, Code: "conflict", Message: "The model files cannot be changed right now.", Data: map[string]any{"reason": busy}}
	case errors.Is(err, models.ErrGone):
		p = &problem{status: 409, Code: "modelMissing", Message: "The selected model is unavailable."}
	case errors.Is(err, models.ErrMemory):
		p = &problem{status: 503, Code: "modelMemory", Message: "Not enough available memory to load the model."}
	case errors.Is(err, models.ErrGPU):
		p = &problem{status: 409, Code: "gpuUnavailable", Message: "GPU acceleration requires a verified runtime and available devices."}
	case errors.Is(err, models.ErrRuntime):
		p = &problem{status: 503, Code: "modelRuntime", Message: "The CPU inference runtime is unavailable."}
	case errors.Is(err, library.ErrNotFound), errors.Is(err, connect.ErrPlatform), errors.Is(err, models.ErrUnknown):
		p = notFound
	case errors.Is(err, store.ErrAuthorGrant):
		w.(*response).cause = err
		p = &problem{status: 503, Code: "mcpGrantFailed", Message: "The author was saved. Update the MCP key grants after the primary database is available."}
	case errors.Is(err, library.ErrTooLarge):
		p = &problem{status: 413, Code: "tooLarge", Message: "Post body exceeds 2 MiB.", Fields: []string{"body"}}
	case errors.Is(err, workspace.ErrSwitching):
		p = &problem{status: 503, Code: "switching", Message: "Switching database directories."}
	case errors.Is(err, workspace.ErrOffline):
		p = &problem{status: 503, Code: "libraryOffline", Message: "The selected library is not open."}
	case errors.Is(err, workspace.ErrUnavailable):
		p = &problem{status: 503, Code: "databaseUnavailable", Message: "Select a usable database directory."}
	case errors.Is(err, workspace.ErrBusy):
		p = &problem{status: 503, Code: "busy", Message: "Library is busy."}
	case errors.Is(err, snapshots.ErrLast):
		p = &problem{status: 409, Code: "last", Message: "Confirm deletion of the entire snapshot repository."}
	case errors.Is(err, access.ErrConflict), errors.Is(err, library.ErrConflict), errors.Is(err, connect.ErrConflict), errors.Is(err, models.ErrBusy):
		p = &problem{status: 409, Code: "conflict", Message: "Operation is not available in the current state."}
	default:
		w.(*response).cause = err
		p = &problem{status: 500, Code: "internal", Message: "Internal server error."}
		if r.URL.Path == "/api/snapshots" || strings.HasPrefix(r.URL.Path, "/api/snapshots/") {
			p.Message = err.Error()
		}
	}
	w.(*response).code = p.Code
	writeJSON(w, r, p.status, p)
}

type endpoint func(http.ResponseWriter, *http.Request) (any, error)

func (a *API) endpoint(f endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := f(w, r)
		if err != nil {
			writeProblem(w, r, err)
			return
		}
		status := http.StatusOK
		switch result.(type) {
		case ingest.Accepted, ingest.ImportAccepted, exporting.Accepted, connect.Accepted, syncing.Accepted, models.Accepted, indexing.Accepted, snapshots.Accepted:
			status = http.StatusAccepted
		}
		writeJSON(w, r, status, result)
	}
}

func input(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			return nil, tooLarge
		}
		return nil, invalid("body")
	}
	if !utf8.Valid(data) || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return nil, invalid("body")
	}
	return data, nil
}

// json/v2 matches exact names, checks duplicate keys and validates nested
// blocks using the same rules as the top-level request.
func decode(w http.ResponseWriter, r *http.Request, value any) error {
	data, err := input(w, r)
	if err != nil {
		return err
	}
	if err = jsonv2.Unmarshal(data, value, jsonv2.RejectUnknownMembers(true)); err != nil {
		return invalid("body")
	}
	return nil
}

// The access endpoints accept flat JSON objects. Match the exact field names
// and reject duplicate or null values, especially for password removal.
func object(w http.ResponseWriter, r *http.Request, fields map[string]any) error {
	data, err := input(w, r)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if open, err := d.Token(); err != nil || open != json.Delim('{') {
		return invalid("body")
	}
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return invalid("body")
		}
		name, ok := token.(string)
		dest := fields[name]
		if !ok || dest == nil {
			return invalid("body")
		}
		delete(fields, name)
		var raw json.RawMessage
		if d.Decode(&raw) != nil || string(raw) == "null" || json.Unmarshal(raw, dest) != nil {
			return invalid(name)
		}
	}
	if end, err := d.Token(); err != nil || end != json.Delim('}') {
		return invalid("body")
	}
	if _, err := d.Token(); err != io.EOF {
		return invalid("body")
	}
	return nil
}
