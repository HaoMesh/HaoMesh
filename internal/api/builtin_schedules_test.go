package api

import (
	"strings"
	"testing"

	"haomesh/internal/engine/inspection"
	"haomesh/internal/model"
	"haomesh/internal/query"
)

func TestBuiltinInspectionSchedulesAreValidAndOff(t *testing.T) {
	allowed := inspection.AllowedCheckIDs()
	builtins := builtinInspectionSchedules()
	if len(builtins) < 3 {
		t.Fatalf("builtin schedules = %d, want several starter schedules", len(builtins))
	}
	seen := make(map[string]bool, len(builtins))
	for _, in := range builtins {
		name := strings.TrimSpace(in.Name)
		if name == "" || strings.ContainsAny(name, "\n\r\t") {
			t.Errorf("builtin schedule name %q is invalid", in.Name)
		}
		if seen[name] {
			t.Errorf("duplicate builtin schedule name %q", name)
		}
		seen[name] = true
		if in.Concurrency < 1 || in.Concurrency > 32 {
			t.Errorf("builtin schedule %q concurrency %d is outside 1..32", in.Name, in.Concurrency)
		}
		if in.Enabled {
			t.Errorf("builtin schedule %q must ship switched off", name)
		}
		if in.IntervalSec < model.MinInspectionScheduleIntervalSec {
			t.Errorf("builtin schedule %q interval %d is below the minimum %d",
				name, in.IntervalSec, model.MinInspectionScheduleIntervalSec)
		}
		if strings.TrimSpace(in.ScopeExpression) == "" {
			t.Errorf("builtin schedule %q has an empty scope", name)
		} else if _, _, err := query.Build(in.ScopeExpression, 2); err != nil {
			t.Errorf("builtin schedule %q scope %q does not parse: %v", name, in.ScopeExpression, err)
		}
		if _, err := model.NormalizeInspectionChecks(in.Checks, allowed); err != nil {
			t.Errorf("builtin schedule %q checks %v invalid: %v", name, in.Checks, err)
		}
	}
}
