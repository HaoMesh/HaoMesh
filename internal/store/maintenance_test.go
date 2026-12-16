package store

import (
	"testing"
	"time"
)

func TestProbePartitionName(t *testing.T) {
	cases := []struct {
		year  int
		month time.Month
		want  string
	}{
		{2026, time.December, "probe_results_2026_12"},
		{2027, time.January, "probe_results_2027_01"},
		{2027, time.February, "probe_results_2027_02"},
	}
	for _, tc := range cases {
		if got := ProbePartitionName(tc.year, tc.month); got != tc.want {
			t.Fatalf("ProbePartitionName(%d,%d) = %q, want %q", tc.year, tc.month, got, tc.want)
		}
	}
}

func TestProbePartitionBoundsUseUTCMonths(t *testing.T) {
	now := time.Date(2027, time.January, 31, 23, 30, 0, 0, time.FixedZone("CST", 8*3600))
	from, to := ProbePartitionBounds(now)
	wantFrom := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	wantTo := time.Date(2027, time.February, 1, 0, 0, 0, 0, time.UTC)
	if !from.Equal(wantFrom) || !to.Equal(wantTo) {
		t.Fatalf("bounds = [%s, %s), want [%s, %s)", from, to, wantFrom, wantTo)
	}
	if from.Location() != time.UTC || to.Location() != time.UTC {
		t.Fatalf("bounds location = %s/%s, want UTC", from.Location(), to.Location())
	}
}
