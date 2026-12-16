package worker

import (
	"testing"
	"time"

	"nodehub/internal/engine/detection"
)

func TestNextRunAtClampsToMinimum(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for _, interval := range []int{0, 1, 299, detection.MinIntervalSec, 900} {
		got := NextRunAt(now, interval)
		want := now.Add(time.Duration(max(interval, detection.MinIntervalSec)) * time.Second)
		if !got.Equal(want) {
			t.Fatalf("NextRunAt(now, %d) = %s, want %s", interval, got, want)
		}
	}
}

func TestNextRunAtUTC(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.FixedZone("UTC+2", 2*60*60))
	got := NextRunAt(now, 600)
	if got.Location() != time.UTC {
		t.Fatalf("NextRunAt location = %s, want UTC", got.Location())
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
