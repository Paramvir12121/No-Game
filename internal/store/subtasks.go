package store

import (
	"database/sql"

	"nogame/internal/model"
)

// subtaskDone is whether a sub-task is done on day: a daily task's if it
// was ticked that day (the task log), a to-do's if it is ticked.
const subtaskDone = `CASE WHEN coalesce(t.recurrence, '') <> ''
	THEN EXISTS (SELECT 1 FROM task_log l WHERE l.subtask_id = s.id AND l.day = ? AND l.status = 'done')
	ELSE s.done END`

// Subtasks returns a task's steps in order, done or not on day
// (YYYY-MM-DD): a daily task's start each day unticked.
func (s *Store) Subtasks(taskID int64, day string) ([]model.Subtask, error) {
	rows, err := s.db.Query(`SELECT s.id, s.task_id, s.title, `+subtaskDone+`, s.sort_order
		FROM subtasks s JOIN tasks t ON t.id = s.task_id WHERE s.task_id = ? ORDER BY s.sort_order, s.id`, day, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Subtask
	for rows.Next() {
		var st model.Subtask
		var done int
		if err := rows.Scan(&st.ID, &st.TaskID, &st.Title, &done, &st.SortOrder); err != nil {
			return nil, err
		}
		st.Done = done != 0
		out = append(out, st)
	}
	return out, rows.Err()
}

// SubtaskCounts returns, per task with steps, how many are done on day
// (as Subtasks) and how many there are.
func (s *Store) SubtaskCounts(day string) (map[int64][2]int, error) {
	rows, err := s.db.Query(`SELECT s.task_id, SUM(`+subtaskDone+`), COUNT(*)
		FROM subtasks s JOIN tasks t ON t.id = s.task_id GROUP BY s.task_id`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][2]int{}
	for rows.Next() {
		var id int64
		var done, total int
		if err := rows.Scan(&id, &done, &total); err != nil {
			return nil, err
		}
		out[id] = [2]int{done, total}
	}
	return out, rows.Err()
}

// SaveSubtask inserts (ID == 0, appended at the end) or updates a step.
func (s *Store) SaveSubtask(st model.Subtask) (model.Subtask, error) {
	if st.ID == 0 {
		if st.SortOrder == 0 {
			var max sql.NullFloat64
			if err := s.db.QueryRow(`SELECT MAX(sort_order) FROM subtasks WHERE task_id = ?`, st.TaskID).Scan(&max); err != nil {
				return st, err
			}
			st.SortOrder = max.Float64 + 1
		}
		res, err := s.db.Exec(`INSERT INTO subtasks (task_id, title, done, sort_order) VALUES (?, ?, ?, ?)`,
			st.TaskID, st.Title, b2i(st.Done), st.SortOrder)
		if err != nil {
			return st, err
		}
		st.ID, err = res.LastInsertId()
		return st, err
	}
	res, err := s.db.Exec(`UPDATE subtasks SET title = ?, done = ?, sort_order = ? WHERE id = ?`,
		st.Title, b2i(st.Done), st.SortOrder, st.ID)
	if err != nil {
		return st, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return st, ErrNotFound
	}
	return st, nil
}

// Subtask returns one step.
func (s *Store) Subtask(id int64) (model.Subtask, error) {
	var st model.Subtask
	var done int
	err := s.db.QueryRow(`SELECT id, task_id, title, done, sort_order FROM subtasks WHERE id = ?`, id).
		Scan(&st.ID, &st.TaskID, &st.Title, &done, &st.SortOrder)
	if err == sql.ErrNoRows {
		return st, ErrNotFound
	}
	st.Done = done != 0
	return st, err
}

// DeleteSubtask removes a step.
func (s *Store) DeleteSubtask(id int64) error {
	_, err := s.db.Exec(`DELETE FROM subtasks WHERE id = ?`, id)
	return err
}
