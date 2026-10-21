package store

import (
	"database/sql"
	"sort"
	"time"

	"nogame/internal/model"
)

// Schedules returns the schedules in use (not ended) with their exceptions.
func (s *Store) Schedules() ([]model.Schedule, error) {
	return s.schedules(`ended_at = 0`)
}

// EndedSchedules returns the schedules that were deleted or replaced by an
// edit, kept for the calendar's past days.
func (s *Store) EndedSchedules() ([]model.Schedule, error) {
	return s.schedules(`ended_at != 0`)
}

func (s *Store) schedules(where string) ([]model.Schedule, error) {
	rows, err := s.db.Query(`SELECT id, title, color, days_mask, start_min, end_min, valid_from, valid_until,
		COALESCE(block_list_id, 0), action, COALESCE(task_id, 0), auto_start_focus, strict, enabled, priority,
		shown_from, ended_at
		FROM schedules WHERE ` + where + ` ORDER BY start_min, id`)
	if err != nil {
		return nil, err
	}
	var out []model.Schedule
	idx := map[int64]int{}
	for rows.Next() {
		var sc model.Schedule
		var days int
		var auto, strict, enabled int
		var shown, ended int64
		if err := rows.Scan(&sc.ID, &sc.Title, &sc.Color, &days, &sc.StartMin, &sc.EndMin, &sc.ValidFrom, &sc.ValidUntil,
			&sc.BlockListID, &sc.Action, &sc.TaskID, &auto, &strict, &enabled, &sc.Priority, &shown, &ended); err != nil {
			rows.Close()
			return nil, err
		}
		sc.DaysMask = uint8(days)
		sc.AutoStartFocus, sc.Strict, sc.Enabled = auto != 0, strict != 0, enabled != 0
		sc.ShownFrom, sc.EndedAt = unixOrZero(shown), unixOrZero(ended)
		idx[sc.ID] = len(out)
		out = append(out, sc)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	erows, err := s.db.Query(`SELECT schedule_id, date, skipped_at FROM schedule_exceptions ORDER BY date`)
	if err != nil {
		return nil, err
	}
	defer erows.Close()
	for erows.Next() {
		var id, at int64
		var d string
		if err := erows.Scan(&id, &d, &at); err != nil {
			return nil, err
		}
		i, ok := idx[id]
		if !ok {
			continue
		}
		out[i].Exceptions = append(out[i].Exceptions, d)
		if at != 0 {
			if out[i].SkippedAt == nil {
				out[i].SkippedAt = map[string]time.Time{}
			}
			out[i].SkippedAt[d] = time.Unix(at, 0)
		}
	}
	return out, erows.Err()
}

// unixOrZero reads a unix time where 0 means none.
func unixOrZero(u int64) time.Time {
	if u == 0 {
		return time.Time{}
	}
	return time.Unix(u, 0)
}

// zeroOrUnix is the reverse of unixOrZero.
func zeroOrUnix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// SaveSchedule inserts (ID == 0) or updates a schedule and its exceptions.
func (s *Store) SaveSchedule(sc model.Schedule) (model.Schedule, error) {
	err := s.tx(func(tx *sql.Tx) error {
		var err error
		sc, err = saveSchedule(tx, sc)
		return err
	})
	return sc, err
}

// ReplaceSchedule saves sc, an edit of a schedule, and keeps old (its
// version before the edit, with EndedAt set) as a new ended schedule, in
// one go.
func (s *Store) ReplaceSchedule(old, sc model.Schedule) (model.Schedule, error) {
	err := s.tx(func(tx *sql.Tx) error {
		old.ID = 0
		if _, err := saveSchedule(tx, old); err != nil {
			return err
		}
		var err error
		sc, err = saveSchedule(tx, sc)
		return err
	})
	return sc, err
}

func saveSchedule(tx *sql.Tx, sc model.Schedule) (model.Schedule, error) {
	if !sc.Action.Valid() {
		sc.Action = model.ActionTerminate
	}
	args := []any{sc.Title, sc.Color, int(sc.DaysMask), sc.StartMin, sc.EndMin, sc.ValidFrom, sc.ValidUntil,
		nullID(sc.BlockListID), sc.Action, nullID(sc.TaskID), b2i(sc.AutoStartFocus), b2i(sc.Strict), b2i(sc.Enabled), sc.Priority,
		zeroOrUnix(sc.ShownFrom), zeroOrUnix(sc.EndedAt)}
	if sc.ID == 0 {
		res, err := tx.Exec(`INSERT INTO schedules (title, color, days_mask, start_min, end_min, valid_from, valid_until,
			block_list_id, action, task_id, auto_start_focus, strict, enabled, priority, shown_from, ended_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, args...)
		if err != nil {
			return sc, err
		}
		sc.ID, err = res.LastInsertId()
		if err != nil {
			return sc, err
		}
	} else {
		res, err := tx.Exec(`UPDATE schedules SET title = ?, color = ?, days_mask = ?, start_min = ?, end_min = ?,
			valid_from = ?, valid_until = ?, block_list_id = ?, action = ?, task_id = ?, auto_start_focus = ?,
			strict = ?, enabled = ?, priority = ?, shown_from = ?, ended_at = ? WHERE id = ?`, append(args, sc.ID)...)
		if err != nil {
			return sc, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return sc, ErrNotFound
		}
		if _, err := tx.Exec(`DELETE FROM schedule_exceptions WHERE schedule_id = ?`, sc.ID); err != nil {
			return sc, err
		}
	}
	sort.Strings(sc.Exceptions)
	for _, d := range sc.Exceptions {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO schedule_exceptions (schedule_id, date, skipped_at) VALUES (?, ?, ?)`,
			sc.ID, d, zeroOrUnix(sc.SkippedAt[d])); err != nil {
			return sc, err
		}
	}
	return sc, nil
}

// EndSchedule ends a schedule at t: it is no longer used, only drawn on the
// calendar's past days.
func (s *Store) EndSchedule(id int64, t time.Time) error {
	res, err := s.db.Exec(`UPDATE schedules SET ended_at = ? WHERE id = ? AND ended_at = 0`, t.Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSchedule removes a schedule.
func (s *Store) DeleteSchedule(id int64) error {
	_, err := s.db.Exec(`DELETE FROM schedules WHERE id = ?`, id)
	return err
}

// AddOverride records an override.
func (s *Store) AddOverride(o model.Override) (model.Override, error) {
	res, err := s.db.Exec(`INSERT INTO overrides (source, source_id, created_at, until_at, reason) VALUES (?, ?, ?, ?, ?)`,
		o.Source, o.SourceID, o.CreatedAt.Unix(), o.Until.Unix(), o.Reason)
	if err != nil {
		return o, err
	}
	o.ID, err = res.LastInsertId()
	return o, err
}

// ActiveOverrides returns overrides that have not expired at now.
func (s *Store) ActiveOverrides(now time.Time) ([]model.Override, error) {
	rows, err := s.db.Query(`SELECT id, source, source_id, created_at, until_at, reason FROM overrides WHERE until_at > ?`, now.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Override
	for rows.Next() {
		var o model.Override
		var c, u int64
		if err := rows.Scan(&o.ID, &o.Source, &o.SourceID, &c, &u, &o.Reason); err != nil {
			return nil, err
		}
		o.CreatedAt, o.Until = time.Unix(c, 0), time.Unix(u, 0)
		out = append(out, o)
	}
	return out, rows.Err()
}

// CountOverridesSince counts overrides created at or after t (daily budget).
func (s *Store) CountOverridesSince(t time.Time) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM overrides WHERE created_at >= ?`, t.Unix()).Scan(&n)
	return n, err
}

// OverridesSince returns the overrides made at or after t.
func (s *Store) OverridesSince(t time.Time) ([]model.Override, error) {
	rows, err := s.db.Query(`SELECT id, source, source_id, created_at, until_at, reason FROM overrides WHERE created_at >= ?`, t.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Override
	for rows.Next() {
		var o model.Override
		var c, u int64
		if err := rows.Scan(&o.ID, &o.Source, &o.SourceID, &c, &u, &o.Reason); err != nil {
			return nil, err
		}
		o.CreatedAt, o.Until = time.Unix(c, 0), time.Unix(u, 0)
		out = append(out, o)
	}
	return out, rows.Err()
}

// EndOverrides expires every active override for a source now.
func (s *Store) EndOverrides(src model.SourceKind, id int64, now time.Time) error {
	_, err := s.db.Exec(`UPDATE overrides SET until_at = ? WHERE source = ? AND source_id = ? AND until_at > ?`,
		now.Unix(), src, id, now.Unix())
	return err
}
