package store

import (
	"haomesh/internal/model"
	"strings"
	"testing"
)

// The query language reserves latency/throughput/score/unlock_count/last_seen/
// last_checked for comparisons. Both manual tag creation and tag rules share
// one validation decision, so a tag in those namespaces can never be created
// even though existing tags are left untouched.
func TestReservedTagNamespacesShareRangePrefixes(t *testing.T) {
	prefixes := []string{
		"latency",
		"throughput",
		"score",
		"unlock_count",
		"last_seen",
		"last_checked",
	}
	for _, namespace := range prefixes {
		t.Run(namespace, func(t *testing.T) {
			if !model.IsReservedTagNamespace(namespace) {
				t.Fatalf("%q is not reserved", namespace)
			}
			if !model.IsRangeTagNamespace(namespace) {
				t.Fatalf("%q is not a range namespace", namespace)
			}

			err := validateManualTagKeys([]TagKey{{Namespace: namespace, Value: "high"}}, nil)
			if err == nil {
				t.Fatalf("manual add %q:high was accepted", namespace)
			}
			if !strings.Contains(err.Error(), "query range filters") {
				t.Fatalf("manual add error = %q, want query range explanation", err)
			}

			err = validateManualTagKeys(nil, []TagKey{{Namespace: namespace, Value: "1"}})
			if err == nil {
				t.Fatalf("manual remove %q:1 was accepted", namespace)
			}

			err = ValidateRuleTagActions([]TagKey{{Namespace: namespace, Value: "high"}}, nil)
			if err == nil {
				t.Fatalf("rule add %q:high was accepted", namespace)
			}
			if !strings.Contains(err.Error(), "query range filters") {
				t.Fatalf("rule add error = %q, want query range explanation", err)
			}

			err = ValidateRuleTagActions(nil, []TagKey{{Namespace: namespace, Value: "1"}})
			if err == nil {
				t.Fatalf("rule remove %q:1 was accepted", namespace)
			}
		})
	}
}

// Reserved namespace checks are case-insensitive, matching the query parser:
// Score:high is the same reserved range namespace as score:high.
func TestReservedTagNamespacesCaseInsensitive(t *testing.T) {
	cases := []string{"Score", "SCORE", "Latency", "Last_Seen", "Proto", "SPEED"}
	for _, namespace := range cases {
		t.Run(namespace, func(t *testing.T) {
			if !model.IsReservedTagNamespace(namespace) {
				t.Fatalf("%q is not reserved", namespace)
			}
			if err := validateManualTagKeys([]TagKey{{Namespace: namespace, Value: "high"}}, nil); err == nil {
				t.Fatalf("manual add %s:high was accepted", namespace)
			}
			if err := ValidateRuleTagActions([]TagKey{{Namespace: namespace, Value: "high"}}, nil); err == nil {
				t.Fatalf("rule add %s:high was accepted", namespace)
			}
		})
	}

	// The range-specific explanation survives the case mismatch as well.
	err := validateManualTagKeys([]TagKey{{Namespace: "Score", Value: "high"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "query range filters") {
		t.Fatalf("Score:high error = %v, want query range explanation", err)
	}
}

func TestOrdinaryTagNamespacesStillAllowed(t *testing.T) {
	manual := []TagKey{
		{Namespace: "region", Value: "jp"},
		{Namespace: "use", Value: "work"},
	}
	if err := validateManualTagKeys(manual, nil); err != nil {
		t.Fatalf("manual tags rejected: %v", err)
	}
	if err := ValidateRuleTagActions(manual[:1], nil); err != nil {
		t.Fatalf("rule tag rejected: %v", err)
	}

	// The older system namespaces stay reserved with the generic message.
	err := validateManualTagKeys([]TagKey{{Namespace: "proto", Value: "vless"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "is reserved") {
		t.Fatalf("proto tag error = %v, want reserved error", err)
	}
}
