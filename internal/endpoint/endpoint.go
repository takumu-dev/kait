// Package endpoint owns consumers and their endpoints.
package endpoint

import (
	"context"
	"fmt"
	"time"

	"uuid"

	"github.com/takumu-dev/kait/internal/endpoint/store"
)

// A Consumer is one customer of a tenant. It receives webhooks.
type Consumer struct {
	ID         uuid.UUID
	ExternalID *string
	Name       string
	CreatedAt  time.Time
}

// Page selects part of a list, newest first: at most Limit items, older than After
// when After is set.
type Page struct {
	Limit int
	After *uuid.UUID
}

// ListConsumers returns one page of the tenant's consumers and whether more follow.
func ListConsumers(ctx context.Context, db store.DBTX, tenant uuid.UUID, p Page) ([]Consumer, bool, error) {
	rows, err := store.New(db).ListConsumers(ctx, store.ListConsumersParams{
		TenantID: tenant,
		After:    p.After,
		RowLimit: int32(p.Limit + 1), //nolint:gosec // Limit is at most 100
	})
	if err != nil {
		return nil, false, fmt.Errorf("list consumers: %w", err)
	}
	more := len(rows) > p.Limit
	rows = rows[:min(len(rows), p.Limit)]
	out := make([]Consumer, len(rows))
	for i, r := range rows {
		out[i] = Consumer(r)
	}
	return out, more, nil
}
