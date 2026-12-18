package share

import (
	"testing"

	"haomesh/internal/model"
)

func TestApplyShareNameTemplate(t *testing.T) {
	pn := model.ProbeNode{ID: "1234567890abcdef", DisplayName: "Tokyo 01", MetricCountry: "JP"}
	cases := map[string]string{
		"":                        "Tokyo 01",
		"{flag} {country} {name}": "🇯🇵 JP Tokyo 01",
		"{name} · {id}":           "Tokyo 01 · abcdef",
		"{unknown} {name}":        "{unknown} Tokyo 01",
	}
	for template, want := range cases {
		if got := applyShareNameTemplate(template, pn); got != want {
			t.Fatalf("applyShareNameTemplate(%q) = %q, want %q", template, got, want)
		}
	}
}

func TestCountryFlag(t *testing.T) {
	if got := countryFlag("us"); got != "🇺🇸" {
		t.Fatalf("countryFlag(us) = %q", got)
	}
	if got := countryFlag(""); got != "" {
		t.Fatalf("countryFlag(empty) = %q", got)
	}
}
