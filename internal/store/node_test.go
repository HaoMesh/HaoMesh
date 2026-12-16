package store

import "testing"

func TestPrimaryNodeSource(t *testing.T) {
	paid := NodeSource{ID: "paid", Name: "Paid", Category: SourceCategoryPaidSubscription}
	wild := NodeSource{ID: "wild", Name: "Wild", Category: SourceCategoryWild}
	free := NodeSource{ID: "free", Name: "Free", Category: SourceCategoryPublicFree}

	if got := primaryNodeSource(nil); got != nil {
		t.Fatalf("empty sources primary = %+v, want nil", got)
	}

	t.Run("paid wins among active even when another active has a lower id", func(t *testing.T) {
		recent := wild
		recent.Active = true
		olderPaid := paid
		olderPaid.Active = true
		inactive := free
		got := primaryNodeSource([]NodeSource{recent, olderPaid, inactive})
		if got == nil || got.ID != "paid" {
			t.Fatalf("primary = %+v, want paid", got)
		}
	})

	t.Run("lowest source id wins when no active paid", func(t *testing.T) {
		// "free" sorts before "wild", so it wins regardless of list order or
		// recency. The stable tiebreak keeps the name key from flipping when
		// both sources are refreshed alternately.
		recent := wild
		recent.Active = true
		older := free
		older.Active = true
		inactivePaid := paid
		got := primaryNodeSource([]NodeSource{recent, older, inactivePaid})
		if got == nil || got.ID != "free" {
			t.Fatalf("primary = %+v, want free", got)
		}
	})

	t.Run("inactive paid wins when nothing is active", func(t *testing.T) {
		recentWild := wild
		olderPaid := paid
		got := primaryNodeSource([]NodeSource{recentWild, olderPaid})
		if got == nil || got.ID != "paid" {
			t.Fatalf("primary = %+v, want paid", got)
		}
	})

	t.Run("lowest source id wins when no paid exists", func(t *testing.T) {
		recentWild := wild
		olderFree := free
		got := primaryNodeSource([]NodeSource{recentWild, olderFree})
		if got == nil || got.ID != "free" {
			t.Fatalf("primary = %+v, want free", got)
		}
	})
}
