// Package httpapi holds the HTTP handler of the API process.
package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/takumu-dev/kait/internal/platform/migrate"
)

// readyTimeout bounds the Postgres checks of one readiness probe.
const readyTimeout = 2 * time.Second

// NewHandler returns the root HTTP handler.
func NewHandler(pool *pgxpool.Pool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		pending, err := migrate.HasPending(ctx, pool)
		if err != nil {
			http.Error(w, "postgres unavailable", http.StatusServiceUnavailable)
			return
		}
		if pending {
			http.Error(w, "migrations pending", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("GET /v1/consumers", authenticate(pool, listConsumers(pool)))
	mux.Handle("POST /v1/consumers", authenticate(pool, createConsumer(pool)))
	mux.Handle("GET /v1/consumers/{consumer}", authenticate(pool, getConsumer(pool)))
	mux.Handle("PATCH /v1/consumers/{consumer}", authenticate(pool, updateConsumer(pool)))
	mux.Handle("DELETE /v1/consumers/{consumer}", authenticate(pool, deleteConsumer(pool)))
	return mux
}
