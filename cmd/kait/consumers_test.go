package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/takumu-dev/kait/internal/platform/pgtest"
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

func TestInvalidConsumersGet422(t *testing.T) {
	a := newTenant(t)
	for _, body := range []map[string]any{
		{"name": ""},
		{"name": "   "},
		{"name": "Ann", "external_id": "CON_01JE7JWYHVFH6RWQV0E619795N"},
		{"name": "Ann", "external_id": "con_01je7jwyhvfh6rwqv0e619795n"},
		{"name": "Ann", "external_id": ""},
		{"name": "Ann", "external_id": "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"},
		{"name": "Ann", "external_id": "a/b"},
	} {
		code, got := a.do(http.MethodPost, "/v1/consumers", body)
		if code != http.StatusUnprocessableEntity || got["type"] != "urn:kait:problem:validation" {
			t.Errorf("POST %v = %d %v, want 422 validation", body, code, got)
		}
	}
}

func TestInvalidConsumerChangesGet422(t *testing.T) {
	a := newTenant(t)
	_, created := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "Ann"})
	path := "/v1/consumers/" + created["id"].(string)
	for _, body := range []map[string]any{
		{"external_id": "a/b"},
		{"name": nil},
		{"name": ""},
	} {
		code, got := a.do(http.MethodPatch, path, body)
		if code != http.StatusUnprocessableEntity || got["type"] != "urn:kait:problem:validation" {
			t.Errorf("PATCH %v = %d %v, want 422 validation", body, code, got)
		}
	}
}

func TestADuplicateExternalIDGets409(t *testing.T) {
	a := newTenant(t)
	a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "Ann", "external_id": "cust-1"})
	_, bob := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "Bob", "external_id": "cust-2"})

	code, got := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "Ann again", "external_id": "cust-1"})
	if code != http.StatusConflict || got["type"] != "urn:kait:problem:conflict" {
		t.Errorf("POST with a used external_id = %d %v, want 409 conflict", code, got)
	}
	code, got = a.do(http.MethodPatch, "/v1/consumers/"+bob["id"].(string), map[string]any{"external_id": "cust-1"})
	if code != http.StatusConflict || got["type"] != "urn:kait:problem:conflict" {
		t.Errorf("PATCH to a used external_id = %d %v, want 409 conflict", code, got)
	}
	// Another tenant may use the same external_id.
	if code, got := a.otherTenant().do(http.MethodPost, "/v1/consumers", map[string]any{"name": "Ann", "external_id": "cust-1"}); code != http.StatusCreated {
		t.Errorf("other tenant POST with cust-1 = %d %v, want 201", code, got)
	}
}

func TestListConsumersAPageAtATime(t *testing.T) {
	a := newTenant(t)
	var ids []string
	for _, n := range []string{"first", "second", "third"} {
		_, c := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": n})
		ids = append(ids, c["id"].(string))
	}

	code, page1 := a.do(http.MethodGet, "/v1/consumers?limit=2", nil)
	got := listIDs(page1)
	if code != http.StatusOK || len(got) != 2 || got[0] != ids[2] || got[1] != ids[1] || page1["next"] != ids[1] {
		t.Fatalf("page 1 = %d %v, want [third second] with next = second", code, page1)
	}
	_, page2 := a.do(http.MethodGet, "/v1/consumers?limit=2&after="+ids[1], nil)
	if got := listIDs(page2); len(got) != 1 || got[0] != ids[0] || page2["next"] != nil {
		t.Fatalf("page 2 = %v, want [first] with next = null", page2)
	}
}

// listIDs returns the ids in a list response's data, in order.
func listIDs(body map[string]any) []string {
	var ids []string
	data, _ := body["data"].([]any)
	for _, d := range data {
		ids = append(ids, d.(map[string]any)["id"].(string))
	}
	return ids
}

func TestABadPageGets422(t *testing.T) {
	a := newTenant(t)
	for _, q := range []string{"limit=0", "limit=101", "limit=x", "after=ep_01je7jwyhvfh6rwqv0e619795n"} {
		code, got := a.do(http.MethodGet, "/v1/consumers?"+q, nil)
		if code != http.StatusUnprocessableEntity || got["type"] != "urn:kait:problem:validation" {
			t.Errorf("GET /v1/consumers?%s = %d %v, want 422 validation", q, code, got)
		}
	}
	if code, _ := a.do(http.MethodGet, "/v1/consumers?limit=100", nil); code != http.StatusOK {
		t.Errorf("limit=100 = %d, want 200", code)
	}
}

func TestTheAPIAnswers503UntilMigrationsFinish(t *testing.T) {
	dbURL := pgtest.NewDatabaseURL(t)
	holdMigrationLock(t, dbURL)
	addr := freeAddr(t)
	vars := map[string]string{"KAIT_DATABASE_URL": dbURL, "KAIT_HTTP_ADDR": addr}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() { _ = run(ctx, func(k string) string { return vars[k] }, io.Discard) }()
	waitFor(t, "run() to open its port", func() bool { return accepts(t, addr) })

	code, got := api{t: t, addr: addr, key: "kait_any"}.do(http.MethodGet, "/v1/consumers", nil)
	if code != http.StatusServiceUnavailable || got["type"] != "urn:kait:problem:starting" {
		t.Fatalf("GET /v1/consumers while migrating = %d %v, want 503 starting", code, got)
	}
}
