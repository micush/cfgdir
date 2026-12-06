package mcp

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The gateway addresses answer /mcp and nothing else: there is no web site on them.
func TestListenerServesOnlyMCP(t *testing.T) {
	m := &McpListeners{}
	srv := httptest.NewServer(m.handler())
	defer srv.Close()
	for _, p := range []string{"/", "/app/core.js", "/api/login/state", "/api/files/list", "/dl/abc", "/style.css"} {
		r, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", p, r.StatusCode)
		}
	}
}
