// Package endpoint owns consumers and their endpoints.
package endpoint

import (
	"context"
	"errors"
	"fmt"
	"time"

	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/takumu-dev/kait/internal/endpoint/store"
	"github.com/takumu-dev/kait/internal/platform/id"
)

// ErrNotFound is the error for a consumer or endpoint that the tenant does not have.
var ErrNotFound = errors.New("not found")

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

// NewConsumer holds what a tenant gives to create a consumer.
type NewConsumer struct {
	ExternalID *string
	Name       string
}

// CreateConsumer creates a consumer for the tenant.
func CreateConsumer(ctx context.Context, db store.DBTX, tenant uuid.UUID, c NewConsumer) (Consumer, error) {
	row, err := store.New(db).CreateConsumer(ctx, store.CreateConsumerParams{TenantID: tenant, ExternalID: c.ExternalID, Name: c.Name})
	if err != nil {
		return Consumer{}, fmt.Errorf("create consumer: %w", err)
	}
	return Consumer(row), nil
}

// ConsumerByRef returns the tenant's consumer that ref names: a con_ ID, or else the
// tenant's own external_id.
func ConsumerByRef(ctx context.Context, db store.DBTX, tenant uuid.UUID, ref string) (Consumer, error) {
	q := store.New(db)
	var row store.ConsumerByIDRow
	var err error
	if u, perr := id.Parse(id.Consumer, ref); perr == nil {
		row, err = q.ConsumerByID(ctx, store.ConsumerByIDParams{TenantID: tenant, ID: u})
	} else {
		var r store.ConsumerByExternalIDRow
		r, err = q.ConsumerByExternalID(ctx, store.ConsumerByExternalIDParams{TenantID: tenant, ExternalID: &ref})
		row = store.ConsumerByIDRow(r)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Consumer{}, ErrNotFound
	}
	if err != nil {
		return Consumer{}, fmt.Errorf("find consumer: %w", err)
	}
	return Consumer(row), nil
}

// ConsumerChange holds the fields to change on a consumer. A nil field keeps its
// value. ExternalID set to a nil inner pointer clears the external ID.
type ConsumerChange struct {
	ExternalID **string
	Name       *string
}

// UpdateConsumer changes the consumer that ref names and returns it.
func UpdateConsumer(ctx context.Context, db store.DBTX, tenant uuid.UUID, ref string, ch ConsumerChange) (Consumer, error) {
	c, err := ConsumerByRef(ctx, db, tenant, ref)
	if err != nil {
		return Consumer{}, err
	}
	if ch.ExternalID != nil {
		c.ExternalID = *ch.ExternalID
	}
	if ch.Name != nil {
		c.Name = *ch.Name
	}
	row, err := store.New(db).UpdateConsumer(ctx, store.UpdateConsumerParams{TenantID: tenant, ID: c.ID, ExternalID: c.ExternalID, Name: c.Name})
	if errors.Is(err, pgx.ErrNoRows) {
		return Consumer{}, ErrNotFound
	}
	if err != nil {
		return Consumer{}, fmt.Errorf("update consumer: %w", err)
	}
	return Consumer(row), nil
}

// DeleteConsumer deletes the consumer that ref names, with everything under it.
func DeleteConsumer(ctx context.Context, db store.DBTX, tenant uuid.UUID, ref string) error {
	c, err := ConsumerByRef(ctx, db, tenant, ref)
	if err != nil {
		return err
	}
	n, err := store.New(db).DeleteConsumer(ctx, store.DeleteConsumerParams{TenantID: tenant, ID: c.ID})
	if err != nil {
		return fmt.Errorf("delete consumer: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
