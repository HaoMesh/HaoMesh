package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"haomesh/internal/config"
)

func TestMetricsEndpointWithoutStore(t *testing.T) {
	server := NewServer(config.Config{HTTPAddr: ":0"}, nil, testLogger())
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	server.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"haomesh_build_info",
		"haomesh_http_requests_total",
		"haomesh_database_up 0",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics body missing %q:\n%s", want, body)
		}
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "text/plain") {
		t.Fatalf("Content-Type = %q", contentType)
	}
}
