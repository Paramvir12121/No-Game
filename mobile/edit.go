package mobile

import (
	"encoding/json"
	"fmt"
	"time"

	"nogame/internal/model"
	"nogame/internal/tasks"
)

// Editing a task on the phone (docs/android/DESIGN.md, section 4): its
// title, kind (daily or to-do), due date, priority and steps; deleting it,
// with Undo.

// TaskDetail is one task in full, as TaskJSON gives it.
type TaskDetail struct {
	ID       int64     `json:"id"`
	Title    string    `json:"title"`
	Notes    string    `json:"notes"`
	Priority int       `json:"priority"` // 0 none … 3 high
	DueAt    int64     `json:"due_at"`   // unix ms, 0: none
	Daily    bool      `json:"daily"`
	Repeat   string    `json:"repeat"` // the daily task's days ("daily", "weekdays" …)
	Subtasks []Subtask `json:"subtasks"`
}

// TaskJSON is the task id in full, as a TaskDetail in JSON.
func (c *Core) TaskJSON(id int64) (string, error) {
	d, err := c.detail(id)
	if err != nil {
		return "", err
	}
	return mustJSON(d), nil
}

func (c *Core) detail(id int64) (TaskDetail, error) {
	t, err := c.svc.Task(id)
	if err != nil {
		return TaskDetail{}, err
	}
	d := TaskDetail{ID: t.ID, Title: t.Title, Notes: t.Notes, Priority: t.Priority, DueAt: ms(t.DueAt),
		Daily: t.Daily(), Repeat: t.Recurrence, Subtasks: []Subtask{}}
	subs, err := c.svc.Subtasks(id)
	if err != nil {
		return TaskDetail{}, err
	}
	for _, s := range subs {
		d.Subtasks = append(d.Subtasks, Subtask{ID: s.ID, Title: s.Title, Done: s.Done})
	}
	return d, nil
}

// UpdateTask changes a task: its title, notes, priority (0 none … 3
// high), due date (unix ms; 0: none; a daily task has none) and whether
// it's daily (a to-do made daily is on every day; a daily task keeps its
// days).
func (c *Core) UpdateTask(id int64, title, notes string, priority, dueAt int64, daily bool) error {
	t, err := c.svc.Task(id)
	if err != nil {
		return err
	}
	t.Title, t.Notes, t.Priority = title, notes, int(min(max(priority, 0), 3))
	switch {
	case daily && t.Recurrence == "":
		t.Recurrence = tasks.RecurDaily
	case !daily:
		t.Recurrence = ""
	}
	t.DueAt = time.Time{}
	if dueAt > 0 && !daily {
		t.DueAt = time.UnixMilli(dueAt)
	}
	_, err = c.svc.SaveTask(t)
	return err
}

// DeleteTask deletes a task and its steps. It returns what Undo needs to
// put it back (RestoreTask).
func (c *Core) DeleteTask(id int64) (string, error) {
	d, err := c.detail(id)
	if err != nil {
		return "", err
	}
	if err := c.svc.DeleteTask(id); err != nil {
		return "", err
	}
	return mustJSON(d), nil
}

// RestoreTask puts back a task DeleteTask deleted, from what it returned:
// as a new task (a new id), with its steps.
func (c *Core) RestoreTask(saved string) error {
	var d TaskDetail
	if err := json.Unmarshal([]byte(saved), &d); err != nil {
		return fmt.Errorf("the deleted task: %w", err)
	}
	t := model.Task{Title: d.Title, Notes: d.Notes, Priority: d.Priority, Recurrence: d.Repeat}
	if d.DueAt > 0 {
		t.DueAt = time.UnixMilli(d.DueAt)
	}
	t, err := c.svc.SaveTask(t)
	if err != nil {
		return err
	}
	for _, s := range d.Subtasks {
		sub, err := c.svc.AddSubtask(t.ID, s.Title)
		if err != nil {
			return err
		}
		if s.Done {
			if _, err := c.svc.TickSubtask(sub.ID, true, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// AddSubtask adds a step to a task.
func (c *Core) AddSubtask(taskID int64, title string) error {
	_, err := c.svc.AddSubtask(taskID, title)
	return err
}

// DeleteSubtask deletes a step.
func (c *Core) DeleteSubtask(id int64) error { return c.svc.DeleteSubtask(id) }
