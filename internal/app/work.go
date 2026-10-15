package app

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/stats"
	"nogame/internal/tasks"
)

// ------------------------------------------------------------------ focus

// Focus returns the timer state.
func (s *Service) Focus() focus.State { return s.timer.State() }

// FocusStart starts the next phase (or resumes). taskID < 0 keeps the current task.
func (s *Service) FocusStart(taskID int64) { s.timer.Start(taskID) }

// FocusStartNow starts a focus phase immediately.
func (s *Service) FocusStartNow(taskID int64) { s.timer.StartFocus(taskID) }

// FocusPause pauses.
func (s *Service) FocusPause() { s.timer.Pause() }

// FocusResume resumes.
func (s *Service) FocusResume() { s.timer.Resume() }

// FocusSkip skips the current/next phase.
func (s *Service) FocusSkip() { s.timer.Skip() }

// FocusStop stops with an interruption reason.
func (s *Service) FocusStop(reason string) { s.timer.Stop(reason) }

// FocusExtend adds minutes.
func (s *Service) FocusExtend(min int) { s.timer.Extend(time.Duration(min) * time.Minute) }

// FocusSetTask attaches a task.
func (s *Service) FocusSetTask(id int64) { s.timer.SetTask(id) }

// TodaySessions returns today's Pomodoro phases.
func (s *Service) TodaySessions() ([]model.FocusSession, error) {
	day := stats.StartOfDay(s.now())
	return s.st.FocusSessionsBetween(day, stats.AddDays(day, 1))
}

// ------------------------------------------------------------------ tasks

// Tasks returns all tasks.
func (s *Service) Tasks() ([]model.Task, error) { return s.st.Tasks() }

// Task returns one task.
func (s *Service) Task(id int64) (model.Task, error) { return s.st.Task(id) }

// Projects returns all projects.
func (s *Service) Projects() ([]model.Project, error) { return s.st.Projects() }

// SaveTask validates and stores a task.
func (s *Service) SaveTask(t model.Task) (model.Task, error) {
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		return t, fmt.Errorf("a task needs a title")
	}
	if !tasks.ValidRecurrence(t.Recurrence) {
		return t, fmt.Errorf("invalid repeat rule %q", t.Recurrence)
	}
	if t.ID != 0 {
		if old, err := s.st.Task(t.ID); err == nil && !old.DueAt.Equal(t.DueAt) {
			t.RemindedAt = time.Time{} // new due time → remind again
		}
	}
	t, err := s.st.SaveTask(t)
	if err == nil {
		s.emit(Event{Kind: EvTasks})
	}
	return t, err
}

// QuickAdd parses text like "Read ch.4 #french !2 ~3 tomorrow 9am".
func (s *Service) QuickAdd(text string) (model.Task, error) { return s.QuickAddIn(text, 0) }

// QuickAddIn is QuickAdd into a project (0 = none) unless the text names
// one with #name. Passing the ID keeps list names with spaces intact.
func (s *Service) QuickAddIn(text string, projectID int64) (model.Task, error) {
	p, err := tasks.ParseQuickAdd(text, s.now())
	if err != nil {
		return model.Task{}, err
	}
	t := model.Task{Title: p.Title, Priority: p.Priority, EstimatePomos: p.EstimatePomos, DueAt: p.Due, Recurrence: p.Recurrence,
		ProjectID: max(projectID, 0)}
	if p.Project != "" {
		proj, err := s.st.ProjectByName(p.Project)
		if err != nil {
			return t, err
		}
		t.ProjectID = proj.ID
	}
	return s.SaveTask(t)
}

// CompleteTask marks a task done; a recurring task spawns its next occurrence.
func (s *Service) CompleteTask(id int64) error {
	_, err := s.CompleteTaskUndoable(id)
	return err
}

// Completion records what CompleteTaskUndoable did, so it can be undone.
type Completion struct {
	TaskID     int64
	Spawned    int64 // the next occurrence of a repeating task, or 0
	WasCurrent bool  // the task was the timer's current task
}

// CompleteTaskUndoable is CompleteTask, returning what UndoComplete needs.
func (s *Service) CompleteTaskUndoable(id int64) (Completion, error) {
	c := Completion{TaskID: id}
	t, err := s.st.Task(id)
	if err != nil {
		return c, err
	}
	now := s.now()
	t.Status, t.CompletedAt = model.TaskDone, now
	if _, err := s.st.SaveTask(t); err != nil {
		return c, err
	}
	if next, ok := tasks.NextDue(t.Recurrence, t.DueAt, now); ok {
		n := t
		n.ID, n.Status, n.CompletedAt, n.RemindedAt, n.CreatedAt, n.SortOrder = 0, model.TaskTodo, time.Time{}, time.Time{}, now, 0
		n.DueAt = next
		saved, err := s.st.SaveTask(n)
		if err != nil {
			return c, err
		}
		c.Spawned = saved.ID
		if err := s.st.CopySubtasks(t.ID, saved.ID); err != nil {
			return c, err
		}
	}
	if s.timer.State().TaskID == id {
		c.WasCurrent = true
		s.timer.SetTask(0)
	}
	s.emit(Event{Kind: EvTasks})
	return c, nil
}

