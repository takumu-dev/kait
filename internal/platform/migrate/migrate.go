// Package migrate applies the embedded SQL migrations.
package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/takumu-dev/kait/migrations"
)

// Up applies every pending migration and returns the schema version it leaves.
func Up(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	return up(ctx, pool, migrations.FS)
}

func up(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) (_ int64, err error) {
	p, db, err := provider(pool, fsys)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if _, err := p.Up(ctx); err != nil {
		return 0, fmt.Errorf("apply migrations: %w", err)
	}
	version, err := p.GetDBVersion(ctx)
	if err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}

// HasPending reports whether the database is behind the newest migration. It only
// reads: goose's own check creates the version table when it is missing, and a
// readiness probe must not race the instance that migrates.
func HasPending(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	newest, err := newestVersion(pool)
	if err != nil {
		return false, err
	}
	// goose keeps its table in current_schema(). Name it in full: an unqualified name
	// can find another schema's table on the search path, and pgx caches the plan.
	var schema, table *string
	err = pool.QueryRow(ctx,
		// With no schema on the search path, current_schema() is NULL, and migrations cannot run yet.
		"SELECT current_schema(), CASE WHEN current_schema() IS NOT NULL THEN to_regclass(format('%I.goose_db_version', current_schema()))::text END").
		Scan(&schema, &table)
	if err != nil {
		return false, fmt.Errorf("check pending migrations: %w", err)
	}
	if table == nil {
		return true, nil
	}
	var current int64
	versions := pgx.Identifier{*schema, "goose_db_version"}.Sanitize()
	err = pool.QueryRow(ctx, "SELECT coalesce(max(version_id), 0) FROM "+versions).Scan(&current)
	if err != nil {
		return false, fmt.Errorf("check pending migrations: %w", err)
	}
	return current < newest, nil
}

// newestVersion returns the highest version among the embedded migrations. goose
// needs a database handle to build a provider, but listing the sources runs no query.
func newestVersion(pool *pgxpool.Pool) (_ int64, err error) {
	db := stdlib.OpenDBFromPool(pool)
	defer func() { err = errors.Join(err, db.Close()) }()
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		return 0, fmt.Errorf("load migrations: %w", err)
	}
	var newest int64
	for _, s := range p.ListSources() {
		newest = max(newest, s.Version)
	}
	return newest, nil
}

// provider builds a goose provider that holds a Postgres advisory lock while it
// migrates, so instances that start together apply each migration once.
func provider(pool *pgxpool.Pool, fsys fs.FS) (*goose.Provider, *sql.DB, error) {
	// Wait for the lock in 1 s steps, for at most 5 minutes.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return nil, nil, fmt.Errorf("create migration lock: %w", err)
	}
	db := stdlib.OpenDBFromPool(pool)
	p, err := goose.NewProvider(goose.DialectPostgres, db, fsys, goose.WithSessionLocker(locker))
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("load migrations: %w", err), db.Close())
	}
	return p, db, nil
}
