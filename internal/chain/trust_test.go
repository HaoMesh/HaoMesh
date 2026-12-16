package chain

import "testing"

func TestTrustRank(t *testing.T) {
	for want, class := range map[int]string{0: "T0", 1: "T1", 2: "T2", 3: "T3", 4: "T4"} {
		got, ok := TrustRank(class)
		if !ok || got != want {
			t.Fatalf("TrustRank(%q) = %d, %v; want %d, true", class, got, ok, want)
		}
	}
	if _, ok := TrustRank("T9"); ok {
		t.Fatal("T9 should be unknown")
	}
	if _, ok := TrustRank(""); ok {
		t.Fatal("empty class should be unknown")
	}
}

func TestWorstTrust(t *testing.T) {
	cases := []struct {
		name    string
		classes []string
		want    string
	}{
		{"single", []string{"T2"}, "T2"},
		{"worst last", []string{"T0", "T1", "T4"}, "T4"},
		{"worst middle", []string{"T3", "T1", "T2"}, "T3"},
		{"unknown ignored", []string{"T1", "T9", "T2"}, "T2"},
		{"empty", nil, ""},
	}
	for _, tc := range cases {
		if got := WorstTrust(tc.classes); got != tc.want {
			t.Fatalf("%s: WorstTrust(%v) = %q, want %q", tc.name, tc.classes, got, tc.want)
		}
	}
}
