package inspection

import "testing"

func TestCompareCountries(t *testing.T) {
	cases := []struct {
		name     string
		input    map[string]string
		agrees   bool
		mismatch []string
	}{
		{"single provider", map[string]string{"a": "US"}, true, nil},
		{"agreement", map[string]string{"a": "us", "b": "US", "c": ""}, true, nil},
		{"mismatch", map[string]string{"a": "US", "b": "CN"}, false, []string{"CN"}},
		{"empty", map[string]string{}, true, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			agrees, mismatch := CompareCountries(tc.input)
			if agrees != tc.agrees {
				t.Fatalf("agreement = %t, want %t", agrees, tc.agrees)
			}
			if len(mismatch) != len(tc.mismatch) {
				t.Fatalf("mismatch = %v, want %v", mismatch, tc.mismatch)
			}
			for i := range mismatch {
				if mismatch[i] != tc.mismatch[i] {
					t.Fatalf("mismatch = %v, want %v", mismatch, tc.mismatch)
				}
			}
		})
	}
}

func TestCompareIPLists(t *testing.T) {
	cases := []struct {
		name       string
		exit       string
		candidates []string
		leaked     bool
	}{
		{"leak", "203.0.113.7", []string{"198.51.100.2", "203.0.113.7"}, true},
		{"no leak", "203.0.113.7", []string{"198.51.100.2"}, false},
		{"loopback ignored", "203.0.113.7", []string{"127.0.0.1", "::1"}, false},
		{"empty exit", "", []string{"203.0.113.7"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			leaked, matched := CompareIPLists(tc.exit, tc.candidates)
			if leaked != tc.leaked {
				t.Fatalf("leaked = %t, want %t (%v)", leaked, tc.leaked, matched)
			}
		})
	}
}

func TestCompareRegions(t *testing.T) {
	cases := []struct {
		name      string
		exit      string
		countries []string
		leaked    bool
	}{
		{"match", "CN", []string{"CN", "cn"}, false},
		{"mismatch", "CN", []string{"US", "CN"}, true},
		{"no exit", "", []string{"US"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			leaked, mismatch := CompareRegions(tc.exit, tc.countries)
			if leaked != tc.leaked {
				t.Fatalf("leaked = %t, want %t (%v)", leaked, tc.leaked, mismatch)
			}
		})
	}
}
