package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestConcurrentChangesToDifferentFieldsAreAllKept(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	for trial := range 10 {
		path, _ := a.newEndpoint(consumer, map[string]any{"url": "https://a.example/hooks"})
		url := fmt.Sprintf("https://moved%d.example/", trial)
		var wg sync.WaitGroup
		wg.Go(func() { a.do(http.MethodPatch, path, map[string]any{"state": "disabled"}) })
		wg.Go(func() { a.do(http.MethodPatch, path, map[string]any{"url": url}) })
		wg.Wait()
		if _, got := a.do(http.MethodGet, path, nil); got["state"] != "disabled" || got["url"] != url {
			t.Fatalf("trial %d: after two PATCHes at once = %v, want state disabled and url %s", trial, got, url)
		}
	}
}

func TestConcurrentConsumerChangesAreAllKept(t *testing.T) {
	a := newTenant(t)
	for trial := range 10 {
		_, c := a.do(http.MethodPost, "/v1/consumers", map[string]any{"name": "before"})
		path := "/v1/consumers/" + c["id"].(string)
		ext := fmt.Sprintf("ext-%d", trial)
		var wg sync.WaitGroup
		wg.Go(func() { a.do(http.MethodPatch, path, map[string]any{"name": "after"}) })
		wg.Go(func() { a.do(http.MethodPatch, path, map[string]any{"external_id": ext}) })
		wg.Wait()
		if _, got := a.do(http.MethodGet, path, nil); got["name"] != "after" || got["external_id"] != ext {
			t.Fatalf("trial %d: after two PATCHes at once = %v, want name after and external_id %s", trial, got, ext)
		}
	}
}

func TestURLsThatAreNotValidGet422(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	for _, u := range []string{
		"https://example.com:65536/",
		"https://example.com:0/",
		"https://example.com/a b",
		"https://example.com/ ",
		"https://exämple.com/",
		`https://example.com/"x"<y>`,
		"https://example.com/" + strings.Repeat("a", 2048),
		"https://ex%C3%A4mple.com/",
		"https://%FF.example/",
		"https://example.com/?a=%zz",
		"https://example.com/?a=%",
		"https://example.com/#a#b",
		"https://example.com/[x]",
		"https://example.com?a[]=1",
		"https://example.com/?a=%2z",
		"https://example.com/a[b",
		"https://example.com:080/",
		"https://example.com:/",
		"https://example.com:00080/",
	} {
		code, got := a.do(http.MethodPost, consumer+"/endpoints", map[string]any{"url": u})
		if code != http.StatusUnprocessableEntity || got["type"] != "urn:kait:problem:validation" {
			t.Errorf("url %.60q: %d %v, want 422 validation", u, code, got)
		}
	}
	for _, u := range []string{"https://xn--exmple-cua.com:8443/a/b?c=d#e", "http://[::1]:9000/hooks", "https://example.com/a%20b?q=%7E"} {
		if code, got := a.do(http.MethodPost, consumer+"/endpoints", map[string]any{"url": u}); code != http.StatusCreated {
			t.Errorf("url %q: %d %v, want 201", u, code, got)
		}
	}
}

func TestCreatingAnEndpointWhileItsConsumerIsDeletedIsNotFound(t *testing.T) {
	a := newTenant(t)
	for trial := range 10 {
		consumer := a.newConsumer(fmt.Sprintf("race-%d", trial))
		var wg sync.WaitGroup
		codes := make([]int, 5)
		for i := range codes {
			wg.Go(func() {
				codes[i], _ = a.do(http.MethodPost, consumer+"/endpoints", map[string]any{"url": "https://a.example/"})
			})
		}
		wg.Go(func() { a.do(http.MethodDelete, consumer, nil) })
		wg.Wait()
		for _, c := range codes {
			if c != http.StatusCreated && c != http.StatusNotFound {
				t.Fatalf("trial %d: create during consumer delete = %d, want 201 or 404", trial, c)
			}
		}
	}
}

func TestNullsAreRefusedTheSameWayOnCreateAndChange(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	for _, body := range []map[string]any{
		{"url": "https://a.example/", "event_types": nil},
		{"url": "https://a.example/", "description": nil},
	} {
		if code, got := a.do(http.MethodPost, consumer+"/endpoints", body); code != http.StatusUnprocessableEntity {
			t.Errorf("POST %v = %d %v, want 422", body, code, got)
		}
	}
	path, _ := a.newEndpoint(consumer, map[string]any{"url": "https://a.example/"})
	// With several nulls, the first field in document order is named, every time.
	for range 5 {
		_, got := a.do(http.MethodPatch, path, map[string]any{"url": nil, "description": nil, "event_types": nil, "state": nil})
		if detail, _ := got["detail"].(string); !strings.HasPrefix(detail, "url:") {
			t.Fatalf("PATCH with four nulls: detail %q, want it to name url", detail)
		}
	}
}

func TestURLsUpTo2048CharactersAreAccepted(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	base := "https://example.com/"
	at := base + strings.Repeat("a", 2048-len(base))
	if code, got := a.do(http.MethodPost, consumer+"/endpoints", map[string]any{"url": at}); code != http.StatusCreated {
		t.Fatalf("2048-character URL: %d %v, want 201", code, got)
	}
	if code, _ := a.do(http.MethodPost, consumer+"/endpoints", map[string]any{"url": at + "a"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("2049-character URL: %d, want 422", code)
	}
}

func TestUpdatedAtNeverGoesBackwards(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	for trial := range 10 {
		path, _ := a.newEndpoint(consumer, map[string]any{"url": "https://a.example/hooks"})
		var mu sync.Mutex
		var latest string
		var wg sync.WaitGroup
		for _, body := range []map[string]any{{"state": "disabled"}, {"description": "b"}, {"event_types": []string{"x"}}, {"url": "https://moved.example/"}} {
			wg.Go(func() {
				_, got := a.do(http.MethodPatch, path, body)
				mu.Lock()
				defer mu.Unlock()
				if s, _ := got["updated_at"].(string); s > latest {
					latest = s
				}
			})
		}
		wg.Wait()
		if _, got := a.do(http.MethodGet, path, nil); got["updated_at"].(string) < latest {
			t.Fatalf("trial %d: GET updated_at %v is earlier than a returned %s", trial, got["updated_at"], latest)
		}
	}
}

func TestEachURLProblemGetsItsOwnMessage(t *testing.T) {
	a := newTenant(t)
	consumer := a.newConsumer("cust-1")
	for _, c := range []struct{ url, want string }{
		{"https://example.com/\"x\"", "may only hold"},
		{"https://example.com/" + strings.Repeat("a", 2048), "at most 2048"},
		{"ftp://example.com/", "absolute http"},
		{"https://example.com:0/", "port"},
	} {
		_, got := a.do(http.MethodPost, consumer+"/endpoints", map[string]any{"url": c.url})
		if d, _ := got["detail"].(string); !strings.Contains(d, c.want) {
			t.Errorf("url %.40q: detail %q, want it to contain %q", c.url, d, c.want)
		}
	}
	if _, got := a.do(http.MethodPost, consumer+"/endpoints", map[string]any{"url": nil, "description": nil}); got["detail"] != "url: cannot be null" {
		t.Errorf("POST with url and description null: detail %v, want url: cannot be null", got["detail"])
	}
}
