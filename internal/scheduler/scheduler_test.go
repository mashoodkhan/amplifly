package scheduler

import (
	"testing"
	"time"
)

func TestNextSlot(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 4, h, m, 0, 0, time.UTC) }
	cases := []struct{ now, want time.Time }{
		{at(3, 12), at(3, 30).Add(5 * time.Second)},
		{at(3, 30), at(4, 0).Add(5 * time.Second)},
		{at(3, 59), at(4, 0).Add(5 * time.Second)},
	}
	for _, c := range cases {
		if got := NextSlot(c.now, 30*time.Minute); !got.Equal(c.want) {
			t.Errorf("NextSlot(%v) = %v, want %v", c.now, got, c.want)
		}
	}
	// 9:00 in India (UTC+5:30) is 03:30 UTC: a slot lands exactly on it.
	ist := time.FixedZone("IST", 5*3600+1800)
	nine := time.Date(2026, 12, 4, 9, 0, 0, 0, ist)
	if s := NextSlot(nine.Add(-time.Minute), 30*time.Minute); s.Sub(nine) > 10*time.Second {
		t.Errorf("IST 9:00 slot is %v late", s.Sub(nine))
	}
}
