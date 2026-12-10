package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/takumu-dev/kait/internal/platform/pgtest"
)

var keyPattern = regexp.MustCompile(`kait_[0-9a-z]{8}_[0-9a-z]{32}`)

// createTenant runs `kait tenant create` against dbURL and returns the printed key.
func createTenant(t *testing.T, dbURL, name string) string {
	t.Helper()
	var out bytes.Buffer
	vars := map[string]string{"KAIT_DATABASE_URL": dbURL}
	code := cli(context.Background(), []string{"tenant", "create", "--name", name},
		func(k string) string { return vars[k] }, &out, io.Discard)
	if code != 0 {
		t.Fatalf("kait tenant create exit code = %d, output:\n%s", code, out.String())
	}
	key := keyPattern.FindString(out.String())
	if key == "" {
		t.Fatalf("kait tenant create printed no key:\n%s", out.String())
	}
	return key
}

func TestTenantCreatePrintsAKey(t *testing.T) {
	createTenant(t, pgtest.NewDatabaseURL(t), "acme")
}

// api is a client for one running service, acting as one tenant.
type api struct {
	t     *testing.T
	addr  string
	key   string
	dbURL string
}

// do sends a request with the tenant's key and returns the status and the decoded
// JSON body (nil when the body is empty).
func (a api) do(method, path string, body any) (int, map[string]any) {
	a.t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			a.t.Fatalf("encode body: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(a.t.Context(), method, "http://"+a.addr+path, r)
	if err != nil {
		a.t.Fatalf("new request: %v", err)
	}
	if a.key != "" {
		req.Header.Set("Authorization", "Bearer "+a.key)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatalf("read body: %v", err)
	}
	if len(raw) == 0 {
		return resp.StatusCode, nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		a.t.Fatalf("%s %s: body is not a JSON object: %q", method, path, raw)
	}
	return resp.StatusCode, out
}

// newTenant starts the service on a fresh database and returns a client acting as
// a new tenant there.
func newTenant(t *testing.T) api {
	t.Helper()
	dbURL := pgtest.NewDatabaseURL(t)
	key := createTenant(t, dbURL, "acme")
	addr, stop, done := startWith(t, dbURL, io.Discard)
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Errorf("run() error = %v", err)
		}
	})
	return api{t: t, addr: addr, key: key, dbURL: dbURL}
}

// otherTenant returns a client acting as a second tenant on a's service.
func (a api) otherTenant() api {
	a.t.Helper()
	return api{t: a.t, addr: a.addr, key: createTenant(a.t, a.dbURL, "other"), dbURL: a.dbURL}
}

func TestTheKeyFromTenantCreateAuthenticates(t *testing.T) {
	a := newTenant(t)
	code, body := a.do(http.MethodGet, "/v1/consumers", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /v1/consumers = %d %v, want 200", code, body)
	}
	if data, ok := body["data"].([]any); !ok || len(data) != 0 || body["next"] != nil {
		t.Fatalf(`GET /v1/consumers body = %v, want {"data": [], "next": null}`, body)
	}
}

func TestRequestsWithoutAValidKeyGet401(t *testing.T) {
	a := newTenant(t)
	wrongLast := "x"
	if strings.HasSuffix(a.key, "x") {
		wrongLast = "y" // the secret must really differ
	}
	for _, key := range []string{
		"",                                       // no Authorization header
		"not-a-key",                              // malformed
		a.key[:len(a.key)-1] + wrongLast,         // right prefix, wrong secret
		"kait_00000000_" + a.key[len(a.key)-32:], // unknown prefix
	} {
		code, body := api{t: t, addr: a.addr, key: key}.do(http.MethodGet, "/v1/consumers", nil)
		if code != http.StatusUnauthorized || body["type"] != "urn:kait:problem:unauthorized" {
			t.Errorf("key %q: GET /v1/consumers = %d %v, want 401 urn:kait:problem:unauthorized", key, code, body)
		}
	}
}

func TestUnknownCommandsPrintUsage(t *testing.T) {
	var stderr bytes.Buffer
	if code := cli(context.Background(), []string{"tenant", "delete"}, func(string) string { return "" }, io.Discard, &stderr); code != 2 {
		t.Fatalf("kait tenant delete exit code = %d, want 2", code)
	}
	if !bytes.Contains(stderr.Bytes(), []byte("usage:")) {
		t.Fatalf("stderr = %q, want the usage text", stderr.String())
	}
}
