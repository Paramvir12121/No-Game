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
		return model.Subtask{}, fmt.Errorf("a step needs some text")
	}
	st, err := s.st.SaveSubtask(model.Subtask{TaskID: taskID, Title: title})
	if err == nil {
		s.emit(Event{Kind: EvTasks})
	}
	return st, err
}

// SetSubtaskDone ticks or unticks a step.
func (s *Service) SetSubtaskDone(id int64, done bool) error {
	st, err := s.st.Subtask(id)
	if err != nil {
		return err
	}
	st.Done = done
	if _, err := s.st.SaveSubtask(st); err != nil {
		return err
	}
	s.emit(Event{Kind: EvTasks})
	return nil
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
