// Package endpoint owns consumers and their endpoints.
package endpoint

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/takumu-dev/kait/internal/endpoint/store"
	"github.com/takumu-dev/kait/internal/platform/id"
)

// ErrNotFound is the error for a consumer or endpoint that the tenant does not have.
var ErrNotFound = errors.New("not found")

// ErrConflict is the error for a change that would break a uniqueness rule, such
// as a second consumer with the same external ID. Its text is the reason.
var ErrConflict = errors.New("external_id is already in use")

// isForeignKeyViolation reports whether err is Postgres's foreign_key_violation.
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// isUniqueViolation reports whether err is Postgres's unique_violation.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// A ValidationError says which field of a request is wrong and why.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Reason }

// validate checks a consumer's fields.
func (c NewConsumer) validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return &ValidationError{Field: "name", Reason: "is required"}
	}
	if !utf8.ValidString(c.Name) || strings.ContainsRune(c.Name, 0) {
		return &ValidationError{Field: "name", Reason: "must be valid UTF-8 without NUL characters"}
	}
	if c.ExternalID != nil {
		return checkExternalID(*c.ExternalID)
	}
	return nil
}

// checkExternalID applies the rules for a tenant's own consumer ID: 1 to 128
// characters from [A-Za-z0-9._:-].
func checkExternalID(s string) error {
	if len(s) < 1 || len(s) > 128 {
		return &ValidationError{Field: "external_id", Reason: "must be 1 to 128 characters"}
	}
	// A path names a consumer by ID first, so an external ID must never read as
	// one, in any letter case.
	if _, err := id.Parse(id.Consumer, strings.ToLower(s)); err == nil {
		return &ValidationError{Field: "external_id", Reason: "must not have the form of a consumer ID"}
	}
	// "." and ".." are path segments that HTTP clients and servers rewrite.
	if strings.Trim(s, ".") == "" {
		return &ValidationError{Field: "external_id", Reason: "must not be only dots"}
	}
	for _, r := range s {
		if !isExternalIDChar(r) {
			return &ValidationError{Field: "external_id", Reason: "may only hold letters, digits, '.', '_', ':' and '-'"}
		}
	}
	return nil
}

func isExternalIDChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == ':' || r == '-'
}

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
	if err := c.validate(); err != nil {
		return Consumer{}, err
	}
	row, err := store.New(db).CreateConsumer(ctx, store.CreateConsumerParams{TenantID: tenant, ExternalID: c.ExternalID, Name: c.Name})
	if isUniqueViolation(err) {
		return Consumer{}, ErrConflict
	}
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
	} else if checkExternalID(ref) != nil {
		return Consumer{}, ErrNotFound // no consumer can have this external ID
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

// A Beginner is a database handle that can start a transaction, such as a pool.
type Beginner interface {
	store.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// UpdateConsumer changes the consumer that ref names and returns it. It locks the
// row while it merges the change, so changes made at the same time are all kept.
func UpdateConsumer(ctx context.Context, db Beginner, tenant uuid.UUID, ref string, ch ConsumerChange) (out Consumer, err error) {
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		out, err = updateConsumer(ctx, tx, tenant, ref, ch)
		return err
	})
	return out, err
}

func updateConsumer(ctx context.Context, db store.DBTX, tenant uuid.UUID, ref string, ch ConsumerChange) (Consumer, error) {
	found, err := ConsumerByRef(ctx, db, tenant, ref)
	if err != nil {
		return Consumer{}, err
	}
	locked, err := store.New(db).LockConsumer(ctx, store.LockConsumerParams{TenantID: tenant, ID: found.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Consumer{}, ErrNotFound
	}
	if err != nil {
		return Consumer{}, fmt.Errorf("lock consumer: %w", err)
	}
	c := Consumer(locked)
	if ch.ExternalID != nil {
		c.ExternalID = *ch.ExternalID
	}
	if ch.Name != nil {
		c.Name = *ch.Name
	}
	if err := (NewConsumer{ExternalID: c.ExternalID, Name: c.Name}).validate(); err != nil {
		return Consumer{}, err
	}
	row, err := store.New(db).UpdateConsumer(ctx, store.UpdateConsumerParams{TenantID: tenant, ID: c.ID, ExternalID: c.ExternalID, Name: c.Name})
	if errors.Is(err, pgx.ErrNoRows) {
		return Consumer{}, ErrNotFound
	}
	if isUniqueViolation(err) {
		return Consumer{}, ErrConflict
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
	// Two deletes at once both succeed; the second simply finds nothing to remove.
	if err := store.New(db).DeleteConsumer(ctx, store.DeleteConsumerParams{TenantID: tenant, ID: c.ID}); err != nil {
		return fmt.Errorf("delete consumer: %w", err)
	}
	return nil
}
