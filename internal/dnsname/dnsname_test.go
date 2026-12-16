package dnsname

import "testing"

func TestNormalizePattern(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"linux.do", "linux.do"},
		{"+.LINUX.DO", "+.linux.do"},
		{"*.linux.do", "*.linux.do"},
		{"+.sub.linux.do", "+.sub.linux.do"},
	}
	for _, tc := range valid {
		got, err := NormalizePattern(tc.in)
		if err != nil {
			t.Fatalf("NormalizePattern(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizePattern(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{"", "*.do", "+.do", "+.", "*.", "foo.*.do", "*linux.do", "+.linux.do."}
	for _, in := range invalid {
		if got, err := NormalizePattern(in); err == nil {
			t.Fatalf("NormalizePattern(%q) = %q, want error", in, got)
		}
	}
}
