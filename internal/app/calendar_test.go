package app

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestCalendarWeek(t *testing.T) {
	e := newEnv(t) // Tuesday 6 October 2026, 09:59
	e.s.closeDays(e.now)
	stretch, _ := e.s.QuickAdd("Stretch *daily")
	e.s.QuickAdd("Gym *thu")
	essay, _ := e.s.QuickAdd("Essay tomorrow")
	e.s.QuickAdd("Call 8am") // earlier today: overdue
	e.s.CompleteTask(stretch.ID)
	if err := e.s.AddManualEntry(essay.ID, e.now.Add(-2*time.Hour), 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	state := map[CalState]string{CalDone: "done", CalMissed: "missed", CalOverdue: "overdue", CalUpcoming: "upcoming"}
	days := func(w *CalWeek) string {
		var out []string
		for _, x := range w.Tasks {
			out = append(out, fmt.Sprintf("%s %s %s", x.Day.Format("Mon"), x.Title, state[x.State]))
		}
		sort.Strings(out)
		return strings.Join(out, "\n")
	}

	w, err := e.s.CalendarWeek(e.now)
	if err != nil {
		t.Fatal(err)
	}
	if w.Start.Weekday() != time.Monday || w.Start.Day() != 5 {
		t.Fatalf("week starts %v", w.Start)
	}
	want := `Fri Stretch upcoming
Sat Stretch upcoming
Sun Stretch upcoming
Thu Gym upcoming
Thu Stretch upcoming
Tue Call overdue
Tue Stretch done
Wed Essay upcoming
Wed Stretch upcoming`
	if got := days(w); got != want {
		t.Fatalf("this week\n%s\nwant\n%s", got, want)
	}
	if len(w.Focus) != 1 || w.TaskTitles[w.Focus[0].TaskID] != "Essay" {
		t.Fatalf("focus %+v", w.Focus)
	}

	// On Friday the days before are what happened.
	e.now = e.now.AddDate(0, 0, 3)
	e.s.closeDays(e.now)
	w, _ = e.s.CalendarWeek(e.now)
	want = `Fri Stretch upcoming
Sat Stretch upcoming
Sun Stretch upcoming
Thu Gym missed
Thu Stretch missed
Tue Call missed
Tue Stretch done
Wed Essay missed
Wed Stretch missed`
	if got := days(w); got != want {
		t.Fatalf("on Friday\n%s\nwant\n%s", got, want)
	}
	// Next week: only what is planned.
	w, _ = e.s.CalendarWeek(e.now.AddDate(0, 0, 7))
	if n := len(w.Tasks); n != 8 || len(w.Focus) != 0 { // Stretch every day, Gym on Thursday
		t.Fatalf("next week has %d tasks, %d focus entries", n, len(w.Focus))
	}
}
