package app

import (
	"fmt"
	"strings"
	"time"

	"nogame/internal/model"
	"nogame/internal/tasks"
)

// Subtasks returns a task's steps in order. A daily task's are done only
// if ticked today: they start each day unticked, as the task does.
func (s *Service) Subtasks(taskID int64) ([]model.Subtask, error) {
	return s.st.Subtasks(taskID, dayOf(s.now()))
}

// SubtaskCounts returns done/total steps per task (tasks without steps are
// absent), done as Subtasks has it.
func (s *Service) SubtaskCounts() (map[int64][2]int, error) {
	return s.st.SubtaskCounts(dayOf(s.now()))
}

// RestoreSubtask adds a sub-task as it was (putting back a deleted task):
// ticked or not, without counting it done twice. A daily task's sub-task
// is done today by its entry in the history, which deleting it left
// behind without a sub-task: that entry is its again.
func (s *Service) RestoreSubtask(taskID int64, title string, done bool) error {
	st, err := s.AddSubtask(taskID, title)
	if err != nil || !done {
		return err
	}
	t, err := s.st.Task(taskID)
	if err != nil {
		return err
	}
	st.Done = true
	if _, err = s.st.SaveSubtask(st); err != nil {
		return err
	}
	if !t.Daily() {
		return nil
	}
	now := s.now()
	n, err := s.st.RelinkSubtaskLog(t.ID, st.ID, subtaskTitle(t, st), dayOf(now), model.LogDone)
	if err != nil || n > 0 {
		return err
	}
	return s.st.AddTaskLog(model.TaskLogEntry{TaskID: t.ID, SubtaskID: st.ID, Title: subtaskTitle(t, st),
		Daily: true, Day: dayOf(now), Status: model.LogDone, At: now})
}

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

// RenameSubtask changes a sub-task's text (the history keeps what it was called then).
func (s *Service) RenameSubtask(id int64, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Errorf("a sub-task needs some text")
	}
	st, err := s.st.Subtask(id)
	if err != nil {
		return err
	}
	st.Title = title
	if _, err := s.st.SaveSubtask(st); err != nil {
		return err
	}
	s.emit(Event{Kind: EvTasks})
	return nil
}

// SetSubtaskDone ticks or unticks a sub-task; ticking a task's last open
// one ticks the task off too when Settings says so (SubtasksCompleteTask).
func (s *Service) SetSubtaskDone(id int64, done bool) error {
	_, err := s.TickSubtask(id, done, s.Settings().SubtasksCompleteTask)
	return err
}

// TickSubtask ticks or unticks a sub-task. A sub-task counts as a task
// of its own in the history and Stats: ticking it records it done today,
// unticking takes that back (a daily task's sub-task is done for today
// only). With completeTask, ticking the last open sub-task of a task
// still to do ticks the task off as well (a daily task for today), the
// same as ticking the task itself; then completed is true. The phone
// passes its own setting.
func (s *Service) TickSubtask(id int64, done, completeTask bool) (completed bool, err error) {
	st, err := s.st.Subtask(id)
	if err != nil {
		return false, err
	}
	t, err := s.st.Task(st.TaskID)
	if err != nil {
		return false, err
	}
	st.Done = done
	if _, err := s.st.SaveSubtask(st); err != nil {
		return false, err
	}
	now := s.now()
	if done {
		err = s.st.AddTaskLog(model.TaskLogEntry{TaskID: t.ID, SubtaskID: st.ID, Title: subtaskTitle(t, st),
			Daily: t.Daily(), Day: dayOf(now), Status: model.LogDone, At: now})
	} else {
		day := "" // a to-do's sub-task: whenever it was ticked
		if t.Daily() {
			day = dayOf(now)
		}
		err = s.st.RemoveSubtaskLog(st.ID, day, model.LogDone)
	}
	if err != nil {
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
	subs, err := s.Subtasks(taskID)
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

// subtaskTitle is how a sub-task is named in the history: "Task › Sub-task".
func subtaskTitle(t model.Task, st model.Subtask) string { return t.Title + " › " + st.Title }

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