// UndoComplete reverts CompleteTaskUndoable: the task is open again, the
// next occurrence it created is removed and it is current again if it was.
func (s *Service) UndoComplete(c Completion) error {
	if c.Spawned != 0 {
		if err := s.st.DeleteTask(c.Spawned); err != nil {
			return err
		}
	}
	if err := s.ReopenTask(c.TaskID); err != nil {
		return err
	}
	if c.WasCurrent && s.timer.State().TaskID == 0 {
		s.timer.SetTask(c.TaskID)
		s.emit(Event{Kind: EvFocus})
	}
	return nil
}

// ReopenTask marks a done task as todo again. For a repeating task it also
// removes the next occurrence that completing it created, unless that one
// has been worked on or changed since, so the task isn't listed twice.
func (s *Service) ReopenTask(id int64) error {
	t, err := s.st.Task(id)
	if err != nil {
		return err
	}
	if t.Status == model.TaskDone && t.Recurrence != "" {
		if next, ok := s.spawnedBy(t); ok {
			if err := s.st.DeleteTask(next.ID); err != nil {
				return err
			}
		}
	}
	t.Status, t.CompletedAt = model.TaskTodo, time.Time{}
	_, err = s.SaveTask(t)
	return err
}

// spawnedBy finds the untouched next occurrence that completing t created:
// an open copy made at the moment t was completed, still with t's title,
// project, repeat rule and the due date that completion gave it, never
// worked on and not the timer's current task.
func (s *Service) spawnedBy(t model.Task) (model.Task, bool) {
	due, ok := tasks.NextDue(t.Recurrence, t.DueAt, t.CompletedAt)
	if !ok {
		return model.Task{}, false
	}
	all, err := s.st.Tasks()
	if err != nil {
		return model.Task{}, false
	}
	for _, n := range all {
		if n.ID == t.ID || n.Status != model.TaskTodo || !n.CreatedAt.Equal(t.CompletedAt) ||
			n.Title != t.Title || n.ProjectID != t.ProjectID || n.Recurrence != t.Recurrence || !n.DueAt.Equal(due) {
			continue
		}
		if s.timer.State().TaskID == n.ID {
			continue
		}
		if worked, err := s.st.TaskHasHistory(n.ID); err != nil || worked {
			continue
		}
		return n, true
	}
	return model.Task{}, false
}

// DeleteTask removes a task.
func (s *Service) DeleteTask(id int64) error {
	if err := s.st.DeleteTask(id); err != nil {
		return err
	}
	if s.timer.State().TaskID == id {
		s.timer.SetTask(0)
	}
	s.emit(Event{Kind: EvTasks})
	return nil
}

// MoveTask moves a task up (delta < 0) or down among the given visible IDs.
func (s *Service) MoveTask(visible []int64, id int64, delta int) error {
	for i, v := range visible {
		if v == id {
			if j := i + delta; j >= 0 && j < len(visible) {
				return s.MoveTaskTo(visible, id, j)
			}
		}
	}
	return nil
}

// MoveTaskTo moves a task to position to among the given visible IDs (as
// when dragging it in a filtered list). Only the visible tasks swap places:
// tasks not in view keep their positions, so reordering "Today" or one
// project doesn't shuffle the rest.
func (s *Service) MoveTaskTo(visible []int64, id int64, to int) error {
	moved := make([]int64, 0, len(visible))
	found := false
	for _, v := range visible {
		if v == id {
			found = true
			continue
		}
		moved = append(moved, v)
	}
	if !found {
		return nil
	}
	to = min(max(to, 0), len(moved))
	moved = append(moved[:to], append([]int64{id}, moved[to:]...)...)
	all, err := s.st.Tasks()
	if err != nil {
		return err
	}
	inView := map[int64]bool{}
	for _, v := range moved {
		inView[v] = true
	}
	// Visible tasks fill the slots visible tasks held, in their new order.
	order := make([]int64, 0, len(all))
	next := 0
	for _, t := range all {
		if inView[t.ID] {
			order = append(order, moved[next])
			next++
		} else {
			order = append(order, t.ID)
		}
	}
	order = append(order, moved[next:]...) // visible IDs the store didn't know (none in practice)
	if err := s.st.SetTaskOrder(order); err != nil {
		return err
	}
	s.emit(Event{Kind: EvTasks})
	return nil
}

// SaveProject stores a project.
func (s *Service) SaveProject(p model.Project) (model.Project, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return p, fmt.Errorf("a project needs a name")
	}
	existing, err := s.st.Projects()
	if err != nil {
		return p, err
	}
	for _, o := range existing {
		if o.ID != p.ID && strings.EqualFold(o.Name, p.Name) {
			return p, fmt.Errorf("there is already a project called %q", o.Name)
		}
	}
	p, err = s.st.SaveProject(p)
	if err == nil {
		s.emit(Event{Kind: EvTasks})
	}
	return p, err
}

