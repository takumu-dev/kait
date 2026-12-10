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
// started reports whether start-up migrations have finished; /v1 routes answer
// 503 until it does.
func NewHandler(pool *pgxpool.Pool, started func() bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		// Ready means the API answers: the gate below opens a moment after the
		// migrations commit.
		if !started() {
			http.Error(w, "migrations pending", http.StatusServiceUnavailable)
			return
		}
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
	for _, rt := range routes(pool) {
		mux.Handle(rt.pattern, gate(started, authenticate(pool, rt.handler)))
	}
	return mux
}

// A route is one /v1 API route: a ServeMux pattern and its handler.
type route struct {
	pattern string
	handler http.Handler
}

// routes returns every /v1 route. api/openapi.json must describe the same set.
func routes(pool *pgxpool.Pool) []route {
	return []route{
		{"GET /v1/consumers", listConsumers(pool)},
		{"POST /v1/consumers", createConsumer(pool)},
		{"GET /v1/consumers/{consumer}", getConsumer(pool)},
		{"PATCH /v1/consumers/{consumer}", updateConsumer(pool)},
		{"DELETE /v1/consumers/{consumer}", deleteConsumer(pool)},
	}
}

// gate answers 503 until started reports true, so no request meets a table that
// start-up migrations have not made yet.
func gate(started func() bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !started() {
			writeProblem(w, http.StatusServiceUnavailable, "starting", "Kait is applying migrations; try again soon")
			return
		}
		next.ServeHTTP(w, r)
	})
}
