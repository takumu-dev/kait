package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3/lock"

	"github.com/takumu-dev/kait/internal/platform/migrate"
	"github.com/takumu-dev/kait/internal/platform/pgtest"
	"github.com/takumu-dev/kait/migrations"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }

// freeAddr returns a local address with a port that no process uses now.
func freeAddr(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return addr
}

// start runs the service against a fresh database and waits until /readyz gives 200.
// It returns the address, a function that stops the service, and the result of run.
func start(t *testing.T) (addr string, stop context.CancelFunc, done <-chan error) {
	t.Helper()
	return startWith(t, pgtest.NewDatabaseURL(t), io.Discard)
}

// startWith is start with a given database URL.
func startWith(t *testing.T, dbURL string, logw io.Writer) (addr string, stop context.CancelFunc, done <-chan error) {
	t.Helper()
	addr = freeAddr(t)
	vars := map[string]string{
		"KAIT_DATABASE_URL": dbURL,
		"KAIT_HTTP_ADDR":    addr,
	}
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- run(ctx, func(k string) string { return vars[k] }, logw) }()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if status(addr, "/readyz") == http.StatusOK {
			return addr, cancel, errc
		}
		select {
		case err := <-errc:
			cancel()
			t.Fatalf("run() returned before the service answered: %v", err)
		case <-time.After(50 * time.Millisecond):
		}
	}
	cancel()
	t.Fatal("the service was not ready within 10s")
	return "", nil, nil
}

// status returns the status code of GET path, or 0 when the request fails.
func status(addr, path string) int {
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + addr + path) //nolint:noctx // test helper with a short-lived server
	if err != nil {
		return 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestRunStopsWhenTheContextEnds(t *testing.T) {
	addr, stop, done := start(t)

	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() error = %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run() did not return within 10s after the context ended")
	}
	if accepts(t, addr) {
		t.Fatal("the service still takes connections after run() returned")
	}
}

func TestRunMigratesTheDatabaseAtStart(t *testing.T) {
	addr, stop, _ := start(t)
	defer stop()
	if code := status(addr, "/readyz"); code != http.StatusOK {
		t.Fatalf("GET /readyz = %d, want 200", code)
	}
}

func TestRunFinishesARequestInProgressBeforeItStops(t *testing.T) {
	dbURL := pgtest.NewDatabaseURL(t)
	addr, stop, done := startWith(t, dbURL, io.Discard)

	// Hold a lock that the readiness check must wait for, so GET /readyz is still
	// in progress when the shutdown starts.
	release := holdVersionTableLock(t, dbURL)
	readyCode := make(chan int, 1)
	go func() { readyCode <- status(addr, "/readyz") }()
	waitFor(t, "GET /readyz to wait on the lock", func() bool { return lockWaiters(t, dbURL) > 0 })

	stop()
	waitFor(t, "the service to refuse new connections", func() bool { return !accepts(t, addr) })
	release()

	if code := <-readyCode; code != http.StatusOK {
		t.Fatalf("GET /readyz during shutdown = %d, want 200", code)
	}
	if err := <-done; err != nil {
		t.Fatalf("run() error = %v, want nil", err)
	}
}

// holdVersionTableLock locks the migration version table until the returned
// function runs or the test ends.
func holdVersionTableLock(t *testing.T, dbURL string) (release func()) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(t.Context(), "LOCK TABLE goose_db_version IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatalf("lock: %v", err)
	}
	return func() {
		if err := tx.Commit(context.Background()); err != nil {
			t.Errorf("release lock: %v", err)
		}
	}
}

