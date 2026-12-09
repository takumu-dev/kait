// Package pgtest gives tests a real Postgres server, started once for each test binary
// with testcontainers, and a fresh database for each test.
package pgtest

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

const image = "postgres:19"

var (
	serverURL string
	dbCount   atomic.Int64
)

// Main starts the server, runs the tests and stops the server. Call it from TestMain.
func Main(m *testing.M) int {
	ctx := context.Background()
	c, err := postgres.Run(ctx, image,
		postgres.WithDatabase("postgres"),
		postgres.WithUsername("kait"),
		postgres.WithPassword("kait"),
		postgres.BasicWaitStrategies(),
	)
	defer func() {
		if err := testcontainers.TerminateContainer(c); err != nil {
			log.Printf("pgtest: stop container: %v", err)
		}
	}()
	if err != nil {
		log.Printf("pgtest: start container: %v", err)
		return 1
	}
	serverURL, err = c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		log.Printf("pgtest: connection string: %v", err)
		return 1
	}
	return m.Run()
}

// NewDatabaseURL creates an empty database and returns its URL.
func NewDatabaseURL(t testing.TB) string {
	t.Helper()
	ctx := t.Context()
	name := fmt.Sprintf("test_%d", dbCount.Add(1))
	conn, err := pgx.Connect(ctx, serverURL)
	if err != nil {
		t.Fatalf("pgtest: connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("pgtest: create database: %v", err)
	}
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatalf("pgtest: parse url: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}

// NewPool creates an empty database and returns a pool for it. The pool closes when the test ends.
func NewPool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	return NewPoolFor(t, NewDatabaseURL(t))
}

// NewPoolFor returns a pool for url. The pool closes when the test ends.
func NewPoolFor(t testing.TB, url string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatalf("pgtest: new pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}
