package store

import (
	"database/sql"
	"errors"
	"time"

	"nogame/internal/model"
)

const taskCols = `id, COALESCE(project_id, 0), title, notes, priority, estimate_pomos, due_at, status, sort_order,
	recurrence, created_at, completed_at, reminded_at`

func scanTask(sc interface{ Scan(...any) error }) (model.Task, error) {
	var t model.Task
	var due, created, completed, reminded sql.NullInt64
	err := sc.Scan(&t.ID, &t.ProjectID, &t.Title, &t.Notes, &t.Priority, &t.EstimatePomos, &due, &t.Status,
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
		res, err := s.db.Exec(`INSERT INTO tasks (project_id, title, notes, priority, estimate_pomos, due_at, status,
			sort_order, recurrence, created_at, completed_at, reminded_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			nullID(t.ProjectID), t.Title, t.Notes, t.Priority, t.EstimatePomos, unix(t.DueAt), t.Status, t.SortOrder,
			t.Recurrence, t.CreatedAt.Unix(), unix(t.CompletedAt), unix(t.RemindedAt))
		if err != nil {
			return t, err
		}
		t.ID, err = res.LastInsertId()
		return t, err
	}
	res, err := s.db.Exec(`UPDATE tasks SET project_id = ?, title = ?, notes = ?, priority = ?, estimate_pomos = ?,
		due_at = ?, status = ?, sort_order = ?, recurrence = ?, completed_at = ?, reminded_at = ? WHERE id = ?`,
		nullID(t.ProjectID), t.Title, t.Notes, t.Priority, t.EstimatePomos, unix(t.DueAt), t.Status, t.SortOrder,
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

// TaskHasHistory reports whether any focus session or time entry was
// recorded for the task.
func (s *Store) TaskHasHistory(id int64) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM focus_sessions WHERE task_id = ?) +
		(SELECT COUNT(*) FROM time_entries WHERE task_id = ?)`, id, id).Scan(&n)
	return n > 0, err
}

// MarkReminded records that a due reminder was shown.
func (s *Store) MarkReminded(id int64, at time.Time) error {
	_, err := s.db.Exec(`UPDATE tasks SET reminded_at = ? WHERE id = ?`, at.Unix(), id)
	return err
}

// Projects returns all projects.
func (s *Store) Projects() ([]model.Project, error) {
	rows, err := s.db.Query(`SELECT id, name, color, archived FROM projects ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Project
	for rows.Next() {
		var p model.Project
		var arch int
		if err := rows.Scan(&p.ID, &p.Name, &p.Color, &arch); err != nil {
			return nil, err
		}
		p.Archived = arch != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// SaveProject inserts or updates a project.
func (s *Store) SaveProject(p model.Project) (model.Project, error) {
	if p.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO projects (name, color, archived) VALUES (?, ?, ?)`, p.Name, p.Color, b2i(p.Archived))
		if err != nil {
			return p, err
		}
		p.ID, err = res.LastInsertId()
		return p, err
	}
	_, err := s.db.Exec(`UPDATE projects SET name = ?, color = ?, archived = ? WHERE id = ?`, p.Name, p.Color, b2i(p.Archived), p.ID)
	return p, err
}

// ProjectByName finds a project case-insensitively, creating it if missing.
func (s *Store) ProjectByName(name string) (model.Project, error) {
	var p model.Project
	var arch int
	err := s.db.QueryRow(`SELECT id, name, color, archived FROM projects WHERE name = ? COLLATE NOCASE`, name).
		Scan(&p.ID, &p.Name, &p.Color, &arch)
	if errors.Is(err, sql.ErrNoRows) {
		return s.SaveProject(model.Project{Name: name})
	}
	p.Archived = arch != 0
	return p, err
}

// DeleteProject removes a project; its tasks keep existing without a project.
func (s *Store) DeleteProject(id int64) error {
	_, err := s.db.Exec(`DELETE FROM projects WHERE id = ?`, id)
	return err
}
