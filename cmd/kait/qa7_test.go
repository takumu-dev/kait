package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestOnlyTheBearerSchemeAuthenticates(t *testing.T) {
	a := newTenant(t)
	for _, h := range []string{a.key, "Basic " + a.key, "Bearer"} {
		code, hdr, got := a.raw(http.MethodGet, "/v1/consumers", map[string]string{"Authorization": h}, nil)
		if code != http.StatusUnauthorized || got["type"] != "urn:kait:problem:unauthorized" {
			t.Errorf("Authorization %q: %d %v, want 401 unauthorized", h, code, got)
		}
		if hdr.Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("Authorization %q: WWW-Authenticate = %q, want Bearer", h, hdr.Get("WWW-Authenticate"))
		}
	}
	// The scheme name is case-insensitive (RFC 9110).
	if code, _, got := a.raw(http.MethodGet, "/v1/consumers", map[string]string{"Authorization": "bearer " + a.key}, nil); code != http.StatusOK {
		t.Errorf("lower-case bearer: %d %v, want 200", code, got)
	}
}

func TestAKeyWithBytesOutsideTheAlphabetGets401(t *testing.T) {
	a := newTenant(t)
	bad := "kait_\xffbcdefgh_" + strings.Repeat("a", 32)
	code, _, got := a.raw(http.MethodGet, "/v1/consumers", map[string]string{"Authorization": "Bearer " + bad}, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("key with 0xff: %d %v, want 401", code, got)
	}
}

func TestInputThatPostgresCannotStoreGets422Or404(t *testing.T) {
	a := newTenant(t)
	if code, got := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "a\x00b"}); code != http.StatusUnprocessableEntity {
		t.Errorf("name with NUL: %d %v, want 422", code, got)
	}
	for _, ref := range []string{"%FF", "%00"} {
		if code, _, got := a.raw(http.MethodGet, "/v1/consumers/"+ref, map[string]string{"Authorization": "Bearer " + a.key}, nil); code != http.StatusNotFound {
			t.Errorf("GET /v1/consumers/%s: %d %v, want 404", ref, code, got)
		}
	}
}

func TestExternalIDsThatAPathCannotHoldGet422(t *testing.T) {
	a := newTenant(t)
	for _, ext := range []string{".", ".."} {
		if code, got := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "x", "external_id": ext}); code != http.StatusUnprocessableEntity {
			t.Errorf("external_id %q: %d %v, want 422", ext, code, got)
		}
	}
}

func TestBodiesThatAreNotOneStrictJSONObjectGet400(t *testing.T) {
	a := newTenant(t)
	for _, body := range []string{
		`{"name":"trailing"} garbage`,
		`{"name":"two"}{"name":"objects"}`,
		`{"NAME":"x"}`,
		`{"name":"a","name":"b"}`,
		`null`,
	} {
		code, _, got := a.raw(http.MethodPost, "/v1/consumers", map[string]string{"Authorization": "Bearer " + a.key}, []byte(body))
		if code != http.StatusBadRequest || got["type"] != "urn:kait:problem:bad-request" {
			t.Errorf("body %s: %d %v, want 400 bad-request", body, code, got)
		}
	}
}

func TestABodyOver256KiBGets413(t *testing.T) {
	a := newTenant(t)
	body := `{"name":"` + strings.Repeat("x", 256<<10) + `"}`
	code, _, got := a.raw(http.MethodPost, "/v1/consumers", map[string]string{"Authorization": "Bearer " + a.key}, []byte(body))
	if code != http.StatusRequestEntityTooLarge || got["type"] != "urn:kait:problem:payload-too-large" {
		t.Fatalf("300 KiB body: %d %v, want 413 payload-too-large", code, got)
	}
}

func TestUnknownRoutesAndMethodsGetProblemDetails(t *testing.T) {
	a := newTenant(t)
	for _, c := range []struct {
		method, path string
		status       int
		problem      string
	}{
		{http.MethodPut, "/v1/consumers", http.StatusMethodNotAllowed, "method-not-allowed"},
		{http.MethodPost, "/v1/consumers/x", http.StatusMethodNotAllowed, "method-not-allowed"},
		{http.MethodGet, "/v1/nothing", http.StatusNotFound, "not-found"},
		{http.MethodGet, "/v1/consumers//x", http.StatusNotFound, "not-found"},
		{http.MethodGet, "/v1/consumers/./x", http.StatusNotFound, "not-found"},
		{http.MethodGet, "/v1/consumers/x/../y", http.StatusNotFound, "not-found"},
		{http.MethodGet, "/v1", http.StatusNotFound, "not-found"},
		{http.MethodGet, "//v1/consumers", http.StatusNotFound, "not-found"},
		{http.MethodGet, "/x/../v1/consumers", http.StatusNotFound, "not-found"},
		{http.MethodGet, "/v1%2Fconsumers", http.StatusNotFound, "not-found"},
		{http.MethodGet, "/v1/.", http.StatusNotFound, "not-found"},
	} {
		code, hdr, got := a.raw(c.method, c.path, map[string]string{"Authorization": "Bearer " + a.key}, nil)
		if code != c.status || got["type"] != "urn:kait:problem:"+c.problem || hdr.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s %s: %d %s %v, want %d %s as application/problem+json", c.method, c.path, code, hdr.Get("Content-Type"), got, c.status, c.problem)
		}
	}
}

func TestAllowListsHEADWithGET(t *testing.T) {
	a := newTenant(t)
	_, hdr, _ := a.raw(http.MethodPut, "/v1/consumers", map[string]string{"Authorization": "Bearer " + a.key}, nil)
	if got := hdr.Get("Allow"); got != "GET, HEAD, POST" {
		t.Fatalf("Allow = %q, want GET, HEAD, POST", got)
	}
}

func TestSpacesAfterBearerAreAllowed(t *testing.T) {
	a := newTenant(t)
	if code, _, got := a.raw(http.MethodGet, "/v1/consumers", map[string]string{"Authorization": "Bearer   " + a.key}, nil); code != http.StatusOK {
		t.Fatalf("three spaces after Bearer: %d %v, want 200", code, got)
	}
}
