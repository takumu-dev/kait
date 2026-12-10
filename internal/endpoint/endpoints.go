package endpoint

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/takumu-dev/kait/internal/endpoint/store"
	"github.com/takumu-dev/kait/internal/platform/id"
)

// State is an endpoint's state. Only active endpoints get new deliveries.
type State string

// The endpoint states.
const (
	Active   State = "active"
	Disabled State = "disabled"
)

// An Endpoint is an HTTPS URL that a consumer registers. It has a signing secret,
// an event type filter and a state.
type Endpoint struct {
	ID          uuid.UUID
	ConsumerID  uuid.UUID
	URL         string
	Description string
	EventTypes  []string // empty matches every event type
	State       State
	Secret      string // whsec_ + base64 of 24 random bytes
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// NewEndpoint holds what a tenant gives to create an endpoint.
type NewEndpoint struct {
	URL         string
	Description string
	EventTypes  []string
}

// CreateEndpoint adds an endpoint, with a new signing secret, to the consumer
// that consumerRef names.
func CreateEndpoint(ctx context.Context, db store.DBTX, tenant uuid.UUID, consumerRef string, e NewEndpoint) (Endpoint, error) {
	c, err := ConsumerByRef(ctx, db, tenant, consumerRef)
	if err != nil {
		return Endpoint{}, err
	}
	if err := (Endpoint{URL: e.URL, Description: e.Description, EventTypes: e.EventTypes, State: Active}).validate(); err != nil {
		return Endpoint{}, err
	}
	row, err := store.New(db).CreateEndpoint(ctx, store.CreateEndpointParams{
		ConsumerID:  c.ID,
		Url:         e.URL,
		Description: e.Description,
		EventTypes:  nonNil(e.EventTypes),
		Secret:      newSecret(),
	})
	if err != nil {
		return Endpoint{}, fmt.Errorf("create endpoint: %w", err)
	}
	return fromRow(row), nil
}

// ListEndpoints returns one page of the endpoints of the consumer that consumerRef
// names, and whether more follow.
func ListEndpoints(ctx context.Context, db store.DBTX, tenant uuid.UUID, consumerRef string, p Page) ([]Endpoint, bool, error) {
	c, err := ConsumerByRef(ctx, db, tenant, consumerRef)
	if err != nil {
		return nil, false, err
	}
	rows, err := store.New(db).ListEndpoints(ctx, store.ListEndpointsParams{
		ConsumerID: c.ID,
		After:      p.After,
		RowLimit:   int32(p.Limit + 1), //nolint:gosec // Limit is at most 100
	})
	if err != nil {
		return nil, false, fmt.Errorf("list endpoints: %w", err)
	}
	more := len(rows) > p.Limit
	rows = rows[:min(len(rows), p.Limit)]
	out := make([]Endpoint, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, more, nil
}

// EndpointByRef returns the endpoint that endpointRef (an ep_ ID) names, under the
// consumer that consumerRef names.
func EndpointByRef(ctx context.Context, db store.DBTX, tenant uuid.UUID, consumerRef, endpointRef string) (Endpoint, error) {
	c, err := ConsumerByRef(ctx, db, tenant, consumerRef)
	if err != nil {
		return Endpoint{}, err
	}
	u, _ := id.Parse(id.Endpoint, endpointRef) // a bad ID parses to the zero UUID, which matches no endpoint
	row, err := store.New(db).EndpointByID(ctx, store.EndpointByIDParams{ConsumerID: c.ID, ID: u})
	if errors.Is(err, pgx.ErrNoRows) {
		return Endpoint{}, ErrNotFound
	}
	if err != nil {
		return Endpoint{}, fmt.Errorf("find endpoint: %w", err)
	}
	return fromRow(row), nil
}

// EndpointChange holds the fields to change on an endpoint. A nil field keeps its
// value.
type EndpointChange struct {
	URL         *string
	Description *string
	EventTypes  *[]string
	State       *State
}

// UpdateEndpoint changes the endpoint that endpointRef names and returns it. The
// signing secret never changes here.
func UpdateEndpoint(ctx context.Context, db store.DBTX, tenant uuid.UUID, consumerRef, endpointRef string, ch EndpointChange) (Endpoint, error) {
	e, err := EndpointByRef(ctx, db, tenant, consumerRef, endpointRef)
	if err != nil {
		return Endpoint{}, err
	}
	if ch.URL != nil {
		e.URL = *ch.URL
	}
	if ch.Description != nil {
		e.Description = *ch.Description
	}
	if ch.EventTypes != nil {
		e.EventTypes = nonNil(*ch.EventTypes)
	}
	if ch.State != nil {
		e.State = *ch.State
	}
	if err := e.validate(); err != nil {
		return Endpoint{}, err
	}
	row, err := store.New(db).UpdateEndpoint(ctx, store.UpdateEndpointParams{
		ConsumerID: e.ConsumerID, ID: e.ID, Url: e.URL, Description: e.Description,
		EventTypes: e.EventTypes, State: string(e.State),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Endpoint{}, ErrNotFound
	}
	if err != nil {
		return Endpoint{}, fmt.Errorf("update endpoint: %w", err)
	}
	return fromRow(row), nil
}

// DeleteEndpoint deletes the endpoint that endpointRef names. Its past deliveries
// stay.
func DeleteEndpoint(ctx context.Context, db store.DBTX, tenant uuid.UUID, consumerRef, endpointRef string) error {
	e, err := EndpointByRef(ctx, db, tenant, consumerRef, endpointRef)
	if err != nil {
		return err
	}
	if err := store.New(db).DeleteEndpoint(ctx, store.DeleteEndpointParams{ConsumerID: e.ConsumerID, ID: e.ID}); err != nil {
		return fmt.Errorf("delete endpoint: %w", err)
	}
	return nil
}

// validate checks the fields that a tenant sets on an endpoint.
func (e Endpoint) validate() error {
	u, err := url.Parse(e.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return &ValidationError{Field: "url", Reason: "must be an absolute http:// or https:// URL with a host"}
	}
	if e.State != Active && e.State != Disabled {
		return &ValidationError{Field: "state", Reason: "must be active or disabled"}
	}
	if !utf8.ValidString(e.Description) || strings.ContainsRune(e.Description, 0) {
		return &ValidationError{Field: "description", Reason: "must be valid UTF-8 without NUL characters"}
	}
	for _, name := range e.EventTypes {
		if !isEventTypeName(name) {
			return &ValidationError{Field: "event_types", Reason: "each name must be 1 to 128 characters from [A-Za-z0-9._-]"}
		}
	}
	return nil
}

func isEventTypeName(s string) bool {
	if len(s) < 1 || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !isEventTypeChar(r) {
			return false
		}
	}
	return true
}

func isEventTypeChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-'
}

// newSecret returns a Standard Webhooks signing secret: whsec_ and the base64 of
// 24 random bytes.
func newSecret() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // crypto/rand.Read never fails
	return "whsec_" + base64.StdEncoding.EncodeToString(b)
}

func fromRow(r store.Endpoint) Endpoint {
	return Endpoint{
		ID: r.ID, ConsumerID: r.ConsumerID, URL: r.Url, Description: r.Description,
		EventTypes: r.EventTypes, State: State(r.State), Secret: r.Secret,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
