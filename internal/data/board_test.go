package data

import (
	"testing"
	"time"
)

func mustParseDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("parse date %q: %v", s, err)
	}
	return d
}

func TestBoardLookup_LatestOnOrBeforeDate(t *testing.T) {
	// Intentionally insert boards out of chronological order to verify sorting
	bl := NewBoardLookup([]Board[int]{
		{Date: mustParseDate(t, "2025-09-01"), Data: 300},
		{Date: mustParseDate(t, "2025-06-28"), Data: 100},
		{Date: mustParseDate(t, "2025-07-07"), Data: 200},
	})

	if got := bl.FirstDate(); !got.Equal(mustParseDate(t, "2025-06-28")) {
		t.Fatalf("FirstDate() = %s, want 2025-06-28", got.Format("2006-01-02"))
	}

	cases := []struct {
		name     string
		date     string
		wantNil  bool
		wantVal  int
		wantDate string
	}{
		{name: "before_first_board", date: "2025-06-27", wantNil: true},
		{name: "exact_first_board", date: "2025-06-28", wantVal: 100, wantDate: "2025-06-28"},
		{name: "between_first_and_second", date: "2025-07-06", wantVal: 100, wantDate: "2025-06-28"},
		{name: "exact_middle_board", date: "2025-07-07", wantVal: 200, wantDate: "2025-07-07"},
		{name: "between_second_and_third", date: "2025-08-31", wantVal: 200, wantDate: "2025-07-07"},
		{name: "exact_last_board", date: "2025-09-01", wantVal: 300, wantDate: "2025-09-01"},
		{name: "after_last_board", date: "2026-12-31", wantVal: 300, wantDate: "2025-09-01"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := mustParseDate(t, tc.date)
			got := bl.Lookup(d)
			gotWithDate, effDate := bl.LookupWithDate(d)

			if tc.wantNil {
				if got != nil || gotWithDate != nil || !effDate.IsZero() {
					t.Fatalf("Lookup(%s) = (%v, %v, %v), want nil", tc.date, got, gotWithDate, effDate)
				}
				return
			}

			if got == nil || *got != tc.wantVal {
				t.Fatalf("Lookup(%s) = %v, want %d", tc.date, got, tc.wantVal)
			}
			if gotWithDate == nil || *gotWithDate != tc.wantVal || effDate.Format("2006-01-02") != tc.wantDate {
				t.Fatalf("LookupWithDate(%s) = (%v, %s), want (%d, %s)",
					tc.date, gotWithDate, effDate.Format("2006-01-02"), tc.wantVal, tc.wantDate)
			}
		})
	}
}

func TestBoardLookup_Empty(t *testing.T) {
	bl := NewBoardLookup([]Board[string]{})
	if !bl.FirstDate().IsZero() {
		t.Fatalf("expected zero FirstDate for empty lookup")
	}
	if got := bl.Lookup(mustParseDate(t, "2025-07-01")); got != nil {
		t.Fatalf("expected nil lookup on empty BoardLookup, got %v", *got)
	}
}
