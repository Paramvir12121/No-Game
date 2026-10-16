package app

import (
	"sort"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/schedule"
)

// drawnOn returns the start–end of each block the calendar draws on day.
func drawnOn(e *env, day time.Time) []string {
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.Local)
	var out []string
	for _, sc := range e.s.CalendarSchedules() {
		for _, w := range schedule.Drawn(sc, from, from.AddDate(0, 0, 1)) {
			s := w.Start.Format("15:04") + "–" + w.End.Format("15:04")
			if w.Skipped {
				s += " skipped"
			}
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func eq(a []string, b ...string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Deleting or changing a schedule leaves the calendar's past days as they
// were; only what is to come changes.
func TestPastDaysKeepTheirBlocks(t *testing.T) {
	e := newEnv(t) // Tuesday 6 Oct, 09:59
	g := e.games(t)
	mk := func(title string) model.Schedule {
		sc, err := e.s.SaveSchedule(model.Schedule{Title: title, DaysMask: model.AllDays, StartMin: 600, EndMin: 720, BlockListID: g.ID, Enabled: true}, "")
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}
	a := mk("A")
	wed, thu, sat := e.now.AddDate(0, 0, 1), e.now.AddDate(0, 0, 2), e.now.AddDate(0, 0, 4)

	// Thursday 13:00: A moves to the afternoon.
	e.now = time.Date(2026, 10, 8, 13, 0, 0, 0, time.Local)
	a.StartMin, a.EndMin = 14*60, 16*60
	a, err := e.s.SaveSchedule(a, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := drawnOn(e, wed); !eq(got, "10:00–12:00") {
		t.Fatalf("Wednesday after the edit: %v", got)
	}
	if got := drawnOn(e, thu); !eq(got, "10:00–12:00", "14:00–16:00") {
		t.Fatalf("Thursday after the edit: %v", got)
	}
	if got := drawnOn(e, sat); !eq(got, "14:00–16:00") {
		t.Fatalf("Saturday after the edit: %v", got)
	}
	if n := len(e.s.Schedules()); n != 1 || e.s.Schedules()[0].ID != a.ID {
		t.Fatalf("the edit keeps one schedule in use, with its id: %+v", e.s.Schedules())
	}
	// A new title isn't a change of times: nothing more is kept.
	a.Title = "A2"
	if a, err = e.s.SaveSchedule(a, ""); err != nil {
		t.Fatal(err)
	}
	if n := len(e.s.CalendarSchedules()); n != 2 {
		t.Fatalf("%d versions after renaming", n)
	}

	// Friday 15:00, during the block: deleting it ends it now.
	e.now = time.Date(2026, 10, 9, 15, 0, 0, 0, time.Local)
	if !e.s.activeSchedule(a.ID) {
		t.Fatal("A should be blocking")
	}
	if err := e.s.DeleteSchedule(a.ID, ""); err != nil {
		t.Fatal(err)
	}
	if len(e.s.Schedules()) != 0 || !e.s.Policy().Empty() {
		t.Fatal("a deleted schedule doesn't block")
	}
	if got := drawnOn(e, wed); !eq(got, "10:00–12:00") {
		t.Fatalf("Wednesday after deleting: %v", got)
	}
	if got := drawnOn(e, e.now); !eq(got, "14:00–15:00") {
		t.Fatalf("Friday after deleting: %v", got)
	}
	if got := drawnOn(e, sat); len(got) != 0 {
		t.Fatalf("Saturday after deleting: %v", got)
	}

	// One that was never on goes for good.
	b := mk("B")
	if err := e.s.DeleteSchedule(b.ID, ""); err != nil {
		t.Fatal(err)
	}
	for _, sc := range e.s.CalendarSchedules() {
		if sc.ID == b.ID {
			t.Fatal("a schedule never on leaves nothing behind")
		}
	}
}

// "Skip today" on a block that is on ends it there on the calendar; one
// skipped before it starts is gone, and one skipped after it ended stays.
func TestSkipTodayOnTheCalendar(t *testing.T) {
	e := newEnv(t) // 09:59
	g := e.games(t)
	mk := func(title string, from, to int) model.Schedule {
		sc, err := e.s.SaveSchedule(model.Schedule{Title: title, DaysMask: model.AllDays, StartMin: from, EndMin: to, BlockListID: g.ID, Enabled: true}, "")
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}
	early := mk("Early", 8*60, 9*60)
	mid := mk("Mid", 9*60+30, 11*60)
	late := mk("Late", 14*60, 15*60)
	e.now = e.now.Add(16 * time.Minute) // 10:15
	for _, sc := range []model.Schedule{early, mid, late} {
		if err := e.s.SkipScheduleToday(sc.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	if !e.s.Policy().Empty() {
		t.Fatal("the skipped block no longer blocks")
	}
	// Early was made at 09:59, after it ended: it was never on today.
	if got := drawnOn(e, e.now); !eq(got, "09:59–10:15 skipped") {
		t.Fatalf("today: %v", got)
	}
	// Tomorrow all three are back.
	if got := drawnOn(e, e.now.AddDate(0, 0, 1)); len(got) != 3 {
		t.Fatalf("tomorrow: %v", got)
	}
	// A second skip changes nothing.
	if err := e.s.SkipScheduleToday(mid.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := drawnOn(e, e.now); !eq(got, "09:59–10:15 skipped") {
		t.Fatalf("today after skipping again: %v", got)
	}
}

// A block skipped after it ended that day keeps its full length.
func TestSkipAfterTheBlockEnded(t *testing.T) {
	e := newEnv(t)
	g := e.games(t)
	sc, err := e.s.SaveSchedule(model.Schedule{Title: "Morning", DaysMask: model.AllDays, StartMin: 10 * 60, EndMin: 11 * 60, BlockListID: g.ID, Enabled: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(3 * time.Hour) // 12:59
	if err := e.s.SkipScheduleToday(sc.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := drawnOn(e, e.now); !eq(got, "10:00–11:00") {
		t.Fatalf("today: %v", got)
	}
	if got := drawnOn(e, e.now.AddDate(0, 0, 1)); !eq(got, "10:00–11:00") {
		t.Fatalf("tomorrow: %v", got)
	}
}
