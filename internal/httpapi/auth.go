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
		// The scheme name is case-insensitive (RFC 9110); any other scheme, or none,
		// fails as an unknown key.
		scheme, key, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		key = strings.TrimLeft(key, " ") // one or more spaces may follow the scheme
		if !strings.EqualFold(scheme, "Bearer") {
			key = ""
		}
		tenant, err := tenancy.Authenticate(r.Context(), pool, key)
		if errors.Is(err, tenancy.ErrUnknownKey) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeProblem(w, http.StatusUnauthorized, "unauthorized", "send a valid API key as Authorization: Bearer <key>")
			return
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tenantKey{}, tenant)))
	})
}

// tenantOf returns the tenant that authenticate put in the request's context.
func tenantOf(r *http.Request) uuid.UUID {
	return r.Context().Value(tenantKey{}).(uuid.UUID)
}
