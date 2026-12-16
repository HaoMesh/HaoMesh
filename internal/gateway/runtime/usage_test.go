package runtime

import (
	"testing"
	"time"
)

func TestUsageTrackerDeltasAndRate(t *testing.T) {
	tracker := NewUsageTracker()
	now := time.Unix(1000, 0)
	tracker.now = func() time.Time { return now }

	first := []Connection{{
		ID: "c1", Upload: 100, Download: 200,
		Metadata: struct {
			InboundUser string `json:"inboundUser"`
			InboundName string `json:"inboundName"`
		}{InboundUser: "pool-user"},
	}}
	deltas, violations, _ := tracker.Observe(first, 0)
	if len(deltas) != 1 || deltas[0].UploadBytes != 100 || deltas[0].DownloadBytes != 200 || deltas[0].NewConnections != 1 {
		t.Fatalf("first deltas = %+v", deltas)
	}
	if len(violations) != 0 {
		t.Fatalf("first violations = %v", violations)
	}

	now = now.Add(time.Second)
	first[0].Upload = 300
	first[0].Download = 500
	deltas, violations, _ = tracker.Observe(first, 100)
	if len(deltas) != 1 || deltas[0].UploadBytes != 200 || deltas[0].DownloadBytes != 300 {
		t.Fatalf("second deltas = %+v", deltas)
	}
	if len(violations) != 1 || violations[0] != "c1" {
		t.Fatalf("rate violations = %v", violations)
	}

	now = now.Add(time.Second)
	deltas, _, _ = tracker.Observe(nil, 0)
	if len(deltas) != 0 {
		t.Fatalf("closed connection produced deltas: %+v", deltas)
	}
	if tracker.conns["c1"].username != "" {
		t.Fatal("closed connection baseline was retained")
	}
}

func TestUsageTrackerReset(t *testing.T) {
	tracker := NewUsageTracker()
	tracker.Observe([]Connection{{ID: "c1", Upload: 1}}, 0)
	tracker.Reset()
	deltas, _, _ := tracker.Observe([]Connection{{ID: "c1", Upload: 10}}, 0)
	if len(deltas) != 1 || deltas[0].UploadBytes != 10 {
		t.Fatalf("after reset deltas = %+v", deltas)
	}
}
