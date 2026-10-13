package store

import (
	"database/sql"

	"nogame/internal/model"
)

// Subtasks returns a task's steps in order.
func (s *Store) Subtasks(taskID int64) ([]model.Subtask, error) {
	rows, err := s.db.Query(`SELECT id, task_id, title, done, sort_order FROM subtasks WHERE task_id = ? ORDER BY sort_order, id`, taskID)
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

// SubtaskCounts returns, per task with steps, how many are done and how
// many there are.
func (s *Store) SubtaskCounts() (map[int64][2]int, error) {
	rows, err := s.db.Query(`SELECT task_id, SUM(done), COUNT(*) FROM subtasks GROUP BY task_id`)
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

// UntickSubtasks clears the done flag of every step of the given tasks.
func (s *Store) UntickSubtasks(taskIDs []int64) error {
	return s.tx(func(tx *sql.Tx) error {
		for _, id := range taskIDs {
			if _, err := tx.Exec(`UPDATE subtasks SET done = 0 WHERE task_id = ?`, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// CopySubtasks gives task to the steps of task from, unticked.
func (s *Store) CopySubtasks(from, to int64) error {
	_, err := s.db.Exec(`INSERT INTO subtasks (task_id, title, done, sort_order)
		SELECT ?, title, 0, sort_order FROM subtasks WHERE task_id = ?`, to, from)
	return err
}
