package httpapi

import (
	"encoding/json"
	"net/http"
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
