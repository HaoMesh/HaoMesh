package metrics

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRegistryWritesPrometheusText(t *testing.T) {
	r := New("test-version")
	r.IncInFlight()
	r.Observe("GET", 200, 12*time.Millisecond)
	r.DecInFlight()
	rec := httptest.NewRecorder()
	r.Write(rec, map[string]float64{"haomesh_nodes_total": 42, "haomesh_database_up": 1})
	body := rec.Body.String()
	for _, want := range []string{
		`haomesh_build_info{version="test-version"} 1`,
		`haomesh_http_in_flight 0`,
		`haomesh_http_requests_total{method="GET",status="200"} 1`,
		`haomesh_http_request_duration_seconds_bucket{method="GET",status="200",le="0.025"} 1`,
		`haomesh_http_request_duration_seconds_count{method="GET",status="200"} 1`,
		`haomesh_nodes_total 42`,
		`haomesh_database_up 1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.Contains(got, "text/plain") {
		t.Fatalf("Content-Type = %q", got)
	}
}
