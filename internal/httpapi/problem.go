package httpapi

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"

	"github.com/takumu-dev/kait/internal/endpoint"
)

// problem is an RFC 9457 problem details body. Type is a stable URN that clients
// can match on.
type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// writeProblem answers with a problem details body. name is the last part of the
// problem's type URN, such as "unauthorized".
func writeProblem(w http.ResponseWriter, status int, name, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem{
		Type:   "urn:kait:problem:" + name,
		Title:  http.StatusText(status),
		Status: status,
		Detail: detail,
	})
}

// writeJSON answers with v as JSON.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// maxBody is the largest request body Kait reads.
const maxBody = 256 << 10

// decode reads the JSON request body into v: exactly one JSON value, with member
// names matched exactly, no duplicate or unknown members, and valid UTF-8. On a bad
// body it answers with a problem and returns false.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeProblem(w, http.StatusRequestEntityTooLarge, "payload-too-large", "the body is larger than 256 KiB")
		return false
	}
	// json/v2 reads null into a struct as its zero value, so check for an object first.
	if err != nil || jsontext.Value(body).Kind() != '{' || jsonv2.Unmarshal(body, v, jsonv2.RejectUnknownMembers(true)) != nil {
		writeProblem(w, http.StatusBadRequest, "bad-request", "the body is not one valid JSON object with the documented members")
		return false
	}
	return true
}

// writeError answers with the problem that matches a domain error. Any other error
// is a fault of Kait or Postgres: it is logged and answered with 503.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *endpoint.ValidationError
	switch {
	case errors.As(err, &verr):
		writeProblem(w, http.StatusUnprocessableEntity, "validation", verr.Error())
	case errors.Is(err, endpoint.ErrConflict):
		writeProblem(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, endpoint.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "not-found", "")
	default:
		logOf(r).Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", "")
	}
}
