package ingest

import (
	"testing"
	"time"
)

func TestSourceDueWithCron(t *testing.T) {
	last := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	before := time.Date(2026, 12, 18, 10, 10, 0, 0, time.UTC)
	after := time.Date(2026, 12, 18, 10, 16, 0, 0, time.UTC)
	if sourceDueWithCron(&last, 3600, 0, &last, before, 0.5, "*/15 * * * *") {
		t.Fatal("cron due before next fire")
	}
	if !sourceDueWithCron(&last, 3600, 0, &last, after, 0.5, "*/15 * * * *") {
		t.Fatal("cron not due after next fire")
	}
	if sourceDueWithCron(nil, 3600, 0, nil, after, 0.5, "*/15 * * * *") != true {
		t.Fatal("never-fetched cron source should be due")
	}
}
