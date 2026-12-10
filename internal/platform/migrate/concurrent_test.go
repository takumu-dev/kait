package migrate

import (
	"sync"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/takumu-dev/kait/internal/platform/pgtest"
)

func TestUpIsSafeWhenInstancesStartTogether(t *testing.T) {
	first := fstest.MapFS{
		"00001_a.sql": {Data: []byte("-- +goose Up\nCREATE TABLE a (id int);\n")},
	}
	second := fstest.MapFS{
		"00001_a.sql": first["00001_a.sql"],
		// The sleep keeps the migration running long enough for the instances to overlap.
		"00002_b.sql": {Data: []byte("-- +goose Up\nSELECT pg_sleep(0.3);\nCREATE TABLE b (id int);\n")},
	}
	pool := pgtest.NewPool(t)
	if _, err := up(t.Context(), pool, first); err != nil {
		t.Fatalf("up() to version 1: %v", err)
	}

	// Each instance has its own pool, as separate processes do.
	const instances = 10
	errs := make([]error, instances)
	var wg sync.WaitGroup
	url := pool.Config().ConnString()
	for i := range instances {
		wg.Go(func() {
			p, err := pgxpool.New(t.Context(), url)
			if err != nil {
				errs[i] = err
				return
			}
			defer p.Close()
			_, errs[i] = up(t.Context(), p, second)
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("instance %d: up() error = %v", i, err)
		}
	}
}
