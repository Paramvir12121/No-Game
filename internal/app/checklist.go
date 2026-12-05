package app

import (
	"strings"

	"nogame/internal/model"
	"nogame/internal/stats"
	"nogame/internal/tasks"
)

// ResolveTask turns what the user typed ("Vocab deck", "Essay tomorrow")
// into a task ID: an open task with the same title is reused, otherwise a
// new task is created from the text read as quick add. Empty text means no
// task (0).
func (s *Service) ResolveTask(text string) (int64, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	all, err := s.Tasks() // not those being deleted
	if err != nil {
		return 0, err
	}
	find := func(title string) (int64, bool) {
		for _, t := range all {
			open := t.Status == model.TaskTodo || t.Status == model.TaskDoing
			if open && strings.EqualFold(t.Title, title) {
				return t.ID, true
			}
		}
		return 0, false
	}
	// The exact title first: quick add would read "SAT prep" as "prep"
	// due Saturday.
	if id, ok := find(text); ok {
		return id, nil
	}
	p, err := tasks.ParseQuickAdd(text, s.now())
	if err != nil {
		p = tasks.Parsed{Title: text} // not quick-add syntax: use it verbatim
	}
	if id, ok := find(p.Title); ok {
		return id, nil
	}
	t, err := s.SaveTask(model.Task{Title: p.Title, Priority: p.Priority,
		EstimatePomos: p.EstimatePomos, DueAt: p.Due, Recurrence: p.Recurrence})
	return t.ID, err
}

// TasksToday counts today's tasks for Home: total is what is to do today
// (the daily tasks on today's weekday and the to-dos due today, and their
// sub-tasks, each a task of its own), done what was ticked off today, any
// to-do or sub-task included, so it can be more than total.
func (s *Service) TasksToday() (done, total int, err error) {
	all, err := s.Tasks() // not those being deleted
	if err != nil {
		return 0, 0, err
	}
	now := s.now()
	dailyDone, err := s.DailyDone(now)
	if err != nil {
		return 0, 0, err
	}
	subs, err := s.SubtaskCounts()
	if err != nil {
		return 0, 0, err
	}
	today := stats.StartOfDay(now)
	tomorrow := stats.AddDays(today, 1)
	shown := map[int64]bool{}
	for _, t := range all {
		shown[t.ID] = true
		if t.Daily() {
			if tasks.OnDay(t.Recurrence, now.Weekday()) {
				total += 1 + subs[t.ID][1]
				if dailyDone[t.ID] {
					done++
				}
			}
			continue
		}
		doneToday := t.Status == model.TaskDone && !t.CompletedAt.Before(today)
		open := t.Status == model.TaskTodo || t.Status == model.TaskDoing
		if dueToday := !t.DueAt.Before(today) && t.DueAt.Before(tomorrow); dueToday && (open || doneToday) {
			total += 1 + subs[t.ID][1]
		}
		if doneToday {
			done++
		}
	}
	// The sub-tasks ticked today, of any task shown.
	log, err := s.st.TaskLog(dayOf(now), dayOf(now))
	if err != nil {
		return 0, 0, err
	}
	for _, e := range log {
		if e.SubtaskID != 0 && e.Status == model.LogDone && shown[e.TaskID] {
			done++
		}
	}
	return done, total, nil
}

// TopTask is the first task still to do on the Home page list (0: none):
// the one a timer started with no task works on.
func (s *Service) TopTask() int64 {
	items, err := s.Checklist()
	if err != nil {
		return 0
	}
	for _, it := range items {
		if !it.Done {
			return it.Task.ID
		}
	}
	return 0
}

// TaskTitle returns the title of a task, or "" when id is 0 or unknown.
func (s *Service) TaskTitle(id int64) string {
	if id == 0 {
		return ""
	}
	t, err := s.st.Task(id)
	if err != nil {
		return ""
	}
	return t.Title
}

// ChecklistItem is a task on the Home page list, with whether it is done
// today.
type ChecklistItem struct {
	Task model.Task
	Done bool
}

// Checklist is the Home page task list in display order: today's daily
// tasks (those scheduled on today's weekday), then the to-dos: the open
// ones and those ticked off today, together in the saved order (a to-do
// ticked off stays where it is, struck through).
func (s *Service) Checklist() ([]ChecklistItem, error) {
	all, err := s.Tasks() // not those being deleted
	if err != nil {
		return nil, err
	}
	now := s.now()
	doneToday, err := s.DailyDone(now)
	if err != nil {
		return nil, err
	}
	today := stats.StartOfDay(now)
	var daily, todos []ChecklistItem
	for _, t := range all {
		switch {
		case t.Daily():
			if tasks.OnDay(t.Recurrence, now.Weekday()) {
				daily = append(daily, ChecklistItem{Task: t, Done: doneToday[t.ID]})
			}
		case t.Status == model.TaskTodo || t.Status == model.TaskDoing:
			todos = append(todos, ChecklistItem{Task: t})
		case t.Status == model.TaskDone && !t.CompletedAt.Before(today):
			todos = append(todos, ChecklistItem{Task: t, Done: true})
		}
	}
	return append(daily, todos...), nil
}
