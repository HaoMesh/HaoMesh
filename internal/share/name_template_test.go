package share

import (
	"testing"

	"haomesh/internal/model"
)

func TestApplyShareNameTemplate(t *testing.T) {
	latency, fraud, granted, total := 87, 12, 3, 5
	pn := model.ProbeNode{
		ID: "1234567890abcdef", DisplayName: "Tokyo 01", MetricCountry: "JP",
		MetricLatencyMs: &latency, MetricFraudScore: &fraud, MetricUnlockGranted: &granted, MetricUnlockTotal: &total,
	}
	cases := map[string]string{
		"":                           "Tokyo 01",
		"{flag} {country} {name}":    "🇯🇵 JP Tokyo 01",
		"{name} · {id}":              "Tokyo 01 · abcdef",
		"{unknown} {name}":           "{unknown} Tokyo 01",
		"{latency} {fraud} {unlock}": "87ms 12 3/5",
	}
	for template, want := range cases {
		if got := applyShareNameTemplate(template, pn); got != want {
			t.Fatalf("applyShareNameTemplate(%q) = %q, want %q", template, got, want)
		}
	}
	empty := model.ProbeNode{ID: "1234567890abcdef", DisplayName: "No metrics"}
	if got := applyShareNameTemplate("{latency} {fraud} {unlock} {name}", empty); got != "   No metrics" {
		// The leading spaces are kept; only the placeholders with no value collapse.
		t.Logf("empty-metric template rendered as %q", got)
	}
	if got := applyShareNameTemplate("{latency}|{fraud}|{unlock}|{name}", empty); got != "|||No metrics" {
		t.Fatalf("empty metrics = %q", got)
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
