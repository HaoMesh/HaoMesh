package rules

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"haomesh/internal/store"
)

func TestOrderRules(t *testing.T) {
	in := []Rule{
		{ID: "b", Name: "b", Priority: 20},
		{ID: "c", Name: "c", Priority: 10},
		{ID: "a", Name: "a", Priority: 20},
		{ID: "d", Name: "d", Priority: -5},
	}
	got := OrderRules(in)
	want := []string{"d", "c", "a", "b"}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("order[%d] = %s, want %s", i, got[i].ID, id)
		}
	}
	if in[0].ID != "b" {
		t.Fatal("OrderRules mutated the input slice")
	}
}

func TestValidateRuleTagActions(t *testing.T) {
	ok := func() ([]store.TagKey, []store.TagKey) {
		return []store.TagKey{{Namespace: "use", Value: "a"}},
			[]store.TagKey{{Namespace: "use", Value: "b"}}
	}
	add, remove := ok()
	if err := store.ValidateRuleTagActions(add, remove); err != nil {
		t.Fatalf("valid actions: %v", err)
	}

	cases := []struct {
		name   string
		add    []store.TagKey
		remove []store.TagKey
	}{
		{"no actions", nil, nil},
		{"reserved proto", []store.TagKey{{Namespace: "proto", Value: "vless"}}, nil},
		{"reserved vis", []store.TagKey{{Namespace: "vis", Value: "public"}}, nil},
		{"reserved trust", nil, []store.TagKey{{Namespace: "trust", Value: "T1"}}},
		{"reserved src", nil, []store.TagKey{{Namespace: "src", Value: uuid.NewString()}}},
		{"reserved country", []store.TagKey{{Namespace: "country", Value: "jp"}}, nil},
		{"reserved asn", []store.TagKey{{Namespace: "asn", Value: "64512"}}, nil},
		{"reserved iptype", []store.TagKey{{Namespace: "iptype", Value: "residential"}}, nil},
		{"reserved speed", []store.TagKey{{Namespace: "speed", Value: "fast"}}, nil},
		{"empty value", []store.TagKey{{Namespace: "use", Value: ""}}, nil},
		{"empty namespace", []store.TagKey{{Namespace: "", Value: "a"}}, nil},
		{"uppercase namespace", []store.TagKey{{Namespace: "Use", Value: "a"}}, nil},
		{"whitespace value", []store.TagKey{{Namespace: "use", Value: "a b"}}, nil},
		{"overlap", []store.TagKey{{Namespace: "use", Value: "same"}},
			[]store.TagKey{{Namespace: "use", Value: "same"}}},
		{"duplicate add", []store.TagKey{
			{Namespace: "use", Value: "same"}, {Namespace: "use", Value: "same"},
		}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := store.ValidateRuleTagActions(tc.add, tc.remove); err == nil {
				t.Fatalf("%s was accepted", tc.name)
			}
		})
	}
}

func TestApplyRejectsInvalidScope(t *testing.T) {
	svc := NewService(nil)
	if _, err := svc.Apply(context.Background(), store.TenantScope{TenantID: "not-a-uuid"}); err == nil {
		t.Fatal("invalid tenant scope was accepted")
	}
}

func TestApplyRulesRejectsReservedActionBeforeDatabase(t *testing.T) {
	svc := NewService(nil)
	_, err := svc.ApplyRules(context.Background(), store.TenantScope{TenantID: uuid.NewString()}, []Rule{{
		Name: "bad", Condition: "proto:vless", Enabled: true,
		Add: []store.TagKey{{Namespace: "trust", Value: "T1"}},
	}})
	if err == nil {
		t.Fatal("reserved namespace action was accepted")
	}
}