// lockWaiters counts the sessions of the database that wait on a lock.
func lockWaiters(t *testing.T, dbURL string) int {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	var n int
	err = conn.QueryRow(t.Context(),
		"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&n)
	if err != nil {
		t.Fatalf("count lock waiters: %v", err)
	}
	return n
}

// accepts reports whether a TCP connection to addr succeeds.
func accepts(t *testing.T, addr string) bool {
	t.Helper()
	d := net.Dialer{Timeout: time.Second}
	conn, err := d.DialContext(t.Context(), "tcp", addr)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// waitFor polls cond until it is true, and fails the test after 10s.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestRunLogsStartAndStopAsJSON(t *testing.T) {
	var logs syncBuffer
	addr, stop, done := startWith(t, pgtest.NewDatabaseURL(t), &logs)
	stop()
	if err := <-done; err != nil {
		t.Fatalf("run() error = %v", err)
	}

	got := logs.String()
	for _, want := range []struct {
		what  string
		match func(logEntry) bool
	}{
		{"the address", func(e logEntry) bool { return e.Msg == "listening" && e.Addr == addr }},
		{"the migrated schema version", func(e logEntry) bool { return e.Msg == "migrated" && e.Version == newestMigration(t) }},
		{"the stop", func(e logEntry) bool { return e.Msg == "stopped" }},
	} {
		if !hasLogLine(t, got, want.match) {
			t.Errorf("logs do not show %s:\n%s", want.what, got)
		}
	}
}

func TestRunRejectsABadConfig(t *testing.T) {
	var logs syncBuffer
	err := run(t.Context(), func(string) string { return "" }, &logs)
	if err == nil || !strings.Contains(err.Error(), "KAIT_DATABASE_URL") {
		t.Fatalf("run() error = %v, want an error that names KAIT_DATABASE_URL", err)
	}
	if !hasLogLine(t, logs.String(), func(e logEntry) bool {
		return e.Level == "ERROR" && strings.Contains(e.Err, "KAIT_DATABASE_URL")
	}) {
		t.Fatalf("logs have no JSON error line that names KAIT_DATABASE_URL:\n%s", logs.String())
	}
}

// logEntry holds the fields of one JSON log line that the tests read.
type logEntry struct {
	Level   string `json:"level"`
	Msg     string `json:"msg"`
	Err     string `json:"err"`
	Addr    string `json:"addr"`
	Version int64  `json:"version"`
}

// hasLogLine reports whether some line of logs matches. It fails the test on a
// line that is not JSON.
func hasLogLine(t *testing.T, logs string, match func(logEntry) bool) bool {
	t.Helper()
	found := false
	for line := range strings.Lines(logs) {
		var e logEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		found = found || match(e)
	}
	return found
}

// syncBuffer is a bytes.Buffer that is safe for one writer and one reader.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestRunFailsWhenTheAddressIsTaken(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	vars := map[string]string{
		"KAIT_DATABASE_URL": pgtest.NewDatabaseURL(t),
		"KAIT_HTTP_ADDR":    ln.Addr().String(),
	}

	err = run(t.Context(), func(k string) string { return vars[k] }, io.Discard)
	if err == nil || !strings.Contains(err.Error(), ln.Addr().String()) {
		t.Fatalf("run() error = %v, want an error that names %s", err, ln.Addr())
	}

	// The database must be left as it was.
	pool, err := pgxpool.New(t.Context(), vars["KAIT_DATABASE_URL"])
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	defer pool.Close()
	if pending, err := migrate.HasPending(t.Context(), pool); err != nil || !pending {
		t.Fatalf("HasPending() = %v, %v; want true: run() must not migrate when it cannot listen", pending, err)
	}
}

func TestRunFailsWhenTheDatabaseIsMissing(t *testing.T) {
	u, err := url.Parse(pgtest.NewDatabaseURL(t))
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	u.Path = "/no_such_database"
	vars := map[string]string{"KAIT_DATABASE_URL": u.String(), "KAIT_HTTP_ADDR": freeAddr(t)}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	err = run(ctx, func(k string) string { return vars[k] }, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "no_such_database") {
		t.Fatalf("run() error = %v, want an error that names the missing database", err)
	}
	if accepts(t, vars["KAIT_HTTP_ADDR"]) {
		t.Fatal("the service still takes connections after run() failed")
	}
}

func TestRunReportsAShutdownThatRunsOutOfTime(t *testing.T) {
	dbURL := pgtest.NewDatabaseURL(t)
	addr := freeAddr(t)
	vars := map[string]string{
		"KAIT_DATABASE_URL":     dbURL,
		"KAIT_HTTP_ADDR":        addr,
		"KAIT_SHUTDOWN_TIMEOUT": "100ms",
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, func(k string) string { return vars[k] }, io.Discard) }()
	waitFor(t, "the service to be ready", func() bool { return status(addr, "/readyz") == http.StatusOK })

	release := holdVersionTableLock(t, dbURL)
	go status(addr, "/readyz")
	waitFor(t, "GET /readyz to wait on the lock", func() bool { return lockWaiters(t, dbURL) > 0 })

	stop()
	err := <-done
	release()
	if err == nil || !strings.Contains(err.Error(), "shutdown") {
		t.Fatalf("run() error = %v, want a shutdown error", err)
	}
}

