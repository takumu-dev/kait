package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

var secretPattern = regexp.MustCompile(`^whsec_[A-Za-z0-9+/]{32}$`) // base64 of 24 bytes

// newConsumer creates a consumer with the given external_id and returns its path.
func (a api) newConsumer(externalID string) string {
	a.t.Helper()
	code, c := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": externalID, "external_id": externalID})
	if code != http.StatusCreated {
		a.t.Fatalf("create consumer %s: %d %v", externalID, code, c)
	}
	return "/v1/consumers/" + externalID
}

func TestCreateAnEndpointWithItsSigningSecret(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	code, ep := a.do(http.MethodPost, consumer+"/endpoints", map[string]any{
		"url": "https://example.com/hooks", "description": "billing", "event_types": []string{"invoice.paid"},
	})
	if code != http.StatusCreated {
		t.Fatalf("POST endpoints = %d %v, want 201", code, ep)
	}
	id, _ := ep["id"].(string)
	secret, _ := ep["secret"].(string)
	if !strings.HasPrefix(id, "ep_") || ep["url"] != "https://example.com/hooks" || ep["state"] != "active" || !secretPattern.MatchString(secret) {
		t.Fatalf("created endpoint = %v, want an ep_ ID, the URL, state active and a whsec_ secret", ep)
	}
	if types, _ := ep["event_types"].([]any); len(types) != 1 || types[0] != "invoice.paid" {
		t.Fatalf("event_types = %v, want [invoice.paid]", ep["event_types"])
	}
}

// newEndpoint creates an endpoint under consumer and returns its path and body.
func (a api) newEndpoint(consumer string, body map[string]any) (string, map[string]any) {
	a.t.Helper()
	code, ep := a.do(http.MethodPost, consumer+"/endpoints", body)
	if code != http.StatusCreated {
		a.t.Fatalf("create endpoint: %d %v", code, ep)
	}
	return consumer + "/endpoints/" + ep["id"].(string), ep
}

func TestListAndReadEndpointsAndTheSecret(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	a.newEndpoint(consumer, map[string]any{"url": "https://a.example/hooks"})
	path, created := a.newEndpoint(consumer, map[string]any{"url": "https://b.example/hooks"})

	_, listed := a.do(http.MethodGet, consumer+"/endpoints", nil)
	if ids := listIDs(listed); len(ids) != 2 || ids[0] != created["id"] {
		t.Fatalf("GET endpoints = %v, want two, newest first", listed)
	}
	code, got := a.do(http.MethodGet, path, nil)
	if code != http.StatusOK || got["url"] != "https://b.example/hooks" || got["secret"] != nil {
		t.Fatalf("GET endpoint = %d %v, want 200 with the URL and no secret", code, got)
	}
	code, sec := a.do(http.MethodGet, path+"/secret", nil)
	if code != http.StatusOK || sec["key"] != created["secret"] {
		t.Fatalf("GET secret = %d %v, want 200 with key = the secret from create", code, sec)
	}
}

func TestEndpointsOfOtherConsumersAndTenantsAreNotFound(t *testing.T) {
	a := newTenant(t)
	path, created := a.newEndpoint(a.newConsumer("cust-1"), map[string]any{"url": "https://a.example/hooks"})
	other := a.newConsumer("cust-2") + "/endpoints/" + created["id"].(string)

	for _, c := range []struct {
		who  api
		path string
	}{
		{a, other},              // the right ID under another consumer
		{a.otherTenant(), path}, // another tenant
		{a.otherTenant(), path + "/secret"},
	} {
		if code, got := c.who.do(http.MethodGet, c.path, nil); code != http.StatusNotFound {
			t.Errorf("GET %s = %d %v, want 404", c.path, code, got)
		}
	}
}

func TestUpdateAnEndpoint(t *testing.T) {
	a := newTenant(t)
	path, created := a.newEndpoint(a.newConsumer("cust-1"), map[string]any{
		"url": "https://a.example/hooks", "description": "old", "event_types": []string{"a.b"},
	})
	code, got := a.do(http.MethodPatch, path, map[string]any{
		"url": "https://b.example/hooks", "event_types": []string{}, "state": "disabled",
	})
	if code != http.StatusOK || got["url"] != "https://b.example/hooks" || got["state"] != "disabled" || got["description"] != "old" {
		t.Fatalf("PATCH = %d %v, want the new URL, state disabled and the description kept", code, got)
	}
	if types, _ := got["event_types"].([]any); len(types) != 0 {
		t.Fatalf("event_types = %v, want []", got["event_types"])
	}
	if got["updated_at"] == created["updated_at"] {
		t.Fatalf("updated_at = %v, want it to change", got["updated_at"])
	}
	if _, got := a.do(http.MethodPatch, path, map[string]any{"description": "new"}); got["description"] != "new" {
		t.Fatalf("PATCH description = %v, want new", got["description"])
	}
	// The secret does not change.
	if _, sec := a.do(http.MethodGet, path+"/secret", nil); sec["key"] != created["secret"] {
		t.Fatalf("secret after PATCH = %v, want %v", sec["key"], created["secret"])
	}
}

