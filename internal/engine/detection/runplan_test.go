package detection

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"haomesh/internal/tenancy"
)

type stubResolver struct {
	ids        []string
	expression string
}

func (r *stubResolver) ResolveNodes(_ context.Context, _ tenancy.Scope, expression string) ([]string, error) {
	r.expression = expression
	return r.ids, nil
}

type captureSink struct {
	records []ResultRecord
}

func (s *captureSink) SaveResult(_ context.Context, _ tenancy.Scope, record ResultRecord) error {
	s.records = append(s.records, record)
	return nil
}

func TestRunPlanUsesInjectedPorts(t *testing.T) {
	fetch := func(_ context.Context, _ string, _ http.Header, _ int64) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("ok")),
		}, nil
	}
	runner := NewRunner(Config{
		AllowPrivateURL: true,
		Fetch:           fetch,
	}, nil, nil)

	resolver := &stubResolver{ids: []string{"node-1"}}
	sink := &captureSink{}
	plan := Plan{
		ID:              "plan-1",
		ScopeExpression: "group:test",
		Targets: []Target{{
			Name: "local",
			URL:  "http://127.0.0.1/health",
		}},
	}
	observations, err := runner.RunPlan(context.Background(),
		tenancy.Scope{TenantID: "00000000-0000-0000-0000-000000000001"},
		plan, resolver, sink)
	if err != nil {
		t.Fatal(err)
	}
	if resolver.expression != "group:test" {
		t.Fatalf("resolved expression = %q", resolver.expression)
	}
	if len(observations) != 1 || observations[0].NodeID != "node-1" ||
		observations[0].Target != "local" || observations[0].Status != StatusGranted {
		t.Fatalf("observations = %+v", observations)
	}
	if len(sink.records) != 1 {
		t.Fatalf("sink records = %d", len(sink.records))
	}
	record := sink.records[0]
	if record.PlanID != "plan-1" || record.NodeID != "node-1" ||
		record.Target != "local" || record.Status != StatusGranted || record.ProbedAt.IsZero() {
		t.Fatalf("record = %+v", record)
	}
}

func TestRunPlanRejectsInvalidScope(t *testing.T) {
	runner := NewRunner(Config{}, nil, nil)
	_, err := runner.RunPlan(context.Background(), tenancy.Scope{TenantID: "not-a-uuid"},
		Plan{ID: "p"}, &stubResolver{}, &captureSink{})
	if err == nil {
		t.Fatal("invalid scope accepted")
	}
}
