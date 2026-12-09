// Package migrate applies the embedded SQL migrations.
package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/takumu-dev/kait/migrations"
)

// Up applies every pending migration.
func Up(ctx context.Context, pool *pgxpool.Pool) error {
	return up(ctx, pool, migrations.FS)
}

func up(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) (err error) {
	p, db, err := provider(pool, fsys)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

// HasPending reports whether the database is behind the newest migration.
func HasPending(ctx context.Context, pool *pgxpool.Pool) (_ bool, err error) {
	p, db, err := provider(pool, migrations.FS)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	pending, err := p.HasPending(ctx)
	if err != nil {
		return false, fmt.Errorf("check pending migrations: %w", err)
	}
	return pending, nil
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
