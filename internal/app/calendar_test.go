package app

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"nogame/internal/focus"
	"nogame/internal/stats"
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

// santiagoEnv runs a test in America/Santiago, where summer time starts at
// midnight: on Sunday 6 September 2026, 00:00 becomes 01:00.
func santiagoEnv(t *testing.T, now time.Time) *env {
	t.Helper()
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip(err)
	}
	old := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = old })
	e := newEnv(t)
	y, m, d := now.Date()
	h, mi, s := now.Clock()
	e.now = time.Date(y, m, d, h, mi, s, 0, loc)
	return e
}

// The week with the skipped midnight has seven days, each task on its
// own day.
func TestCalendarWhereMidnightIsSkipped(t *testing.T) {
	e := santiagoEnv(t, time.Date(2026, 8, 31, 8, 0, 0, 0, time.UTC)) // Monday
	e.s.closeDays(e.now)
	e.s.QuickAdd("Gym *sat")
	e.s.QuickAdd("Essay 2026-09-06") // due Sunday
	w, err := e.s.CalendarWeek(e.now)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range w.Tasks {
		got = append(got, x.Day.Format("Mon 2 15:04")+" "+x.Title)
	}
	if want := "Sat 5 00:00 Gym|Sun 6 01:00 Essay"; strings.Join(got, "|") != want {
		t.Fatalf("tasks %q, want %q", strings.Join(got, "|"), want)
	}
}

// Each day is closed once, the one with the skipped midnight too: a daily
// task not ticked has a "not done" entry for every day.
func TestCloseDaysWhereMidnightIsSkipped(t *testing.T) {
	e := santiagoEnv(t, time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC))
	e.s.closeDays(e.now)
	e.s.QuickAddDaily("Stretch")
	for d := 2; d <= 10; d++ { // just after each midnight, yesterday is closed
		e.now = time.Date(2026, 9, d, 2, 0, 30, 0, e.now.Location())
		if err := e.s.closeDays(e.now); err != nil {
			t.Fatal(err)
		}
	}
	log, _ := e.st.TaskLog("2026-09-01", "2026-09-09")
	var days []string
	for _, x := range log {
		days = append(days, x.Day)
	}
	sort.Strings(days)
	if got := strings.Join(days, " "); got != "2026-09-01 2026-09-02 2026-09-03 2026-09-04 2026-09-05 2026-09-06 2026-09-07 2026-09-08 2026-09-09" {
		t.Fatalf("history for %s", got)
	}
}

