package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/takumu-dev/kait/internal/tenancy"
)

type tenantKey struct{}

// authenticate lets a request through only with a valid API key, and puts the
// key's tenant in the request's context.
func authenticate(pool *pgxpool.Pool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A missing or other kind of Authorization header fails as an unknown key.
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		tenant, err := tenancy.Authenticate(r.Context(), pool, key)
		if errors.Is(err, tenancy.ErrUnknownKey) {
			writeProblem(w, http.StatusUnauthorized, "unauthorized", "send a valid API key as Authorization: Bearer <key>")
			return
		}
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, "unavailable", "")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tenantKey{}, tenant)))
	})
}

// tenantOf returns the tenant that authenticate put in the request's context.
func tenantOf(r *http.Request) uuid.UUID {
	return r.Context().Value(tenantKey{}).(uuid.UUID)
}
