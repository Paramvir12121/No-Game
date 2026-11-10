package store

import (
	"time"

	"nogame/internal/model"
)

// RecordBreakReturn records how the wait after a break ended.
func (s *Store) RecordBreakReturn(r model.BreakReturn) error {
	_, err := s.db.Exec(`INSERT INTO break_returns (break_kind, mode, ended_at, closed_at, outcome) VALUES (?, ?, ?, ?, ?)`,
		r.Break, r.Mode, r.EndedAt.Unix(), r.ClosedAt.Unix(), r.Outcome)
	return err
}

// BreakReturnsBetween returns the waits after breaks that ended in
// [from, to), oldest first.
func (s *Store) BreakReturnsBetween(from, to time.Time) ([]model.BreakReturn, error) {
	rows, err := s.db.Query(`SELECT id, break_kind, mode, ended_at, closed_at, outcome FROM break_returns
		WHERE ended_at >= ? AND ended_at < ? ORDER BY ended_at`, from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.BreakReturn
	for rows.Next() {
		var r model.BreakReturn
		var ended, closed int64
		if err := rows.Scan(&r.ID, &r.Break, &r.Mode, &ended, &closed, &r.Outcome); err != nil {
			return nil, err
		}
		r.EndedAt, r.ClosedAt = time.Unix(ended, 0), time.Unix(closed, 0)
		out = append(out, r)
	}
	return out, rows.Err()
}
