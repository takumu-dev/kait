package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// raw sends a request exactly as given: method, path, headers and body bytes. It
// returns the status, the response headers and the body decoded as a JSON object
// (nil when the body is empty or not JSON).
func (a api) raw(method, path string, header map[string]string, body []byte) (int, http.Header, map[string]any) {
	a.t.Helper()
	req, err := http.NewRequestWithContext(a.t.Context(), method, "http://"+a.addr+path, bytes.NewReader(body))
	if err != nil {
		a.t.Fatalf("new request: %v", err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	client := http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // see a redirect as it is
	}
	resp, err := client.Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return resp.StatusCode, resp.Header, out
}