// "Add time" over time already recorded is refused with the time it
// overlaps; next to it is fine.
func TestAddTimeOverlapping(t *testing.T) {
	e := newEnv(t) // 09:59
	start := e.now.Add(-2 * time.Hour)
	if err := e.s.AddManualEntry(0, start, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	err := e.s.AddManualEntry(0, start.Add(20*time.Minute), 30*time.Minute)
	if err == nil || !strings.Contains(err.Error(), "07:59–08:29") {
		t.Fatalf("overlap: %v", err)
	}
	if err := e.s.AddManualEntry(0, start.Add(30*time.Minute), 30*time.Minute); err != nil {
		t.Fatalf("right after it: %v", err)
	}
	// The running manual timer and Pomodoro count as recorded.
	e.s.StartStopwatch(0)
	e.now = e.now.Add(10 * time.Minute)
	if err := e.s.AddManualEntry(0, e.now.Add(-5*time.Minute), 5*time.Minute); err == nil {
		t.Fatal("overlapping the running timer should be refused")
	}
	e.s.StopStopwatch()
	e.s.FocusStartNow(0)
	e.now = e.now.Add(10 * time.Minute)
	if err := e.s.AddManualEntry(0, e.now.Add(-5*time.Minute), 5*time.Minute); err == nil {
		t.Fatal("overlapping the running Pomodoro should be refused")
	}
}

// A manual timer left running while the computer sleeps doesn't count the
// sleep, whether it is stopped before or after the first heartbeat.
func TestStopwatchThroughSleep(t *testing.T) {
	for _, beatAfterWaking := range []bool{false, true} {
		e := newEnv(t)
		e.now = time.Date(2026, 10, 6, 22, 0, 0, 0, time.Local)
		e.s.StartStopwatch(0)
		e.now = e.now.Add(time.Minute)
		e.s.heartbeat(e.now) // asleep from 22:01 to 07:00
		e.now = time.Date(2026, 10, 7, 7, 0, 0, 0, time.Local)
		if beatAfterWaking {
			e.s.heartbeat(e.now)
			e.now = e.now.Add(time.Minute)
			e.s.heartbeat(e.now)
		}
		e.s.StopStopwatch()
		r, _ := e.s.Report(time.Date(2026, 10, 6, 0, 0, 0, 0, time.Local), time.Date(2026, 10, 8, 0, 0, 0, 0, time.Local))
		want := 60
		if beatAfterWaking {
			want = 120
		}
		if r.TotalFocusSec != want {
			t.Errorf("beat after waking %v: %d s of focus, want %d", beatAfterWaking, r.TotalFocusSec, want)
		}
	}
}

// The running manual timer shows the time worked, without the sleep it ran
// through: 10 minutes, a 3-hour sleep, then 5 minutes shows 15.
func TestStopwatchShowsTimeWithoutSleep(t *testing.T) {
	e := newEnv(t)
	e.s.StartStopwatch(0)
	for i := 0; i < 10; i++ {
		e.now = e.now.Add(time.Minute)
		e.s.heartbeat(e.now)
	}
	e.now = e.now.Add(3 * time.Hour)
	e.s.heartbeat(e.now)
	for i := 0; i < 5; i++ {
		e.now = e.now.Add(time.Minute)
		e.s.heartbeat(e.now)
	}
	sw, ok := e.s.Stopwatch()
	if shown := time.Duration(sw.Seconds)*time.Second + e.now.Sub(sw.Start); !ok || shown != 15*time.Minute {
		t.Fatalf("the timer shows %v, want 15m", shown)
	}
	e.s.StopStopwatch()
	r, _ := e.s.Report(e.now.AddDate(0, 0, -1), e.now.AddDate(0, 0, 1)) // days [yesterday, tomorrow)
	if r.TotalFocusSec != 15*60 {
		t.Fatalf("recorded %d s, want 900", r.TotalFocusSec)
	}
}

// A running manual timer is on the Calendar with its time so far.
func TestCalendarRunningTimer(t *testing.T) {
	e := newEnv(t)
	e.s.StartStopwatch(0)
	e.now = e.now.Add(time.Minute)
	e.s.heartbeat(e.now)
	e.now = e.now.Add(time.Minute)
	w, _ := e.s.CalendarWeek(e.now)
	if len(w.Focus) != 1 || w.Focus[0].Seconds != 120 || !w.Focus[0].End.Equal(e.now) {
		t.Fatalf("focus %+v", w.Focus)
	}
}

// A paused Pomodoro isn't focus time: the Calendar shows the stretches it
// ran, with a gap for the pause, and nothing more while it is paused.
func TestCalendarPausedPomodoro(t *testing.T) {
	e := newEnv(t)
	start := e.now
	e.s.FocusStart(0)
	e.now = e.now.Add(10 * time.Minute)
	e.s.FocusPause()
	e.now = e.now.Add(20 * time.Minute)
	w, _ := e.s.CalendarWeek(e.now)
	if len(w.Focus) != 1 || !w.Focus[0].Start.Equal(start) || !w.Focus[0].End.Equal(start.Add(10*time.Minute)) || w.Focus[0].Seconds != 600 {
		t.Fatalf("while paused: %+v", w.Focus)
	}
	e.s.FocusResume()
	resumed := e.now
	e.now = e.now.Add(5 * time.Minute)
	w, _ = e.s.CalendarWeek(e.now)
	if len(w.Focus) != 2 || !w.Focus[1].Start.Equal(resumed) || !w.Focus[1].End.Equal(e.now) || w.Focus[1].Seconds != 300 {
		t.Fatalf("running again: %+v", w.Focus)
	}
	r, _ := e.s.Report(stats.StartOfDay(e.now), stats.AddDays(stats.StartOfDay(e.now), 1))
	if r.TotalFocusSec != 900 {
		t.Fatalf("recorded %d s, want 900", r.TotalFocusSec)
	}
	if err := e.s.FocusStop("", ""); err != nil {
		t.Fatal(err)
	}
	w, _ = e.s.CalendarWeek(e.now)
	if len(w.Focus) != 2 || w.Focus[1].Seconds != 300 || !w.Focus[1].End.Equal(e.now) {
		t.Fatalf("stopped: %+v", w.Focus)
	}
}

// A phase whose state was lost after a pause keeps the stretch recorded at
// the pause and adds only the rest, from the end of that stretch.
func TestOrphanAfterPauseIsNotCountedTwice(t *testing.T) {
	e := newEnv(t)
	e.s.FocusStart(0)
	e.now = e.now.Add(10 * time.Minute)
	e.s.FocusPause()
	e.now = e.now.Add(time.Minute)
	e.s.FocusResume()
	e.now = e.now.Add(4 * time.Minute)
	e.s.timer.Tick()
	sid := e.s.Focus().SessionID
	e.st.HeartbeatFocusSession(sid, e.now, 0)
	e.st.SetJSON(kvFocusState, focus.State{}) // the state is lost
	loseSharedTimer(t, e)
	s2, err := New(Options{Store: e.st, Controller: e.fake, Now: func() time.Time { return e.now }})
	if err != nil {
		t.Fatal(err)
	}
	day := stats.StartOfDay(e.now)
	es, _ := s2.st.TimeEntriesOverlapping(day, stats.AddDays(day, 1))
	total := 0
	for _, x := range es {
		total += x.Seconds
	}
	if len(es) != 2 || total != 15*60 || !es[1].Start.Equal(es[0].End) {
		t.Fatalf("entries %+v", es)
	}
}
