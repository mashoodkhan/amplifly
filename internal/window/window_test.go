package window

import (
	"testing"
	"time"
)

func TestWeeklyThursdayToWednesday(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	// Friday Nov 27 2026, 9 AM
	w := Weekly(time.Date(2026, 11, 27, 9, 0, 0, 0, loc), loc)
	if got := w.Start.Format("Mon Jan 2 15:04"); got != "Thu Nov 19 00:00" {
		t.Fatalf("start = %s", got)
	}
	if got := w.End.Format("Mon Jan 2 15:04"); got != "Thu Nov 26 00:00" {
		t.Fatalf("end = %s", got)
	}
	if Label(w) != "Nov 19 – Nov 25" {
		t.Fatalf("label = %s", Label(w))
	}
	// Any time until next Friday maps to the same window
	w2 := Weekly(time.Date(2026, 12, 3, 23, 0, 0, 0, loc), loc)
	if w2.Key != w.Key {
		t.Fatalf("Thursday should still map to last Friday's window: %s vs %s", w2.Key, w.Key)
	}
	// Next Friday starts exactly where this one ended: no gaps, no overlap
	w3 := Weekly(time.Date(2026, 12, 4, 9, 0, 0, 0, loc), loc)
	if !w3.Start.Equal(w.End) {
		t.Fatalf("windows not contiguous: %v vs %v", w3.Start, w.End)
	}
}

func TestDueForWeekly(t *testing.T) {
	loc, _ := time.LoadLocation("America/New_York")
	none := func(string) bool { return false }
	done := func(string) bool { return true }
	if _, due := DueForWeekly(time.Date(2026, 11, 27, 8, 59, 0, 0, loc), loc, 9, none); due {
		t.Fatal("should not be due before send hour")
	}
	if _, due := DueForWeekly(time.Date(2026, 11, 27, 9, 0, 0, 0, loc), loc, 9, none); !due {
		t.Fatal("should be due at send hour")
	}
	if _, due := DueForWeekly(time.Date(2026, 11, 28, 14, 0, 0, 0, loc), loc, 9, none); !due {
		t.Fatal("Saturday retry should be allowed")
	}
	if _, due := DueForWeekly(time.Date(2026, 11, 30, 10, 0, 0, 0, loc), loc, 9, none); due {
		t.Fatal("Monday should wait for next Friday")
	}
	if _, due := DueForWeekly(time.Date(2026, 11, 27, 10, 0, 0, 0, loc), loc, 9, done); due {
		t.Fatal("already generated")
	}
}

func TestSignupWindowSkipsLastDay(t *testing.T) {
	loc := time.UTC
	w := Signup(time.Date(2026, 11, 29, 18, 0, 0, 0, loc), loc)
	if w.End.Format("Jan 2") != "Nov 28" || w.Start.Format("Jan 2") != "Nov 21" || !w.Partial {
		t.Fatalf("signup window = %v – %v partial=%v", w.Start, w.End, w.Partial)
	}
}

func TestMidweek(t *testing.T) {
	ist, _ := time.LoadLocation("Asia/Kolkata")
	// Tue Dec 1 2026, 10:00 IST
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, ist)
	w := Midweek(now, ist)
	if w.Start.Format("Mon Jan 2 15:04") != "Thu Nov 26 00:00" || w.End.Format("Mon Jan 2 15:04") != "Tue Dec 1 00:00" {
		t.Fatalf("window %v – %v", w.Start, w.End)
	}
	// Friday's report window starts on the same Thursday.
	if fri := Weekly(time.Date(2026, 12, 4, 9, 0, 0, 0, ist), ist); !fri.Start.Equal(w.Start) {
		t.Fatalf("midweek start %v != Friday window start %v", w.Start, fri.Start)
	}
	never := func(string) bool { return false }
	if _, due := DueForMidweek(time.Date(2026, 12, 1, 8, 59, 0, 0, ist), ist, 9, never); due {
		t.Error("due before send hour")
	}
	if _, due := DueForMidweek(time.Date(2026, 12, 1, 9, 0, 0, 0, ist), ist, 9, never); !due {
		t.Error("not due at 9:00 Tuesday")
	}
	if _, due := DueForMidweek(time.Date(2026, 12, 2, 18, 0, 0, 0, ist), ist, 9, never); !due {
		t.Error("Wednesday retry not allowed")
	}
	if _, due := DueForMidweek(time.Date(2026, 12, 3, 9, 0, 0, 0, ist), ist, 9, never); due {
		t.Error("due on Thursday")
	}
	if _, due := DueForMidweek(now, ist, 9, func(string) bool { return true }); due {
		t.Error("due again after it was made")
	}
}
