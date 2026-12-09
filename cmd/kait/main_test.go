package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/takumu-dev/kait/internal/pgtest"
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

// start runs the service against a fresh database and waits until /healthz answers.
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
		if status(addr, "/healthz") == http.StatusOK {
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
	t.Fatal("the service did not answer /healthz within 10s")
	return "", nil, nil
}

// status returns the status code of GET path, or 0 when the request fails.
func status(addr, path string) int {
	resp, err := http.Get("http://" + addr + path) //nolint:noctx // test helper with a short-lived server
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
	d := net.Dialer{Timeout: time.Second}
	if _, err := d.DialContext(t.Context(), "tcp", addr); err == nil {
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
	conn, err := pgx.Connect(t.Context(), dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(t.Context(), "LOCK TABLE goose_db_version IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatalf("lock: %v", err)
	}

	codec := make(chan int, 1)
	go func() { codec <- status(addr, "/readyz") }()
	time.Sleep(300 * time.Millisecond) // let the request reach the lock

	stop()
	time.Sleep(300 * time.Millisecond) // let the shutdown start
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatalf("commit: %v", err)
	}

	if code := <-codec; code != http.StatusOK {
		t.Fatalf("GET /readyz during shutdown = %d, want 200", code)
	}
	if err := <-done; err != nil {
		t.Fatalf("run() error = %v, want nil", err)
	}
}

func TestRunLogsStartAndStopAsJSON(t *testing.T) {
	var logs syncBuffer
	addr, stop, done := startWith(t, pgtest.NewDatabaseURL(t), &logs)
	stop()
	if err := <-done; err != nil {
		t.Fatalf("run() error = %v", err)
	}

	var listening, stopped bool
	for line := range strings.Lines(logs.String()) {
		var entry struct {
			Msg  string `json:"msg"`
			Addr string `json:"addr"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		listening = listening || entry.Addr == addr
		stopped = stopped || entry.Msg == "stopped"
	}
	if !listening || !stopped {
		t.Fatalf("logs have addr %q: %v, have a stop line: %v; logs:\n%s", addr, listening, stopped, logs.String())
	}
}

func TestRunRejectsABadConfig(t *testing.T) {
	err := run(t.Context(), func(string) string { return "" }, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "KAIT_DATABASE_URL") {
		t.Fatalf("run() error = %v, want an error that names KAIT_DATABASE_URL", err)
	}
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
}
