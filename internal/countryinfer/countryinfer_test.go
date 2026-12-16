package countryinfer

import "testing"

func TestInfer(t *testing.T) {
	cases := map[string]string{
		"🇯🇵 日本 Tokyo 01":    "JP",
		"HK-01 IEPL":        "HK",
		"US Los Angeles":    "US",
		"新加坡 SG 02":         "SG",
		"Germany Frankfurt": "DE",
		"unknown node":      "",
		"Australia Sydney":  "AU",
	}
	for name, want := range cases {
		if got := Infer(name); got != want {
			t.Fatalf("Infer(%q) = %q, want %q", name, got, want)
		}
	}
}
