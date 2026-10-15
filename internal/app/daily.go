package app

import (
	"time"

	"nogame/internal/model"
	"nogame/internal/stats"
	"nogame/internal/tasks"
)

// kvClosed is the last day whose task results are recorded (YYYY-MM-DD).
const kvClosed = "tasks.closed_through"

func dayOf(t time.Time) string { return t.Format(stats.DayLayout) }

// DailyDone returns the daily tasks ticked off on the day of t.
func (s *Service) DailyDone(t time.Time) (map[int64]bool, error) {
	log, err := s.st.TaskLog(dayOf(t), dayOf(t))
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, e := range log {
		if e.Daily && e.Status == model.LogDone && e.TaskID != 0 {
			out[e.TaskID] = true
		}
	}
	return out, nil
}

// TaskHistory returns what happened to tasks over the last days days
// (today included), newest day first.
func (s *Service) TaskHistory(days int) ([]model.TaskLogEntry, error) {
	now := s.now()
	return s.st.TaskLog(dayOf(stats.AddDays(now, 1-days)), dayOf(now))
}

// closeDays records the tasks that were not done, for every day that has
// ended since the last time: each daily task scheduled that day and not
// ticked off, and each open to-do whose due day has passed. Days before
// the first run are not filled in.
func (s *Service) closeDays(now time.Time) error {
	today := stats.StartOfDay(now)
	yesterday := stats.AddDays(today, -1)
	var closed string
	if ok, err := s.st.GetJSON(kvClosed, &closed); err != nil {
		return err
	} else if !ok {
		return s.st.SetJSON(kvClosed, dayOf(yesterday))
	}
	all, err := s.st.Tasks()
	if err != nil {
		return err
	}
	from, err := time.ParseInLocation(stats.DayLayout, closed, now.Location())
	if err != nil {
		from = yesterday
	}
	if stats.AddDays(from, 400).Before(yesterday) {
		from = stats.AddDays(yesterday, -400) // a very long absence: the last year or so
	}
	for d := stats.AddDays(from, 1); !d.After(yesterday); d = stats.AddDays(d, 1) {
		day, end := dayOf(d), stats.AddDays(d, 1)
		done, err := s.DailyDone(d)
		if err != nil {
			return err
		}
		for _, t := range all {
			if !t.Daily() || !t.CreatedAt.Before(end) || !tasks.OnDay(t.Recurrence, d.Weekday()) || done[t.ID] {
				continue
			}
			if err := s.st.AddTaskLog(model.TaskLogEntry{TaskID: t.ID, Title: t.Title, Daily: true, Day: day,
				Status: model.LogMissed, At: end.Add(-time.Second)}); err != nil {
				return err
			}
		}
	}
	for _, t := range all {
		open := t.Status == model.TaskTodo || t.Status == model.TaskDoing
		if t.Daily() || !open || t.DueAt.IsZero() || !t.DueAt.Before(today) {
			continue
		}
		if err := s.st.AddTaskLog(model.TaskLogEntry{TaskID: t.ID, Title: t.Title, Day: dayOf(t.DueAt),
			Status: model.LogMissed, At: t.DueAt}); err != nil {
			return err
		}
	}
	return s.st.SetJSON(kvClosed, dayOf(yesterday))
}
