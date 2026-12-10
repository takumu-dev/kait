package endpoint

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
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
	if isForeignKeyViolation(err) {
		return Endpoint{}, ErrNotFound // the consumer was deleted since the lookup
	}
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

// UpdateEndpoint changes the endpoint that endpointRef names and returns it. It
// locks the row while it merges the change, so changes made at the same time are
// all kept. The signing secret never changes here.
func UpdateEndpoint(ctx context.Context, db Beginner, tenant uuid.UUID, consumerRef, endpointRef string, ch EndpointChange) (out Endpoint, err error) {
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		out, err = updateEndpoint(ctx, tx, tenant, consumerRef, endpointRef, ch)
		return err
	})
	return out, err
}

func updateEndpoint(ctx context.Context, db store.DBTX, tenant uuid.UUID, consumerRef, endpointRef string, ch EndpointChange) (Endpoint, error) {
	found, err := EndpointByRef(ctx, db, tenant, consumerRef, endpointRef)
	if err != nil {
		return Endpoint{}, err
	}
	locked, err := store.New(db).LockEndpoint(ctx, store.LockEndpointParams{ConsumerID: found.ConsumerID, ID: found.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Endpoint{}, ErrNotFound
	}
	if err != nil {
		return Endpoint{}, fmt.Errorf("lock endpoint: %w", err)
	}
	e := fromRow(locked)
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
	if err := checkURL(e.URL); err != nil {
		return err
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

// maxURLLen is the longest endpoint URL Kait stores.
const maxURLLen = 2048

// checkURL accepts an absolute http:// or https:// URL with a host: at most 2048
// characters of printable ASCII without spaces or the characters that RFC 3986
// never allows, every % followed by two hex digits, brackets only around an IPv6
// host, at most one #, and a port from 1 to 65535 when it names one. An
// international host must be written in its xn-- form.
func checkURL(s string) error {
	bad := func(reason string) error { return &ValidationError{Field: "url", Reason: reason} }
	switch {
	case len(s) > maxURLLen:
		return bad("must be at most 2048 characters")
	case strings.ContainsFunc(s, isNotURLChar):
		return bad("may only hold printable ASCII, without spaces or \"<>\\^`{|}")
	case !validEscapes(s):
		return bad("may only use % before two hex digits")
	case strings.Count(s, "#") > 1:
		return bad("may hold at most one #")
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return bad("must be an absolute http:// or https:// URL with a host")
	}
	// Everything after the authority: the path, the query and the fragment.
	afterScheme := strings.TrimPrefix(s, u.Scheme+"://")
	rest := afterScheme[len(afterScheme):]
	if i := strings.IndexAny(afterScheme, "/?#"); i >= 0 {
		rest = afterScheme[i:]
	}
	if strings.ContainsAny(rest, "[]") {
		return bad("may only use brackets around an IPv6 host")
	}
	if _, err := netip.ParseAddr(u.Hostname()); err != nil && !isDNSName(u.Hostname()) {
		return bad("must name its host in ASCII; write an international host in its xn-- form")
	}
	if strings.HasSuffix(u.Host, ":") || strings.HasPrefix(u.Port(), "0") {
		return bad("the port must be from 1 to 65535")
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return bad("the port must be from 1 to 65535")
		}
	}
	return nil
}

// validEscapes reports whether every % in s starts a two-hex-digit escape.
func validEscapes(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		if i+2 >= len(s) || !isHex(s[i+1]) || !isHex(s[i+2]) {
			return false
		}
	}
	return true
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// isDNSName reports whether s holds only ASCII letters, digits, '-' and '.'.
func isDNSName(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '.'
	})
}

// isNotURLChar reports a rune that may not appear in an endpoint URL: anything
// outside printable ASCII, a space, and the characters "<>\^`{|}.
func isNotURLChar(r rune) bool {
	return r <= ' ' || r > '~' || strings.ContainsRune("\"<>\\^`{|}", r)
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
