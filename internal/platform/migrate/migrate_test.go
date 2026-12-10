package migrate_test

import (
	"os"
	"testing"

	"github.com/takumu-dev/kait/internal/platform/migrate"
	"github.com/takumu-dev/kait/internal/platform/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }

func TestUpBringsAnEmptyDatabaseToTheLatestVersion(t *testing.T) {
	pool := pgtest.NewPool(t)

	pending, err := migrate.HasPending(t.Context(), pool)
	if err != nil {
		t.Fatalf("HasPending() before Up: %v", err)
	}
	if !pending {
		t.Fatal("HasPending() before Up = false, want true")
	}

	if _, err := migrate.Up(t.Context(), pool); err != nil {
		t.Fatalf("Up() error = %v", err)
	}
	pending, err = migrate.HasPending(t.Context(), pool)
	if err != nil {
		t.Fatalf("HasPending() after Up: %v", err)
	}
	if pending {
		t.Fatal("HasPending() after Up = true, want false")
	}
}

func TestUpTwiceChangesNothing(t *testing.T) {
	pool := pgtest.NewPool(t)
	if _, err := migrate.Up(t.Context(), pool); err != nil {
		t.Fatalf("first Up() error = %v", err)
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO tenants (name) VALUES ('acme')"); err != nil {
		t.Fatalf("insert tenant: %v", err)
	}

	if _, err := migrate.Up(t.Context(), pool); err != nil {
		t.Fatalf("second Up() error = %v", err)
	}

	var n int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM tenants").Scan(&n); err != nil {
		t.Fatalf("count tenants: %v", err)
	}
	if n != 1 {
		t.Fatalf("tenants after second Up = %d, want 1", n)
	}
}

func TestHasPendingWritesNothing(t *testing.T) {
	pool := pgtest.NewPool(t)

	if pending, err := migrate.HasPending(t.Context(), pool); err != nil || !pending {
		t.Fatalf("HasPending() on an empty database = %v, %v; want true, nil", pending, err)
	}

	var table *string
	if err := pool.QueryRow(t.Context(), "SELECT to_regclass('goose_db_version')::text").Scan(&table); err != nil {
		t.Fatalf("look for the version table: %v", err)
	}
	if table != nil {
		t.Fatalf("HasPending() created %s; a readiness check must not write", *table)
	}
}

func TestHasPendingLooksInTheSchemaThatMigrationsUse(t *testing.T) {
	url := pgtest.NewDatabaseURL(t)
	pool := pgtest.NewPoolFor(t, url)
	if _, err := migrate.Up(t.Context(), pool); err != nil {
		t.Fatalf("Up() into public: %v", err)
	}
	if _, err := pool.Exec(t.Context(), "CREATE SCHEMA app2"); err != nil {
		t.Fatalf("create schema: %v", err)
	}

	// With app2 first on the search path, migrations go to app2, which has none yet.
	app2 := pgtest.NewPoolFor(t, url+"&search_path=app2,public")
	pending, err := migrate.HasPending(t.Context(), app2)
	if err != nil || !pending {
		t.Fatalf("HasPending() with search_path=app2,public = %v, %v; want true, nil", pending, err)
	}
}

func TestHasPendingWhenNoSchemaOnTheSearchPathExists(t *testing.T) {
	pool := pgtest.NewPoolFor(t, pgtest.NewDatabaseURL(t)+"&search_path=nosuch")
	pending, err := migrate.HasPending(t.Context(), pool)
	if err != nil || !pending {
		t.Fatalf("HasPending() with search_path=nosuch = %v, %v; want true, nil", pending, err)
	}
}
