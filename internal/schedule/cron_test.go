package schedule

import (
	"testing"
	"time"
)

func TestCronNext(t *testing.T) {
	base := time.Date(2026, 12, 18, 10, 30, 0, 0, time.UTC)
	next, err := NextCron("*/15 * * * *", base)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 18, 10, 45, 0, 0, time.UTC); !next.Equal(want) {
		t.Fatalf("next = %v, want %v", next, want)
	}
	next, err = NextCron("0 3 * * 1", base)
	if err != nil {
		t.Fatal(err)
	}
	if next.Weekday() != time.Monday || next.Hour() != 3 || next.Minute() != 0 {
		t.Fatalf("weekly next = %v", next)
	}
	next, err = NextCron("0 0 1 1 *", base)
	if err != nil {
		t.Fatal(err)
	}
	if next.Month() != time.January || next.Day() != 1 {
		t.Fatalf("yearly next = %v", next)
	}
}

func TestCronParseErrors(t *testing.T) {
	for _, spec := range []string{"* * * *", "61 * * * *", "* 24 * * *", "*/0 * * * *", "bad"} {
		if _, err := NextCron(spec, time.Now()); err == nil {
			t.Fatalf("NextCron(%q) succeeded, want error", spec)
		}
	}
	if !Valid("0 3 * * 1-5") {
		t.Fatal("Valid weekday range = false")
	}
	if Valid("nope") {
		t.Fatal("Valid(nope) = true")
	}
}
