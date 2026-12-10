package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/takumu-dev/kait/internal/platform/config"
	"github.com/takumu-dev/kait/internal/platform/id"
	"github.com/takumu-dev/kait/internal/platform/migrate"
	"github.com/takumu-dev/kait/internal/tenancy"
)

// tenantCreate runs `kait tenant create --name N`: it migrates the database,
// creates the tenant and prints its ID and first API key.
func tenantCreate(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	log := slog.New(slog.NewJSONHandler(stderr, nil))
	fs := flag.NewFlagSet("kait tenant create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "the tenant's name (required)")
	if err := fs.Parse(args); err != nil || *name == "" || fs.NArg() > 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}

	cfg, err := config.Load(getenv)
	if err != nil {
		log.Error("failed", "err", err)
		return 1
	}
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("failed", "err", fmt.Errorf("open database: %w", err))
		return 1
	}
	defer pool.Close()
	if _, err := migrate.Up(ctx, pool); err != nil {
		log.Error("failed", "err", err)
		return 1
	}
	tenant, key, err := tenancy.Create(ctx, pool, *name)
	if err != nil {
		log.Error("failed", "err", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "tenant: %s\nkey:    %s\n\nStore the key now. Kait does not show it again.\n", id.Format(id.Tenant, tenant), key)
	return 0
}