func TestDeleteAnEndpoint(t *testing.T) {
	a := newTenant(t)
	path, _ := a.newEndpoint(a.newConsumer("cust-1"), map[string]any{"url": "https://a.example/hooks"})
	if code, body := a.do(http.MethodDelete, path, nil); code != http.StatusNoContent {
		t.Fatalf("DELETE = %d %v, want 204", code, body)
	}
	if code, _ := a.do(http.MethodGet, path, nil); code != http.StatusNotFound {
		t.Fatalf("GET after DELETE = %d, want 404", code)
	}
}

func TestDeletingAConsumerDeletesItsEndpoints(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	_, ep := a.newEndpoint(consumer, map[string]any{"url": "https://a.example/hooks"})
	a.do(http.MethodDelete, consumer, nil)
	// Recreate the consumer with the same external_id: the old endpoint is gone.
	a.newConsumer("cust-1")
	if code, _ := a.do(http.MethodGet, consumer+"/endpoints/"+ep["id"].(string), nil); code != http.StatusNotFound {
		t.Fatalf("old endpoint under the recreated consumer = %d, want 404", code)
	}
	var n int
	conn := pgtestConn(t, a.dbURL)
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM endpoints").Scan(&n); err != nil || n != 0 {
		t.Fatalf("endpoints left = %d, %v; want 0", n, err)
	}
}

func TestInvalidEndpointsGet422(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	for _, body := range []map[string]any{
		{"url": "example.com/hooks"}, // not absolute
		{"url": "https://example.com/hooks", "description": "a\x00b"},
		{"url": "https://example.com/hooks", "event_types": []string{strings.Repeat("a", 129)}},
		{"url": "https://example.com/hooks", "event_types": []string{"invoice paid"}},
		{"url": "https://example.com/hooks", "event_types": []string{""}},
		{"url": "https:///hooks"},
		{"url": "ftp://example.com/hooks"},
	} {
		code, got := a.do(http.MethodPost, consumer+"/endpoints", body)
		if code != http.StatusUnprocessableEntity || got["type"] != "urn:kait:problem:validation" {
			t.Errorf("POST %v = %d %v, want 422 validation", body, code, got)
		}
	}
}

func TestInvalidEndpointChangesGet422(t *testing.T) {
	a := newTenant(t)
	path, _ := a.newEndpoint(a.newConsumer("cust-1"), map[string]any{"url": "https://a.example/hooks"})
	for _, body := range []map[string]any{
		{"state": "paused"}, // not a state a tenant can set
		{"event_types": []string{"a b"}},
		{"event_types": nil},
		{"url": nil},
		{"url": "not a url"},
	} {
		code, got := a.do(http.MethodPatch, path, body)
		if code != http.StatusUnprocessableEntity || got["type"] != "urn:kait:problem:validation" {
			t.Errorf("PATCH %v = %d %v, want 422 validation", body, code, got)
		}
	}
}

func TestListEndpointsAPageAtATime(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	_, first := a.newEndpoint(consumer, map[string]any{"url": "https://a.example/hooks"})
	_, second := a.newEndpoint(consumer, map[string]any{"url": "https://b.example/hooks"})

	_, page1 := a.do(http.MethodGet, consumer+"/endpoints?limit=1", nil)
	if ids := listIDs(page1); len(ids) != 1 || ids[0] != second["id"] || page1["next"] != second["id"] {
		t.Fatalf("page 1 = %v, want [second] with next = second", page1)
	}
	_, page2 := a.do(http.MethodGet, consumer+"/endpoints?limit=1&after="+second["id"].(string), nil)
	if ids := listIDs(page2); len(ids) != 1 || ids[0] != first["id"] || page2["next"] != nil {
		t.Fatalf("page 2 = %v, want [first] with next = null", page2)
	}
	if code, _ := a.do(http.MethodGet, consumer+"/endpoints?after="+first["consumer_id"].(string), nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("after = a consumer ID: %d, want 422", code)
	}
}
