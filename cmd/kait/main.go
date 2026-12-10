// Command kait runs the Kait webhook delivery service.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/takumu-dev/kait/internal/httpapi"
	"github.com/takumu-dev/kait/internal/platform/config"
	"github.com/takumu-dev/kait/internal/platform/migrate"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		stop() // restore the default handling, so a second signal ends the process at once
	}()
	os.Exit(cli(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

const usage = `usage:
  kait                          run the service (API and worker)
  kait tenant create --name N   create a tenant and print its first API key
`

// cli runs the kait command with args (without the program name) and returns
// the exit code.
func cli(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	switch {
	case len(args) == 0:
		if err := run(ctx, getenv, stderr); err != nil {
			return 1 // run has logged the error
		}
		return 0
	case len(args) >= 2 && args[0] == "tenant" && args[1] == "create":
		return tenantCreate(ctx, args[2:], getenv, stdout, stderr)
	default:
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
}

// run starts the service and blocks until ctx ends, then shuts down. It logs a
// failure as JSON on logw before it returns it.
func run(ctx context.Context, getenv func(string) string, logw io.Writer) error {
	err := serve(ctx, getenv, logw)
	if err != nil {
		// A logger of its own, so a failure shows at any configured level, also when
		// the configuration itself is bad.
		slog.New(slog.NewJSONHandler(logw, nil)).Error("failed", "err", err)
	}
	return err
}

func serve(ctx context.Context, getenv func(string) string, logw io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}

	log := slog.New(slog.NewJSONHandler(logw, &slog.HandlerOptions{Level: cfg.LogLevel}))

	// Listen first, so a bad or taken address fails before the database changes.
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL) // connects on first use
	if err != nil {
		_ = ln.Close()
		return fmt.Errorf("open database: %w", err)
	}

	var migrated atomic.Bool

	// Serve while migrating: /healthz answers at once, and /readyz gives 503 until the
	// migrations are done.
	srv := &http.Server{
		Handler:           httpapi.NewHandler(pool, migrated.Load, log),
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelError), // net/http's own errors, as JSON
	}
	serveErr := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil // Shutdown started.
		}
		serveErr <- err
	}()
	log.Info("listening", "addr", ln.Addr().String())

	// stop shuts the server down and closes the pool, both within the shutdown timeout.
	stop := func() error {
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		shutdownErr := srv.Shutdown(shutdownCtx)
		closeWithin(shutdownCtx, pool)
		if shutdownErr != nil {
			return fmt.Errorf("shutdown: %w", shutdownErr)
		}
		return <-serveErr
	}

	version, err := migrate.Up(ctx, pool)
	if err != nil {
		if ctx.Err() == nil {
			return errors.Join(err, stop())
		}
		// A signal during start-up is a stop, not a failure.
		if err := stop(); err != nil {
			return err
		}
		log.Info("stopped", "during", "start-up")
		return nil
	}

	migrated.Store(true)
	log.Info("migrated", "version", version)

	select {
	case err := <-serveErr:
		pool.Close()
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	if err := stop(); err != nil {
		return err
	}
	log.Info("stopped")
	return nil
}

// closeWithin closes the pool, but waits for it only until ctx ends. pgx can take
// up to 15s to close a connection to a server that does not answer.
func closeWithin(ctx context.Context, pool *pgxpool.Pool) {
	closed := make(chan struct{})
	go func() {
		pool.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-ctx.Done():
	}
}