func TestRunStopsCleanlyWhenStoppedDuringStartUp(t *testing.T) {
	dbURL := pgtest.NewDatabaseURL(t)
	// Hold the migration lock, as another instance with a long migration would.
	conn, err := pgx.Connect(t.Context(), dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(t.Context(), "SELECT pg_advisory_lock($1)", lock.DefaultLockID); err != nil {
		t.Fatalf("take migration lock: %v", err)
	}

	addr := freeAddr(t)
	vars := map[string]string{"KAIT_DATABASE_URL": dbURL, "KAIT_HTTP_ADDR": addr}
	var logs syncBuffer
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, func(k string) string { return vars[k] }, &logs) }()
	waitFor(t, "run() to open its port", func() bool { return accepts(t, addr) })

	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() error = %v, want nil for a stop during start-up", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run() did not return within 10s after the context ended")
	}
	if !strings.Contains(logs.String(), `"msg":"stopped"`) {
		t.Fatalf("logs have no stop line:\n%s", logs.String())
	}
	if accepts(t, addr) {
		t.Fatal("the service still takes connections after run() returned")
	}
}

func TestRunStopsWithinTheTimeoutWhenPostgresHangs(t *testing.T) {
	u, err := url.Parse(pgtest.NewDatabaseURL(t))
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	proxyAddr, freeze := freezableProxy(t, u.Host)
	u.Host = proxyAddr
	addr := freeAddr(t)
	vars := map[string]string{
		"KAIT_DATABASE_URL":     u.String(),
		"KAIT_HTTP_ADDR":        addr,
		"KAIT_SHUTDOWN_TIMEOUT": "1s",
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, func(k string) string { return vars[k] }, io.Discard) }()
	waitFor(t, "the service to answer /readyz", func() bool { return status(addr, "/readyz") == http.StatusOK })

	freeze()
	if code := status(addr, "/readyz"); code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz with Postgres hung = %d, want 503", code)
	}

	start := time.Now()
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() error = %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run() did not return within 10s")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("run() took %v to stop with a 1s shutdown timeout", took.Round(100*time.Millisecond))
	}
}

// holdMigrationLock takes the advisory lock that migrations wait for, as another
// instance with a long migration would, until the test ends.
func holdMigrationLock(t *testing.T, dbURL string) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	if _, err := conn.Exec(t.Context(), "SELECT pg_advisory_lock($1)", lock.DefaultLockID); err != nil {
		t.Fatalf("take migration lock: %v", err)
	}
}

func TestRunAnswersHealthChecksWhileItMigrates(t *testing.T) {
	dbURL := pgtest.NewDatabaseURL(t)
	holdMigrationLock(t, dbURL)
	addr := freeAddr(t)
	vars := map[string]string{"KAIT_DATABASE_URL": dbURL, "KAIT_HTTP_ADDR": addr}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() { _ = run(ctx, func(k string) string { return vars[k] }, io.Discard) }()
	waitFor(t, "run() to open its port", func() bool { return accepts(t, addr) })

	if code := status(addr, "/healthz"); code != http.StatusOK {
		t.Fatalf("GET /healthz while migrating = %d, want 200", code)
	}
	if code := status(addr, "/readyz"); code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz while migrating = %d, want 503", code)
	}
}

func TestRunStopsWithinTheTimeoutWhenPostgresHangsDuringStartUp(t *testing.T) {
	dbURL := pgtest.NewDatabaseURL(t)
	holdMigrationLock(t, dbURL)
	u, err := url.Parse(dbURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	proxyAddr, freeze := freezableProxy(t, u.Host)
	u.Host = proxyAddr
	addr := freeAddr(t)
	vars := map[string]string{
		"KAIT_DATABASE_URL":     u.String(),
		"KAIT_HTTP_ADDR":        addr,
		"KAIT_SHUTDOWN_TIMEOUT": "1s",
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, func(k string) string { return vars[k] }, io.Discard) }()
	waitFor(t, "run() to open its port", func() bool { return accepts(t, addr) })
	time.Sleep(1500 * time.Millisecond) // let the lock wait start on the proxied connection

	freeze()
	time.Sleep(1500 * time.Millisecond) // let the next lock attempt hang on the frozen connection
	start := time.Now()
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() error = %v, want nil for a stop during start-up", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("run() did not return within 20s")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("run() took %v to stop with a 1s shutdown timeout", took.Round(100*time.Millisecond))
	}
}

// newestMigration returns the highest version among the embedded migration files,
// read from their names (00002_create_x.sql is version 2).
func newestMigration(t *testing.T) int64 {
	t.Helper()
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("list migrations: %v %v", names, err)
	}
	var newest int64
	for _, n := range names {
		v, err := strconv.ParseInt(n[:strings.IndexByte(n, '_')], 10, 64)
		if err != nil {
			t.Fatalf("migration %s: %v", n, err)
		}
		newest = max(newest, v)
	}
	return newest
}
