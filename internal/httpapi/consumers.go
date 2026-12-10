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

type consumerInput struct {
	ExternalID *string `json:"external_id"`
	Name       string  `json:"name"`
}

func createConsumer(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in consumerInput
		if !decode(w, r, &in) {
			return
		}
		c, err := endpoint.CreateConsumer(r.Context(), pool, tenantOf(r), endpoint.NewConsumer(in))
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, "unavailable", "")
			return
		}
		writeJSON(w, http.StatusCreated, toConsumerJSON(c))
	}
}

func getConsumer(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := endpoint.ConsumerByRef(r.Context(), pool, tenantOf(r), r.PathValue("consumer"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toConsumerJSON(c))
	}
}

type consumerPatch struct {
	ExternalID optional[string] `json:"external_id"`
	Name       optional[string] `json:"name"`
}

func updateConsumer(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in consumerPatch
		if !decode(w, r, &in) {
			return
		}
		ch := endpoint.ConsumerChange{ExternalID: in.ExternalID.ptr()}
		if in.Name.set {
			if in.Name.value == nil {
				writeProblem(w, http.StatusUnprocessableEntity, "validation", "name cannot be null")
				return
			}
			ch.Name = in.Name.value
		}
		c, err := endpoint.UpdateConsumer(r.Context(), pool, tenantOf(r), r.PathValue("consumer"), ch)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toConsumerJSON(c))
	}
}

func deleteConsumer(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := endpoint.DeleteConsumer(r.Context(), pool, tenantOf(r), r.PathValue("consumer")); err != nil {
			writeError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
