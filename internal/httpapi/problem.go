package httpapi

import (
	"encoding/json"
	"errors"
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

// decode reads the JSON request body into v. On a bad body it answers with a
// problem and returns false.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeProblem(w, http.StatusBadRequest, "bad-request", "the body is not valid JSON for this request: "+err.Error())
		return false
	}
	return true
}

// writeError answers with the problem that matches a domain error.
func writeError(w http.ResponseWriter, err error) {
	var verr *endpoint.ValidationError
	switch {
	case errors.As(err, &verr):
		writeProblem(w, http.StatusUnprocessableEntity, "validation", verr.Error())
	case errors.Is(err, endpoint.ErrConflict):
		writeProblem(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, endpoint.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "not-found", "")
	default:
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", "")
	}
}
