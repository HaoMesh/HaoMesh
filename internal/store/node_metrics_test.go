package store

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestApplyNodeMetrics(t *testing.T) {
	var n Node
	applyNodeMetrics(
		&n,
		pgtype.Int4{Int32: 128, Valid: true},
		pgtype.Int4{Int32: 2, Valid: true},
		"JP",
		"203.0.113.7",
		pgtype.Int8{Int64: 48_000_000, Valid: true},
		"granted",
	)
	if n.LastLatencyMS == nil || *n.LastLatencyMS != 128 {
		t.Fatalf("latency = %v, want 128", n.LastLatencyMS)
	}
	if n.LastProbeLevel == nil || *n.LastProbeLevel != 2 {
		t.Fatalf("probe level = %v, want 2", n.LastProbeLevel)
	}
	if n.LastCountry != "JP" || n.LastExitIP != "203.0.113.7" {
		t.Fatalf("exit = %q/%q, want JP/203.0.113.7", n.LastCountry, n.LastExitIP)
	}
	if n.LastThroughputBPS == nil || *n.LastThroughputBPS != 48_000_000 {
		t.Fatalf("throughput = %v, want 48000000", n.LastThroughputBPS)
	}
	if n.LastUnlockStatus != "granted" {
		t.Fatalf("unlock = %q, want granted", n.LastUnlockStatus)
	}
}

func TestApplyNodeMetricsNulls(t *testing.T) {
	var n Node
	applyNodeMetrics(
		&n,
		pgtype.Int4{},
		pgtype.Int4{},
		"",
		"",
		pgtype.Int8{},
		"",
	)
	if n.LastLatencyMS != nil || n.LastProbeLevel != nil || n.LastThroughputBPS != nil {
		t.Fatalf("null metrics should stay nil: %+v", n)
	}
	if n.LastCountry != "" || n.LastExitIP != "" || n.LastUnlockStatus != "" {
		t.Fatalf("empty metrics should stay empty: %+v", n)
	}
}
