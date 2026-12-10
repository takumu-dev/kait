package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestCreateAConsumerAndFindItInTheList(t *testing.T) {
	a := newTenant(t)
	code, created := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "Ann's shop", "external_id": "cust-1"})
	if code != http.StatusCreated {
		t.Fatalf("POST /v1/consumers = %d %v, want 201", code, created)
	}
	conID, _ := created["id"].(string)
	if !strings.HasPrefix(conID, "con_") || created["name"] != "Ann's shop" || created["external_id"] != "cust-1" {
		t.Fatalf("created consumer = %v, want a con_ ID, the name and the external_id", created)
	}

	_, listed := a.do(http.MethodGet, "/v1/consumers", nil)
	data, _ := listed["data"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["id"] != conID {
		t.Fatalf("GET /v1/consumers = %v, want the one created consumer", listed)
	}
}

func TestReadAConsumerByIDOrExternalID(t *testing.T) {
	a := newTenant(t)
	_, created := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "Ann", "external_id": "cust-1"})
	conID := created["id"].(string)

	for _, ref := range []string{conID, "cust-1"} {
		code, got := a.do(http.MethodGet, "/v1/consumers/"+ref, nil)
		if code != http.StatusOK || got["id"] != conID {
			t.Errorf("GET /v1/consumers/%s = %d %v, want 200 with id %s", ref, code, got, conID)
		}
	}
}

func TestAnotherTenantsConsumerIsNotFound(t *testing.T) {
	a := newTenant(t)
	_, created := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "Ann", "external_id": "cust-1"})
	b := a.otherTenant()

	for _, ref := range []string{created["id"].(string), "cust-1"} {
		code, got := b.do(http.MethodGet, "/v1/consumers/"+ref, nil)
		if code != http.StatusNotFound || got["type"] != "urn:kait:problem:not-found" {
			t.Errorf("other tenant GET /v1/consumers/%s = %d %v, want 404 not-found", ref, code, got)
		}
	}
	if _, listed := b.do(http.MethodGet, "/v1/consumers", nil); len(listed["data"].([]any)) != 0 {
		t.Errorf("other tenant's list = %v, want it empty", listed)
	}
}

func TestUpdateAConsumer(t *testing.T) {
	a := newTenant(t)
	_, created := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "Ann", "external_id": "cust-1"})
	conID := created["id"].(string)

	code, got := a.do(http.MethodPatch, "/v1/consumers/cust-1", map[string]any{"name": "Ann Ltd", "external_id": "cust-9"})
	if code != http.StatusOK || got["name"] != "Ann Ltd" || got["external_id"] != "cust-9" || got["id"] != conID {
		t.Fatalf("PATCH = %d %v, want 200 with the new name and external_id", code, got)
	}
	if code, _ := a.do(http.MethodGet, "/v1/consumers/cust-9", nil); code != http.StatusOK {
		t.Fatalf("GET by the new external_id = %d, want 200", code)
	}
	// A field that the body leaves out keeps its value; null clears external_id.
	code, got = a.do(http.MethodPatch, "/v1/consumers/"+conID, map[string]any{"external_id": nil})
	if code != http.StatusOK || got["name"] != "Ann Ltd" || got["external_id"] != nil {
		t.Fatalf("PATCH external_id null = %d %v, want 200, the name kept and external_id null", code, got)
	}
}

func TestDeleteAConsumer(t *testing.T) {
	a := newTenant(t)
	_, created := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "Ann"})
	path := "/v1/consumers/" + created["id"].(string)

	if code, body := a.do(http.MethodDelete, path, nil); code != http.StatusNoContent {
		t.Fatalf("DELETE = %d %v, want 204", code, body)
	}
	if code, _ := a.do(http.MethodGet, path, nil); code != http.StatusNotFound {
		t.Fatalf("GET after DELETE = %d, want 404", code)
	}
	if code, _ := a.do(http.MethodDelete, path, nil); code != http.StatusNotFound {
		t.Fatalf("second DELETE = %d, want 404", code)
	}
}
