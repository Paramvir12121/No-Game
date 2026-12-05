package app

import (
	"sort"
	"time"

	"nogame/internal/model"
	"nogame/internal/stats"
	"nogame/internal/tasks"
)

// CalState is how a task stands on a calendar day.
type CalState int

const (
	CalDone     CalState = iota // ticked off that day
	CalMissed                   // not done that day (recorded when the day ended)
	CalOverdue                  // a to-do due earlier today and still open
	CalUpcoming                 // due that day, still to do
)

// CalTask is one task on one calendar day.
type CalTask struct {
	TaskID int64 // 0 if the task was deleted since
	Title  string
	Daily  bool
	Day    time.Time // local midnight
	At     time.Time // when it was done or is due; zero for a daily task still to do
	State  CalState
}

// CalWeek is what the calendar shows for a week.
type CalWeek struct {
	Start time.Time         // Monday 00:00
	Tasks []CalTask         // in day order, then by time
	Focus []model.TimeEntry // focus time (Pomodoro and manual), the running phase included
	// Titles of the tasks the focus time was for.
	TaskTitles map[int64]string
}

// WeekStart is local midnight on the Monday of t's week.
func WeekStart(t time.Time) time.Time {
	return stats.AddDays(stats.StartOfDay(t), -((int(t.Weekday()) + 6) % 7))
}

// CalendarWeek gathers the week from start's Monday: every task done or
// missed on each day, those still to come (to-dos due that day, daily tasks
// on their days from today on), and the focus time recorded.
func (s *Service) CalendarWeek(start time.Time) (*CalWeek, error) {
	now := s.now()
	mon := WeekStart(start)
	end := stats.AddDays(mon, 7)
	today := stats.StartOfDay(now)
	w := &CalWeek{Start: mon, TaskTitles: map[int64]string{}}

	all, err := s.Tasks() // not those being deleted
	if err != nil {
		return nil, err
	}
	for _, t := range all {
		w.TaskTitles[t.ID] = t.Title
	}

	log, err := s.st.TaskLog(dayOf(mon), dayOf(stats.AddDays(mon, 6)))
	if err != nil {
		return nil, err
	}
	// Done that day, and to-dos already recorded (so not listed twice).
	type key struct {
		id  int64
		day string
	}
	logged := map[key]bool{}
	for _, e := range log {
		day, err := stats.ParseDay(e.Day, now.Location())
		if err != nil {
			continue
		}
		st := CalDone
		if e.Status == model.LogMissed {
			st = CalMissed
		}
		w.Tasks = append(w.Tasks, CalTask{TaskID: e.TaskID, Title: e.Title, Daily: e.Daily, Day: day, At: e.At, State: st})
		if e.TaskID != 0 && e.SubtaskID == 0 {
			logged[key{e.TaskID, e.Day}] = true
		}
	}

	for d := mon; d.Before(end); d = stats.AddDays(d, 1) {
		if d.Before(today) {
			continue // past days are what the log says
		}
		dayEnd := stats.AddDays(d, 1)
		for _, t := range all {
			if logged[key{t.ID, dayOf(d)}] {
				continue
			}
			switch {
			case t.Daily():
				if tasks.OnDay(t.Recurrence, d.Weekday()) && t.CreatedAt.Before(dayEnd) {
					w.Tasks = append(w.Tasks, CalTask{TaskID: t.ID, Title: t.Title, Daily: true, Day: d, State: CalUpcoming})
				}
			case t.Status != model.TaskDone && !t.DueAt.IsZero():
				due := stats.StartOfDay(t.DueAt)
				if due.Equal(d) {
					st := CalUpcoming
					if t.DueAt.Before(now) {
						st = CalOverdue
					}
					w.Tasks = append(w.Tasks, CalTask{TaskID: t.ID, Title: t.Title, Day: d, At: t.DueAt, State: st})
				}
			}
		}
	}
	sort.SliceStable(w.Tasks, func(i, j int) bool {
		a, b := w.Tasks[i], w.Tasks[j]
		if !a.Day.Equal(b.Day) {
			return a.Day.Before(b.Day)
		}
		if a.State != b.State {
			return a.State < b.State
		}
		return a.At.Before(b.At)
	})

	entries, err := s.st.TimeEntriesOverlapping(mon, end)
	if err != nil {
		return nil, err
	}
	for _, e := range append(entries, s.liveEntries()...) {
		if e.Source == model.EntrySchedule {
			continue
		}
		if e.End.IsZero() { // the manual timer, running: its time so far
			e.End = now
			e.Seconds = max(int(now.Sub(e.Start).Seconds()), 0)
		}
		if e.End.After(mon) && e.Start.Before(end) {
			w.Focus = append(w.Focus, e)
		}
	}
	sort.Slice(w.Focus, func(i, j int) bool { return w.Focus[i].Start.Before(w.Focus[j].Start) })
	return w, nil
}
