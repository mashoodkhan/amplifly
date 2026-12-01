// Package window computes the date ranges a report covers.
//
// Weekly reports go out on Friday and cover the previous Thursday 00:00 to
// Wednesday 23:59:59 in the user's timezone. That way the newest post in a
// report is at least ~33 hours old on Friday morning, so its numbers have
// mostly settled, and consecutive windows never overlap or leave gaps.
package window

import (
	"time"

	"amplifly/internal/model"
)

const keyLayout = "2006-01-02"

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// MostRecentFriday returns 00:00 of the latest Friday on or before t (in t's location).
func MostRecentFriday(t time.Time) time.Time {
	day := startOfDay(t)
	diff := (int(day.Weekday()) - int(time.Friday) + 7) % 7
	return day.AddDate(0, 0, -diff)
}

// Weekly returns the Thursday–Wednesday window reported on the Friday on or
// before now, in loc.
func Weekly(now time.Time, loc *time.Location) model.Window {
	friday := MostRecentFriday(now.In(loc))
	start := friday.AddDate(0, 0, -8) // previous-previous Thursday 00:00
	end := friday.AddDate(0, 0, -1)   // Thursday 00:00 (exclusive) => through Wednesday
	return model.Window{Start: start, End: end, Key: start.Format(keyLayout)}
}

// Signup returns the window for the instant first report after signup: the
// last 7 full days, ending at the start of yesterday so every post is at
// least 24h old. Marked Partial because some numbers may still grow.
func Signup(now time.Time, loc *time.Location) model.Window {
	end := startOfDay(now.In(loc)).AddDate(0, 0, -1)
	start := end.AddDate(0, 0, -7)
	return model.Window{Start: start, End: end, Key: "signup-" + start.Format(keyLayout), Partial: true}
}

// DueForWeekly reports whether a weekly report should run now for a user:
// it is Friday at or after sendHour local time (or a later day of the same
// week, as a retry), and the window has not been generated yet.
func DueForWeekly(now time.Time, loc *time.Location, sendHour int, alreadyDone func(key string) bool) (model.Window, bool) {
	local := now.In(loc)
	w := Weekly(local, loc)
	friday := MostRecentFriday(local)
	sendAt := friday.Add(time.Duration(sendHour) * time.Hour)
	if local.Before(sendAt) {
		return w, false
	}
	// Only retry through Sunday; after that, wait for next Friday.
	if local.Sub(friday) >= 3*24*time.Hour {
		return w, false
	}
	if alreadyDone(w.Key) {
		return w, false
	}
	return w, true
}

// Label is the human label shown on reports, e.g. "Nov 20 – Nov 26".
func Label(w model.Window) string {
	last := w.End.AddDate(0, 0, -1)
	return w.Start.Format("Jan 2") + " – " + last.Format("Jan 2")
}

// Midweek returns the window for the Tuesday check: this week's Thursday 00:00
// up to Tuesday 00:00 (Thu–Mon so far), in loc. It is the first five days of
// the window that Friday's report will cover.
func Midweek(now time.Time, loc *time.Location) model.Window {
	day := startOfDay(now.In(loc))
	diff := (int(day.Weekday()) - int(time.Tuesday) + 7) % 7
	tuesday := day.AddDate(0, 0, -diff)
	start := tuesday.AddDate(0, 0, -5)
	return model.Window{Start: start, End: tuesday, Key: "mid-" + start.Format(keyLayout)}
}

// DueForMidweek reports whether the Tuesday check should run now: Tuesday at or
// after sendHour local time, or Wednesday as a retry, and not yet generated.
func DueForMidweek(now time.Time, loc *time.Location, sendHour int, alreadyDone func(key string) bool) (model.Window, bool) {
	local := now.In(loc)
	w := Midweek(local, loc)
	sendAt := w.End.Add(time.Duration(sendHour) * time.Hour)
	if local.Before(sendAt) || local.Sub(w.End) >= 2*24*time.Hour || alreadyDone(w.Key) {
		return w, false
	}
	return w, true
}
