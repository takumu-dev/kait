// Package httpapi holds the HTTP handler of the API process.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/takumu-dev/kait/internal/platform/migrate"
)

// readyTimeout bounds the Postgres checks of one readiness probe.
const readyTimeout = 2 * time.Second

// NewHandler returns the root HTTP handler.
// started reports whether start-up migrations have finished; /v1 routes answer
// 503 until it does. log receives the requests that fail on Kait's side.
func NewHandler(pool *pgxpool.Pool, started func() bool, log *slog.Logger) http.Handler {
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
	paths := map[string][]string{} // path -> allowed methods
	for _, rt := range routes(pool) {
		mux.Handle(rt.pattern, gate(started, authenticate(pool, rt.handler)))
		method, path, _ := strings.Cut(rt.pattern, " ")
		paths[path] = append(paths[path], method)
	}
	// A pattern with a method wins over the same path without one, so these catch
	// only the methods that the path does not serve.
	for path, methods := range paths {
		allow := strings.Join(methods, ", ")
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Allow", allow)
			writeProblem(w, http.StatusMethodNotAllowed, "method-not-allowed", "this path allows "+allow)
		})
	}
	mux.HandleFunc("/v1/", func(w http.ResponseWriter, _ *http.Request) {
		writeProblem(w, http.StatusNotFound, "not-found", "no such route")
	})
	return withLogger(log, mux)
}

type logKey struct{}

// withLogger puts log in each request's context for writeError.
func withLogger(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), logKey{}, log)))
	})
}

func logOf(r *http.Request) *slog.Logger {
	return r.Context().Value(logKey{}).(*slog.Logger)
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
