package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/takumu-dev/kait/internal/httpapi"
	"github.com/takumu-dev/kait/internal/platform/migrate"
	"github.com/takumu-dev/kait/internal/platform/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }

func always() bool { return true }

// downPool returns a pool for a Postgres server that does not answer.
func downPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), "postgres://kait:kait@127.0.0.1:1/kait?connect_timeout=1")
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func get(t *testing.T, h http.Handler, path string) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
	return rec.Code
}

func TestHealthzAnswersWhilePostgresIsDown(t *testing.T) {
	if code := get(t, httpapi.NewHandler(downPool(t), always), "/healthz"); code != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", code)
	}
}

func TestReadyzAnswersWhenTheSchemaIsCurrent(t *testing.T) {
	pool := pgtest.NewPool(t)
	if _, err := migrate.Up(t.Context(), pool); err != nil {
		t.Fatalf("Up() error = %v", err)
	}
	if code := get(t, httpapi.NewHandler(pool, always), "/readyz"); code != http.StatusOK {
		t.Fatalf("GET /readyz = %d, want 200", code)
	}
}

func TestReadyzFailsWhilePostgresIsDown(t *testing.T) {
	if code := get(t, httpapi.NewHandler(downPool(t), always), "/readyz"); code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz = %d, want 503", code)
	}
}

func TestReadyzFailsWhileMigrationsArePending(t *testing.T) {
	if code := get(t, httpapi.NewHandler(pgtest.NewPool(t), always), "/readyz"); code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz = %d, want 503", code)
	}
}

func TestReadyzWaitsForStartUpToFinish(t *testing.T) {
	pool := pgtest.NewPool(t)
	if _, err := migrate.Up(t.Context(), pool); err != nil {
		t.Fatalf("Up() error = %v", err)
	}
	notYet := func() bool { return false }
	if code := get(t, httpapi.NewHandler(pool, notYet), "/readyz"); code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz before start-up finishes = %d, want 503", code)
	}
}
