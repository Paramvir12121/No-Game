package app

import (
	"fmt"
	"strings"
	"time"

	"nogame/internal/model"
	"nogame/internal/tasks"
)

// Subtasks returns a task's steps in order.
func (s *Service) Subtasks(taskID int64) ([]model.Subtask, error) { return s.st.Subtasks(taskID) }

// SubtaskCounts returns done/total steps per task (tasks without steps are
// absent).
func (s *Service) SubtaskCounts() (map[int64][2]int, error) { return s.st.SubtaskCounts() }

// AddSubtask appends a step to a task.
func (s *Service) AddSubtask(taskID int64, title string) (model.Subtask, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return model.Subtask{}, fmt.Errorf("a sub-task needs some text")
	}
	st, err := s.st.SaveSubtask(model.Subtask{TaskID: taskID, Title: title})
	if err == nil {
		s.emit(Event{Kind: EvTasks})
	}
	return st, err
}

// SetSubtaskDone ticks or unticks a sub-task; ticking a task's last open
// one ticks the task off too when Settings says so (SubtasksCompleteTask).
func (s *Service) SetSubtaskDone(id int64, done bool) error {
	_, err := s.TickSubtask(id, done, s.Settings().SubtasksCompleteTask)
	return err
}

// TickSubtask ticks or unticks a sub-task. With completeTask, ticking the
// last open sub-task of a task still to do ticks the task off as well
// (a daily task for today), the same as ticking the task itself; then
// completed is true. The phone passes its own setting.
func (s *Service) TickSubtask(id int64, done, completeTask bool) (completed bool, err error) {
	st, err := s.st.Subtask(id)
	if err != nil {
		return false, err
	}
	st.Done = done
	if _, err := s.st.SaveSubtask(st); err != nil {
		return false, err
	}
	if done && completeTask {
		if completed, err = s.completeWhenAllDone(st.TaskID); err != nil {
			return false, err
		}
	}
	if !completed { // CompleteTask emits its own
		s.emit(Event{Kind: EvTasks})
	}
	return completed, nil
}

// completeWhenAllDone ticks the task off if every one of its sub-tasks is
// done and the task itself isn't yet.
func (s *Service) completeWhenAllDone(taskID int64) (bool, error) {
	subs, err := s.st.Subtasks(taskID)
	if err != nil || len(subs) == 0 {
		return false, err
	}
	for _, sub := range subs {
		if !sub.Done {
			return false, nil
		}
	}
	t, err := s.st.Task(taskID)
	if err != nil {
		return false, err
	}
	if t.Daily() {
		doneToday, err := s.DailyDone(s.now())
		if err != nil || doneToday[taskID] {
			return false, err
		}
	} else if t.Status == model.TaskDone {
		return false, nil
	}
	return true, s.CompleteTask(taskID)
}

// DeleteSubtask removes a step.
func (s *Service) DeleteSubtask(id int64) error {
	if err := s.st.DeleteSubtask(id); err != nil {
		return err
	}
	s.emit(Event{Kind: EvTasks})
	return nil
}

// QuickAddPreview parses quick-add text without saving anything, so the UI
// can show what it will become.
func (s *Service) QuickAddPreview(text string) (tasks.Parsed, error) {
	return tasks.ParseQuickAdd(text, s.now())
}

// Now is the service clock (the tests' fake clock in tests).
func (s *Service) Now() time.Time { return s.now() }
