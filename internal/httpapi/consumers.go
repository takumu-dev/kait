package httpapi

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/takumu-dev/kait/internal/endpoint"
	"github.com/takumu-dev/kait/internal/platform/id"
)

type consumerJSON struct {
	ID         string    `json:"id"`
	ExternalID *string   `json:"external_id"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"created_at"`
}

func toConsumerJSON(c endpoint.Consumer) consumerJSON {
	return consumerJSON{ID: id.Format(id.Consumer, c.ID), ExternalID: c.ExternalID, Name: c.Name, CreatedAt: c.CreatedAt}
}

// list is the body of every list response.
type list[T any] struct {
	Data []T     `json:"data"`
	Next *string `json:"next"`
}

func listConsumers(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		consumers, _, err := endpoint.ListConsumers(r.Context(), pool, tenantOf(r), endpoint.Page{Limit: 50})
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, "unavailable", "")
			return
		}
		out := list[consumerJSON]{Data: make([]consumerJSON, len(consumers))}
		for i, c := range consumers {
			out.Data[i] = toConsumerJSON(c)
		}
		writeJSON(w, http.StatusOK, out)
	}
}
