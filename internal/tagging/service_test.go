package tagging

import (
	"context"
	"testing"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

type fakeRepo struct {
	usage     []model.TagUsage
	countries map[string]int
	counts    map[string]int
	rules     []model.TagRule
}

func (f *fakeRepo) ListUsage(context.Context, tenancy.Scope) ([]model.TagUsage, error) {
	return f.usage, nil
}

func (f *fakeRepo) CountryCounts(context.Context, tenancy.Scope) (map[string]int, error) {
	return f.countries, nil
}

func (f *fakeRepo) CountMatching(_ context.Context, _ tenancy.Scope, condition string) (int, error) {
	return f.counts[condition], nil
}

func (f *fakeRepo) ListEnabledRules(context.Context, tenancy.Scope) ([]model.TagRule, error) {
	return f.rules, nil
}

func TestSuggest(t *testing.T) {
	repo := &fakeRepo{
		countries: map[string]int{"JP": 3, "US": 5},
		counts: map[string]int{
			"iptype:residential":                   4,
			"iptype:datacenter":                    2,
			"fraud_score:<=20":                     6,
			"fraud_score:>20 AND fraud_score:<=60": 3,
			"fraud_score:>60":                      1,
			"latency:<150":                         7,
		},
		rules: []model.TagRule{{
			Enabled: true,
			Add: []model.TagKey{
				{Namespace: "region", Value: "jp"},
				{Namespace: "line", Value: "residential"},
			},
		}},
	}
	service := NewService(repo)

	suggestions, err := service.Suggest(context.Background(), tenancy.Scope{TenantID: "00000000-0000-0000-0000-0000000000aa"})
	if err != nil {
		t.Fatalf("suggest: %v", err)
	}

	byTag := map[string]model.TagRuleSuggestion{}
	for _, item := range suggestions {
		byTag[item.Add[0].String()] = item
	}
	if _, ok := byTag["region:jp"]; ok {
		t.Fatal("region:jp is already covered by an enabled rule and must not be suggested")
	}
	if _, ok := byTag["line:residential"]; ok {
		t.Fatal("line:residential is already covered by an enabled rule and must not be suggested")
	}
	if got := byTag["region:us"]; got.MatchedNodes != 5 || got.Condition != "country:US" {
		t.Fatalf("region:us suggestion = %+v", got)
	}
	if got := byTag["line:datacenter"]; got.MatchedNodes != 2 || got.Condition != "iptype:datacenter" {
		t.Fatalf("line:datacenter suggestion = %+v", got)
	}
	if got := byTag["risk:low"]; got.MatchedNodes != 6 || got.Condition != "fraud_score:<=20" {
		t.Fatalf("risk:low suggestion = %+v", got)
	}
	if got := byTag["risk:mid"]; got.MatchedNodes != 3 {
		t.Fatalf("risk:mid suggestion = %+v", got)
	}
	if got := byTag["risk:high"]; got.MatchedNodes != 1 {
		t.Fatalf("risk:high suggestion = %+v", got)
	}
	if got := byTag["line:fast"]; got.MatchedNodes != 7 || got.Condition != "latency:<150" {
		t.Fatalf("line:fast suggestion = %+v", got)
	}
	if _, ok := byTag["line:mobile"]; ok {
		t.Fatal("an IP type with no matching node must not be suggested")
	}
	for tag := range byTag {
		if len(tag) >= 4 && tag[:4] == "cap:" {
			t.Fatalf("name-keyword suggestions must be gone, got %s", tag)
		}
	}

	// Highest match count comes first, so the UI shows the strongest signal.
	if suggestions[0].MatchedNodes < suggestions[len(suggestions)-1].MatchedNodes {
		t.Fatalf("suggestions are not sorted by match count: %+v", suggestions)
	}
}

func TestUsage(t *testing.T) {
	repo := &fakeRepo{usage: []model.TagUsage{{Namespace: "region", Value: "jp", NodeCount: 3}}}
	usage, err := NewService(repo).Usage(context.Background(), tenancy.Scope{TenantID: "00000000-0000-0000-0000-0000000000aa"})
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if len(usage) != 1 || usage[0].Value != "jp" {
		t.Fatalf("usage = %+v", usage)
	}
}
