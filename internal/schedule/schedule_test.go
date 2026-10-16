package schedule

import (
	"testing"
	"time"

	"nogame/internal/model"
)

func day(mask ...time.Weekday) uint8 {
	var m uint8
	for _, d := range mask {
		m |= 1 << uint(d)
	}
	return m
}

func at(t *testing.T, loc *time.Location, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestActive(t *testing.T) {
	utc := time.UTC
	// 2026-10-06 is a Tuesday.
	day10to12 := model.Schedule{Enabled: true, DaysMask: day(time.Tuesday), StartMin: 10 * 60, EndMin: 12 * 60}
	night := model.Schedule{Enabled: true, DaysMask: day(time.Tuesday), StartMin: 22 * 60, EndMin: 2 * 60}
	allDay := model.Schedule{Enabled: true, DaysMask: day(time.Tuesday), StartMin: 0, EndMin: 0}

	cases := []struct {
		name string
		s    model.Schedule
		t    string
		want bool
	}{
		{"inside", day10to12, "2026-10-06 10:30", true},
		{"start inclusive", day10to12, "2026-10-06 10:00", true},
		{"end exclusive", day10to12, "2026-10-06 12:00", false},
		{"wrong day", day10to12, "2026-10-07 10:30", false},
		{"overnight before midnight", night, "2026-10-06 23:00", true},
		// The Python version missed this one; the old Go port checked Wednesday here.
		{"overnight after midnight belongs to Tuesday", night, "2026-10-07 01:00", true},
		{"overnight ends", night, "2026-10-07 02:00", false},
		{"overnight not on Monday night", night, "2026-10-06 01:00", false},
		{"equal start/end is 24h", allDay, "2026-10-06 23:59", true},
		{"24h ends next midnight", allDay, "2026-10-07 00:00", false},
		{"disabled", model.Schedule{DaysMask: model.AllDays, StartMin: 0, EndMin: 0}, "2026-10-06 10:00", false},
	}
	for _, c := range cases {
		if got := IsActive(c.s, at(t, utc, c.t)); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestValidRangeAndExceptions(t *testing.T) {
	s := model.Schedule{Enabled: true, DaysMask: model.AllDays, StartMin: 9 * 60, EndMin: 17 * 60,
		ValidFrom: "2026-10-05", ValidUntil: "2026-10-09", Exceptions: []string{"2026-10-07"}}
	for d, want := range map[string]bool{
		"2026-10-04 10:00": false, "2026-10-05 10:00": true, "2026-10-07 10:00": false,
		"2026-10-09 10:00": true, "2026-10-10 10:00": false,
	} {
		if got := IsActive(s, at(t, time.UTC, d)); got != want {
			t.Errorf("%s: got %v want %v", d, got, want)
		}
	}
	// An exception on the start day also cancels the part after midnight.
	n := model.Schedule{Enabled: true, DaysMask: model.AllDays, StartMin: 22 * 60, EndMin: 2 * 60, Exceptions: []string{"2026-10-06"}}
	if IsActive(n, at(t, time.UTC, "2026-10-07 01:00")) {
		t.Error("exception on start day must cancel the whole occurrence")
	}
}

func TestDST(t *testing.T) {
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Skip("tzdata not available")
	}
	// Spring forward 2026-03-08 02:00 → 03:00. A 01:00–04:00 window is 2 real hours.
	s := model.Schedule{Enabled: true, DaysMask: model.AllDays, StartMin: 60, EndMin: 4 * 60}
	w, ok := Occurrence(s, at(t, loc, "2026-03-08 12:00"))
	if !ok || w.End.Sub(w.Start) != 2*time.Hour {
		t.Fatalf("spring forward window = %v (%v)", w.End.Sub(w.Start), ok)
	}
	// Fall back 2026-11-01: 01:00–04:00 is 4 real hours, and active at 03:30.
	w, _ = Occurrence(s, at(t, loc, "2026-11-01 12:00"))
	if w.End.Sub(w.Start) != 4*time.Hour {
		t.Fatalf("fall back window = %v", w.End.Sub(w.Start))
	}
	if !IsActive(s, at(t, loc, "2026-11-01 03:30")) {
		t.Fatal("should be active during fall-back window")
	}
}

func TestNextChange(t *testing.T) {
	s := model.Schedule{Enabled: true, DaysMask: day(time.Tuesday), StartMin: 22 * 60, EndMin: 2 * 60}
	next, ok := NextChange(s, at(t, time.UTC, "2026-10-06 12:00"))
	if !ok || !next.Equal(at(t, time.UTC, "2026-10-06 22:00")) {
		t.Fatalf("next start = %v", next)
	}
	next, _ = NextChange(s, at(t, time.UTC, "2026-10-07 01:00"))
	if !next.Equal(at(t, time.UTC, "2026-10-07 02:00")) {
		t.Fatalf("next end = %v", next)
	}
	next, _ = NextChange(s, at(t, time.UTC, "2026-10-07 03:00"))
	if !next.Equal(at(t, time.UTC, "2026-10-13 22:00")) {
		t.Fatalf("next week = %v", next)
	}
}

func TestWindowsAndParse(t *testing.T) {
	s := model.Schedule{Enabled: true, DaysMask: model.AllDays, StartMin: 22 * 60, EndMin: 2 * 60}
	from := at(t, time.UTC, "2026-10-05 00:00")
	ws := Windows(s, from, from.AddDate(0, 0, 7))
	// Sunday-night occurrence spills into Monday 00:00–02:00, plus 7 own nights.
	if len(ws) != 8 {
		t.Fatalf("got %d windows", len(ws))
	}
	for in, want := range map[string]int{"9:30": 570, "21:05": 1265, "07:00:00": 420, "9pm": 1260} {
		if got, ok := ParseHHMM(in); !ok || got != want {
			t.Errorf("ParseHHMM(%q) = %d,%v", in, got, ok)
		}
	}
	if FormatMin(1265) != "21:05" {
		t.Error("FormatMin")
	}
}

// Where DST starts at midnight, that day has no 00:00: the schedule still
// runs on its own day, not the one before.
func TestOccurrenceWhereMidnightIsSkipped(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip("no time zone data")
	}
	day := time.Date(2026, 9, 6, 15, 0, 0, 0, loc) // a Sunday; clocks went 00:00 → 01:00
	sc := model.Schedule{DaysMask: 1 << uint(time.Sunday), StartMin: 9 * 60, EndMin: 10 * 60, Enabled: true}
	w, ok := Occurrence(sc, day)
	if !ok || w.Start.Day() != 6 || w.Start.Hour() != 9 {
		t.Fatalf("a Sunday block on the DST Sunday: %v %v", w, ok)
	}
	sc.Exceptions = []string{"2026-09-06"}
	if _, ok := Occurrence(sc, day); ok {
		t.Fatal("skipping that date must skip it")
	}
}

// The calendar keeps a day skipped once its block was on: it ends at the
// skip, and one skipped after its end stays whole. A day skipped before
// the start, or typed in, has nothing. History cuts it to its time in use.
func TestDrawn(t *testing.T) {
	loc := time.Local
	s := model.Schedule{DaysMask: model.AllDays, StartMin: 10 * 60, EndMin: 12 * 60, Enabled: true,
		Exceptions: []string{"2026-10-12", "2026-10-13", "2026-10-14", "2026-10-15"},
		SkippedAt: map[string]time.Time{
			"2026-10-12": at(t, loc, "2026-10-12 09:30"), // before the start
			"2026-10-13": at(t, loc, "2026-10-13 11:15"), // while it was on
			"2026-10-14": at(t, loc, "2026-10-14 18:00"), // after its end
		}, // 15th: typed in, the whole day
	}
	got := map[string]Shown{}
	for _, w := range Drawn(s, at(t, loc, "2026-10-12 00:00"), at(t, loc, "2026-10-17 00:00")) {
		got[w.Start.Format(dateLayout)] = w
	}
	if _, ok := got["2026-10-12"]; ok {
		t.Error("skipped before the start: no block")
	}
	if w := got["2026-10-13"]; !w.Skipped || w.End.Format("15:04") != "11:15" || w.Start.Format("15:04") != "10:00" {
		t.Errorf("skipped while on: %+v", w)
	}
	if w := got["2026-10-14"]; w.Skipped || w.End.Format("15:04") != "12:00" {
		t.Errorf("skipped after the end: %+v", w)
	}
	if _, ok := got["2026-10-15"]; ok {
		t.Error("a typed-in skip: no block")
	}
	if w, ok := got["2026-10-16"]; !ok || w.Skipped {
		t.Errorf("an ordinary day: %+v", w)
	}

	// Made on the 13th at 11:00 and deleted on the 16th at 10:30.
	s.ShownFrom, s.EndedAt = at(t, loc, "2026-10-13 11:00"), at(t, loc, "2026-10-16 10:30")
	got = map[string]Shown{}
	for _, w := range Drawn(s, at(t, loc, "2026-10-12 00:00"), at(t, loc, "2026-10-19 00:00")) {
		got[w.Start.Format(dateLayout)] = w
	}
	if len(got) != 3 { // the 13th, 14th and 16th
		t.Fatalf("drawn %v", got)
	}
	if w := got["2026-10-13"]; w.Start.Format("15:04") != "11:00" || !w.Skipped {
		t.Errorf("first day, from when it was made: %+v", w)
	}
	if w := got["2026-10-16"]; w.End.Format("15:04") != "10:30" || w.Skipped {
		t.Errorf("last day, until it was deleted: %+v", w)
	}
}
