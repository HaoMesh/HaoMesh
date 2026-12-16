package storeadapter

import (
	"testing"

	"haomesh/internal/store"
)

func TestPlanConversion(t *testing.T) {
	stored := &store.DetectionPlan{
		ID:              "plan-1",
		ScopeExpression: "group:test",
		Targets: []store.DetectionTarget{{
			Name:         "unlock",
			URL:          "https://example.com/",
			ExpectMarker: "ok",
		}},
	}
	plan := Plan(stored)
	if plan.ID != stored.ID || plan.ScopeExpression != stored.ScopeExpression {
		t.Fatalf("plan = %+v", plan)
	}
	if len(plan.Targets) != 1 || plan.Targets[0].Name != "unlock" ||
		plan.Targets[0].URL != "https://example.com/" || plan.Targets[0].ExpectMarker != "ok" {
		t.Fatalf("targets = %+v", plan.Targets)
	}
	if len(Plan(nil).Targets) != 0 {
		t.Fatal("nil plan conversion should be empty")
	}
}
