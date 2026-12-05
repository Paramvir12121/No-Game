package store

import (
	"database/sql"
	"errors"
	"time"

	"nogame/internal/model"
)

const taskCols = `id, title, notes, priority, estimate_pomos, due_at, status, sort_order,
	recurrence, created_at, completed_at, reminded_at`

func scanTask(sc interface{ Scan(...any) error }) (model.Task, error) {
	var t model.Task
	var due, created, completed, reminded sql.NullInt64
	err := sc.Scan(&t.ID, &t.Title, &t.Notes, &t.Priority, &t.EstimatePomos, &due, &t.Status,
		&t.SortOrder, &t.Recurrence, &created, &completed, &reminded)
	t.DueAt, t.CreatedAt, t.CompletedAt, t.RemindedAt = fromUnix(due), fromUnix(created), fromUnix(completed), fromUnix(reminded)
	return t, err
}

func (s *Store) queryTasks(q string, args ...any) ([]model.Task, error) {
	rows, err := s.db.Query(`SELECT `+taskCols+` FROM tasks `+q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Tasks returns all tasks ordered for display.
func (s *Store) Tasks() ([]model.Task, error) {
	return s.queryTasks(`ORDER BY sort_order, id`)
}

// Task returns one task.
func (s *Store) Task(id int64) (model.Task, error) {
	t, err := scanTask(s.db.QueryRow(`SELECT `+taskCols+` FROM tasks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

// DueForReminder returns open tasks due at or before now that have not been reminded.
func (s *Store) DueForReminder(now time.Time) ([]model.Task, error) {
	return s.queryTasks(`WHERE status IN ('todo', 'doing') AND due_at IS NOT NULL AND due_at <= ? AND reminded_at IS NULL`, now.Unix())
}

// SaveTask inserts (ID == 0) or updates a task.
func (s *Store) SaveTask(t model.Task) (model.Task, error) {
	if t.Status == "" {
		t.Status = model.TaskTodo
	}
	if t.ID == 0 {
		if t.CreatedAt.IsZero() {
			t.CreatedAt = time.Now()
		}
		if t.SortOrder == 0 {
			var max sql.NullFloat64
			if err := s.db.QueryRow(`SELECT MAX(sort_order) FROM tasks`).Scan(&max); err != nil {
				return t, err
			}
			t.SortOrder = max.Float64 + 1
		}
		res, err := s.db.Exec(`INSERT INTO tasks (title, notes, priority, estimate_pomos, due_at, status,
			sort_order, recurrence, created_at, completed_at, reminded_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.Title, t.Notes, t.Priority, t.EstimatePomos, unix(t.DueAt), t.Status, t.SortOrder,
			t.Recurrence, t.CreatedAt.Unix(), unix(t.CompletedAt), unix(t.RemindedAt))
		if err != nil {
			return t, err
		}
		t.ID, err = res.LastInsertId()
		return t, err
	}
	res, err := s.db.Exec(`UPDATE tasks SET title = ?, notes = ?, priority = ?, estimate_pomos = ?,
		due_at = ?, status = ?, sort_order = ?, recurrence = ?, completed_at = ?, reminded_at = ? WHERE id = ?`,
		t.Title, t.Notes, t.Priority, t.EstimatePomos, unix(t.DueAt), t.Status, t.SortOrder,
		t.Recurrence, unix(t.CompletedAt), unix(t.RemindedAt), t.ID)
	if err != nil {
		return t, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return t, ErrNotFound
	}
	return t, nil
}

// DeleteTask removes a task.
func (s *Store) DeleteTask(id int64) error {
	_, err := s.db.Exec(`DELETE FROM tasks WHERE id = ?`, id)
	return err
}

// SetTaskOrder rewrites the sort order of the given task IDs (1, 2, 3, …).
func (s *Store) SetTaskOrder(ids []int64) error {
	return s.tx(func(tx *sql.Tx) error {
		for i, id := range ids {
			if _, err := tx.Exec(`UPDATE tasks SET sort_order = ? WHERE id = ?`, float64(i+1), id); err != nil {
				return err
			}
		}
		return nil
	})
}

// MarkReminded records that a due reminder was shown.
func (s *Store) MarkReminded(id int64, at time.Time) error {
	_, err := s.db.Exec(`UPDATE tasks SET reminded_at = ? WHERE id = ?`, at.Unix(), id)
	return err
}

// DayLayout is how days are written in the task log.
const DayLayout = "2006-01-02"

// AddTaskLog records what happened to a task on a day. Recording the same
// task, day and status again does nothing.
func (s *Store) AddTaskLog(e model.TaskLogEntry) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO task_log (task_id, subtask_id, title, daily, day, status, at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		nullID(e.TaskID), nullID(e.SubtaskID), e.Title, b2i(e.Daily), e.Day, e.Status, e.At.Unix())
	return err
}

// RemoveTaskLog deletes a task's own entry (not its sub-tasks') with that
// day and status (unticking).
func (s *Store) RemoveTaskLog(taskID int64, day, status string) error {
	_, err := s.db.Exec(`DELETE FROM task_log WHERE task_id = ? AND subtask_id IS NULL AND day = ? AND status = ?`, taskID, day, status)
	return err
}

// RelinkSubtaskLog points a sub-task's entries left by its deletion (no
// task or sub-task any more, the same title, on day, with that status)
// at the sub-task put back in its place; it reports how many it found.
func (s *Store) RelinkSubtaskLog(taskID, subtaskID int64, title, day, status string) (int64, error) {
	res, err := s.db.Exec(`UPDATE task_log SET task_id = ?, subtask_id = ?
		WHERE task_id IS NULL AND subtask_id IS NULL AND title = ? AND day = ? AND status = ?`, taskID, subtaskID, title, day, status)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RemoveSubtaskLog deletes a sub-task's entries with that status, on day
// (or on any day if day is "").
func (s *Store) RemoveSubtaskLog(subtaskID int64, day, status string) error {
	_, err := s.db.Exec(`DELETE FROM task_log WHERE subtask_id = ? AND (? = '' OR day = ?) AND status = ?`, subtaskID, day, day, status)
	return err
}

// TaskLog returns the entries for days in [fromDay, toDay] (inclusive,
// YYYY-MM-DD), newest day first and in the order they happened.
func (s *Store) TaskLog(fromDay, toDay string) ([]model.TaskLogEntry, error) {
	rows, err := s.db.Query(`SELECT id, COALESCE(task_id, 0), COALESCE(subtask_id, 0), title, daily, day, status, at FROM task_log
		WHERE day >= ? AND day <= ? ORDER BY day DESC, at, id`, fromDay, toDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.TaskLogEntry
	for rows.Next() {
		var e model.TaskLogEntry
		var daily int
		var at int64
		if err := rows.Scan(&e.ID, &e.TaskID, &e.SubtaskID, &e.Title, &daily, &e.Day, &e.Status, &at); err != nil {
			return nil, err
		}
		e.Daily, e.At = daily != 0, time.Unix(at, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}
