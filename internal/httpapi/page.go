package httpapi

import (
	"net/http"
	"strconv"

	"github.com/takumu-dev/kait/internal/endpoint"
	"github.com/takumu-dev/kait/internal/platform/id"
)

// Lists show 50 items unless ?limit= asks for 1 to 100.
const (
	defaultLimit = 50
	maxLimit     = 100
)

// readPage reads ?limit= and ?after= for a list of IDs of kind k. On a bad value it
// answers with a problem and returns false.
func readPage(w http.ResponseWriter, r *http.Request, k id.Kind) (endpoint.Page, bool) {
	p := endpoint.Page{Limit: defaultLimit}
	q := r.URL.Query()
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxLimit {
			writeProblem(w, http.StatusUnprocessableEntity, "validation", "limit must be a number from 1 to 100")
			return p, false
		}
		p.Limit = n
	}
	if s := q.Get("after"); s != "" {
		u, err := id.Parse(k, s)
		if err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "validation", "after must be an ID from this list")
			return p, false
		}
		p.After = &u
	}
	return p, true
}

// writeList answers with one page of items. When more follow, next is the last
// item's ID, to pass as ?after= for the next page.
func writeList[T any](w http.ResponseWriter, items []T, more bool, idOf func(T) string) {
	out := list[T]{Data: items}
	if more && len(items) > 0 {
		next := idOf(items[len(items)-1])
		out.Next = &next
	}
	writeJSON(w, http.StatusOK, out)
}
