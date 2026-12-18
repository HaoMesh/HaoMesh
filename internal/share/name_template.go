package share

import (
	"strings"

	"haomesh/internal/model"
)

// applyShareNameTemplate renders the optional per-share display-name
// template. Supported placeholders: {name}, {country}, {flag}, {id}.
// Unknown placeholders are left untouched; an empty result falls back to the
// node's normal display name.
func applyShareNameTemplate(template string, pn model.ProbeNode) string {
	name := strings.TrimSpace(pn.DisplayName)
	template = strings.TrimSpace(template)
	if template == "" {
		return name
	}
	country := strings.ToUpper(strings.TrimSpace(pn.MetricCountry))
	shortID := pn.ID
	if len(shortID) > 6 {
		shortID = shortID[len(shortID)-6:]
	}
	rendered := strings.NewReplacer(
		"{name}", name,
		"{country}", country,
		"{flag}", countryFlag(country),
		"{id}", shortID,
	).Replace(template)
	if rendered = strings.TrimSpace(rendered); rendered == "" {
		return name
	}
	return rendered
}

// countryFlag converts an ISO 3166-1 alpha-2 code to its regional-indicator
// emoji. Unknown values render as an empty string rather than a misleading flag.
func countryFlag(country string) string {
	country = strings.ToUpper(strings.TrimSpace(country))
	if len(country) != 2 || country[0] < 'A' || country[0] > 'Z' || country[1] < 'A' || country[1] > 'Z' {
		return ""
	}
	return string(rune(0x1F1E6+int(country[0]-'A'))) + string(rune(0x1F1E6+int(country[1]-'A')))
}
