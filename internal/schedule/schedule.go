// Package schedule decides when a weekly schedule is active. It is pure:
// no database, no OS calls.
//
// A window belongs to the day it starts on. "Tuesday 22:00–02:00" is active
// from Tuesday 22:00 until Wednesday 02:00, so at Wednesday 01:00 the
// Tuesday occurrence is the one that matters. (No-Game-Python checked the
// current weekday and a plain start <= now <= end, so overnight windows never
// fired.)
package schedule

import (
	"time"

	"nogame/internal/model"
)

const dateLayout = "2006-01-02"

// Window is one concrete occurrence of a schedule.
type Window struct {
	Start, End time.Time
}

// Contains reports whether t is inside [Start, End).
func (w Window) Contains(t time.Time) bool { return !t.Before(w.Start) && t.Before(w.End) }

// Occurrence returns the window that starts on the calendar day of `day`
// (in day's location), and false if the schedule does not run that day.
func Occurrence(s model.Schedule, day time.Time) (Window, bool) {
	y, m, d := day.Date()
	loc := day.Location()
	// Noon, not midnight: where DST starts at midnight (e.g. Chile) that
	// day has no 00:00, and time.Date would give 23:00 the day before.
	date := time.Date(y, m, d, 12, 0, 0, 0, loc)
	if !s.HasDay(date.Weekday()) {
		return Window{}, false
	}
	ds := date.Format(dateLayout)
	if s.ValidFrom != "" && ds < s.ValidFrom {
		return Window{}, false
	}
	if s.ValidUntil != "" && ds > s.ValidUntil {
		return Window{}, false
	}
	for _, ex := range s.Exceptions {
		if ex == ds {
			return Window{}, false
		}
	}
	// time.Date normalizes wall-clock times, so DST gaps and overlaps are
	// handled the way Go does for any local time.
	start := time.Date(y, m, d, s.StartMin/60, s.StartMin%60, 0, 0, loc)
	endDay := d
	if s.EndMin <= s.StartMin {
		endDay++ // overnight, or a full 24 hours when equal
	}
	end := time.Date(y, m, endDay, s.EndMin/60, s.EndMin%60, 0, 0, loc)
	if !end.After(start) {
		return Window{}, false
	}
	return Window{start, end}, true
}

// ActiveWindow returns the occurrence containing t, if any. Disabled
// schedules are never active.
func ActiveWindow(s model.Schedule, t time.Time) (Window, bool) {
	if !s.Enabled || s.DaysMask == 0 {
		return Window{}, false
	}
	// Today's occurrence, then yesterday's (which may run past midnight).
	for _, back := range []int{0, 1} {
		y, m, d := t.Date()
		day := time.Date(y, m, d-back, 12, 0, 0, 0, t.Location())
		if w, ok := Occurrence(s, day); ok && w.Contains(t) {
			return w, true
		}
	}
	return Window{}, false
}

// IsActive reports whether the schedule is active at t.
func IsActive(s model.Schedule, t time.Time) bool {
	_, ok := ActiveWindow(s, t)
	return ok
}

// NextChange returns the first window boundary strictly after t, looking up
// to 8 days ahead. ok is false when the schedule never changes state.
func NextChange(s model.Schedule, t time.Time) (time.Time, bool) {
	if !s.Enabled || s.DaysMask == 0 {
		return time.Time{}, false
	}
	var best time.Time
	y, m, d := t.Date()
	for off := -1; off <= 8; off++ {
		day := time.Date(y, m, d+off, 12, 0, 0, 0, t.Location())
		w, ok := Occurrence(s, day)
		if !ok {
			continue
		}
		for _, b := range []time.Time{w.Start, w.End} {
			if b.After(t) && (best.IsZero() || b.Before(best)) {
				best = b
			}
		}
	}
	return best, !best.IsZero()
}

// Windows returns the occurrences that overlap [from, to), used to draw the
// week view and to compute scheduled minutes.
func Windows(s model.Schedule, from, to time.Time) []Window {
	if !s.Enabled || s.DaysMask == 0 {
		return nil
	}
	var out []Window
	y, m, d := from.Date()
	for off := -1; ; off++ {
		day := time.Date(y, m, d+off, 12, 0, 0, 0, from.Location())
		if !day.Add(-12 * time.Hour).Before(to) {
			break
		}
		if w, ok := Occurrence(s, day); ok && w.End.After(from) && w.Start.Before(to) {
			out = append(out, w)
		}
	}
	return out
}

// Shown is an occurrence as the calendar draws it.
type Shown struct {
	Window
	// Skipped is set when "Skip today" was used while it was on: it ends
	// at End, the moment of the skip.
	Skipped bool
}

// Drawn returns the occurrences of s the calendar draws in [from, to).
// Unlike Windows, it keeps a day skipped with "Skip today" after its block
// started: the block ends at the skip, and one skipped after its end stays
// as it was. A day skipped before the start, or typed in as a skip, has
// nothing. Each occurrence is cut to the time the schedule was in use,
// [ShownFrom, EndedAt).
func Drawn(s model.Schedule, from, to time.Time) []Shown {
	var out []Shown
	for _, w := range Windows(Unskipped(s), from, to) {
		sh := Shown{Window: w}
		if at, ok := s.SkippedAt[w.Start.Format(dateLayout)]; ok && at.Before(w.End) {
			if !at.After(w.Start) {
				continue
			}
			sh.End, sh.Skipped = at, true
		}
		if !s.ShownFrom.IsZero() && sh.Start.Before(s.ShownFrom) {
			sh.Start = s.ShownFrom
		}
		if !s.EndedAt.IsZero() && sh.End.After(s.EndedAt) {
			sh.End, sh.Skipped = s.EndedAt, false
		}
		if sh.End.After(sh.Start) {
			out = append(out, sh)
		}
	}
	return out
}

// Unskipped is s without its "Skip today" skips (the days typed in as
// skips stay skipped): what it would block had it not been skipped.
func Unskipped(s model.Schedule) model.Schedule {
	whole := s
	whole.Exceptions = nil
	for _, d := range s.Exceptions {
		if _, ok := s.SkippedAt[d]; !ok {
			whole.Exceptions = append(whole.Exceptions, d)
		}
	}
	return whole
}

// FormatMin renders minutes from midnight as HH:MM.
func FormatMin(m int) string {
	return time.Date(2000, 1, 1, m/60, m%60, 0, 0, time.UTC).Format("15:04")
}

// ParseHHMM parses "H:MM" / "HH:MM" / "HH:MM:SS" into minutes from midnight.
func ParseHHMM(s string) (int, bool) {
	for _, layout := range []string{"15:04:05", "15:04", "3:04PM", "3:04pm", "3PM", "3pm"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Hour()*60 + t.Minute(), true
		}
	}
	return 0, false
}
