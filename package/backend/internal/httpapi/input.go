package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	"postpock/internal/access"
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

func invalid(field string) error {
	return &problem{status: 400, Code: "invalid", Message: "Invalid request field.", Fields: []string{field}}
}

func writeProblem(w http.ResponseWriter, r *http.Request, err error) {
	var p *problem
	var limit *access.RateLimitError
	switch {
	case errors.As(err, &p):
	case errors.As(err, &limit):
		w.Header().Set("Retry-After", strconv.Itoa(limit.RetryAfter))
		p = &problem{status: 429, Code: "rateLimited", Message: "Too many attempts.", Data: map[string]int{"retryAfter": limit.RetryAfter}}
	case errors.Is(err, access.ErrUnauthorized):
		p = &problem{status: 401, Code: "unauthorized", Message: "A valid session or password is required."}
	case errors.Is(err, access.ErrPasswordLength):
		p = &problem{status: 400, Code: "invalid", Message: "Password must contain 4 to 128 characters.", Fields: []string{"password"}}
	case errors.Is(err, access.ErrConflict):
		p = &problem{status: 409, Code: "conflict", Message: "Operation is not available in the current state."}
	default:
		w.(*response).cause = err
		p = &problem{status: 500, Code: "internal", Message: "Internal server error."}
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
		writeJSON(w, r, 200, result)
	}
}

// The access endpoints accept flat JSON objects. Match the exact field names
// and reject duplicate or null values, especially for password removal.
func object(w http.ResponseWriter, r *http.Request, fields map[string]any) error {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			return tooLarge
		}
		return invalid("body")
	}
	if !utf8.Valid(data) {
		return invalid("body")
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