// DeleteProject removes a project (its tasks are kept).
func (s *Service) DeleteProject(id int64) error {
	err := s.st.DeleteProject(id)
	if err == nil {
		s.emit(Event{Kind: EvTasks})
	}
	return err
}

// ------------------------------------------------------------------- time

// Stopwatch returns the running manual timer, if any.
func (s *Service) Stopwatch() (model.TimeEntry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.stopwatch == nil {
		return model.TimeEntry{}, false
	}
	return *s.stopwatch, true
}

// StartStopwatch starts timing work on a task (stopping any running one).
func (s *Service) StartStopwatch(taskID int64) error {
	s.StopStopwatch()
	e, err := s.st.StartTimeEntry(model.TimeEntry{TaskID: taskID, Source: model.EntryManual, Start: s.now()})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.stopwatch = &e
	s.mu.Unlock()
	s.emit(Event{Kind: EvTime})
	return nil
}

// StopStopwatch stops the manual timer.
func (s *Service) StopStopwatch() error {
	s.mu.Lock()
	e := s.stopwatch
	s.stopwatch = nil
	s.mu.Unlock()
	if e == nil {
		return nil
	}
	err := s.st.FinishTimeEntry(e.ID, s.now(), -1)
	s.emit(Event{Kind: EvTime})
	return err
}

// AddManualEntry records time worked after the fact.
func (s *Service) AddManualEntry(taskID int64, start time.Time, d time.Duration) error {
	if d <= 0 || d > 24*time.Hour {
		return fmt.Errorf("duration must be between 1 minute and 24 hours")
	}
	if start.Add(d).After(s.now().Add(time.Minute)) {
		return fmt.Errorf("that time is in the future")
	}
	_, err := s.st.StartTimeEntry(model.TimeEntry{TaskID: taskID, Source: model.EntryManual, Start: start,
		End: start.Add(d), Seconds: int(d.Seconds())})
	if err == nil {
		s.emit(Event{Kind: EvTime})
	}
	return err
}

// DeleteTimeEntry removes a recorded entry.
func (s *Service) DeleteTimeEntry(id int64) error {
	err := s.st.DeleteTimeEntry(id)
	if err == nil {
		s.emit(Event{Kind: EvTime})
	}
	return err
}

// EntriesOn returns pomodoro and manual entries overlapping the local day of t.
func (s *Service) EntriesOn(t time.Time) ([]model.TimeEntry, error) {
	day := stats.StartOfDay(t)
	all, err := s.st.TimeEntriesOverlapping(day, stats.AddDays(day, 1))
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, e := range all {
		if e.Source != model.EntrySchedule {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	return out, nil
}

// ------------------------------------------------------------------ stats

// liveEntries returns the running Pomodoro focus phase as an entry, since
// it is only written to the database when it ends.
func (s *Service) liveEntries() []model.TimeEntry {
	fs := s.timer.State()
	if fs.Phase != model.PhaseFocus {
		return nil
	}
	now := s.now()
	end := now
	if fs.Paused {
		end = fs.PausedAt
	}
	worked := end.Sub(fs.StartedAt) - fs.PausedTotal
	if worked <= 0 {
		return nil
	}
	return []model.TimeEntry{{TaskID: fs.TaskID, Source: model.EntryPomodoro, Start: fs.StartedAt, End: now, Seconds: int(worked.Seconds())}}
}

// Report computes stats for local days [from, to).
func (s *Service) Report(from, to time.Time) (*stats.Report, error) {
	return stats.Compute(s.st, from, to, s.now(), s.liveEntries())
}

// Today summarises the current day for the dashboard.
type Today struct {
	FocusSec, GoalSec, Pomodoros, TasksDone, Blocks int
	Streak, LongestStreak                           int
	ScheduledSec                                    int
}

// Today returns today's numbers.
func (s *Service) Today() (Today, error) {
	now := s.now()
	day := stats.StartOfDay(now)
	r, err := s.Report(day, stats.AddDays(day, 1))
	if err != nil {
		return Today{}, err
	}
	st := s.Settings()
	cur, longest, err := stats.Streak(s.st, now, st.StreakMinMin*60, s.liveEntries())
	if err != nil {
		return Today{}, err
	}
	return Today{FocusSec: r.TotalFocusSec, GoalSec: st.DailyGoalMin * 60, Pomodoros: r.TotalPomodoros,
		TasksDone: r.TotalTasksDone, Blocks: r.TotalBlocks, Streak: cur, LongestStreak: longest, ScheduledSec: r.ScheduledSec[0]}, nil
}

// ExportCSV writes time entries (sessions=false) or Pomodoro phases.
func (s *Service) ExportCSV(w io.Writer, from, to time.Time, sessions bool) error {
	if sessions {
		return stats.ExportFocusSessionsCSV(w, s.st, from, to)
	}
	return stats.ExportTimeEntriesCSV(w, s.st, from, to)
}
