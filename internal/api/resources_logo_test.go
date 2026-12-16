package api

import "testing"

func TestValidateSourceBrandingLogos(t *testing.T) {
	// Valid emoji logo
	logo, group, _, err := validateSourceBranding("  emoji:✈️  ", " 主力机场 ", nil)
	if err != nil {
		t.Fatalf("valid emoji rejected: %v", err)
	}
	if logo != "emoji:✈️" || group != "主力机场" {
		t.Fatalf("unexpected normalized branding: logo=%q group=%q", logo, group)
	}

	// Valid ICO data URL
	if _, _, _, err := validateSourceBranding("data:image/x-icon;base64,AAABAAE=", "", nil); err != nil {
		t.Fatalf("valid ico data URL rejected: %v", err)
	}

	// Reject XSS / SVG / javascript logos
	for _, bad := range []string{
		"javascript:alert(1)",
		"data:image/svg+xml;base64,PHN2Zz4=",
		"emoji:<script>",
		"emoji:   ",
	} {
		if _, _, _, err := validateSourceBranding(bad, "", nil); err == nil {
			t.Errorf("expected error for invalid logo %q", bad)
		}
	}
}

func TestNormalizeFaviconMime(t *testing.T) {
	if got := normalizeFaviconMime("image/png; charset=utf-8", nil); got != "image/png" {
		t.Fatalf("got %q, want image/png", got)
	}
	if got := normalizeFaviconMime("application/octet-stream", []byte{0x00, 0x00, 0x01, 0x00, 0x01, 0x00}); got != "image/x-icon" {
		t.Fatalf("ICO magic header got %q, want image/x-icon", got)
	}
	if got := normalizeFaviconMime("text/html", []byte("<html></html>")); got != "" {
		t.Fatalf("HTML body got %q, want empty", got)
	}
}
