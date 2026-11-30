package store

import (
	"database/sql"
	"time"

	"nogame/internal/model"
)

// StartFocusSession inserts a new phase row.
func (s *Store) StartFocusSession(f model.FocusSession) (model.FocusSession, error) {
	res, err := s.db.Exec(`INSERT INTO focus_sessions (task_id, kind, mode, planned_sec, started_at, heartbeat_at)
		VALUES (?, ?, ?, ?, ?, ?)`, nullID(f.TaskID), f.Kind, f.Mode, f.PlannedSec, f.StartedAt.Unix(), f.StartedAt.Unix())
	if err != nil {
		return f, err
	}
	f.ID, err = res.LastInsertId()
	f.HeartbeatAt = f.StartedAt
	return f, err
}

// FinishFocusSession closes a phase row.
func (s *Store) FinishFocusSession(f model.FocusSession) error {
	_, err := s.db.Exec(`UPDATE focus_sessions SET task_id = ?, ended_at = ?, actual_sec = ?, paused_sec = ?, completed = ?,
		interrupt_reason = ?, heartbeat_at = ? WHERE id = ?`,
		nullID(f.TaskID), f.EndedAt.Unix(), f.ActualSec, f.PausedSec, b2i(f.Completed), f.InterruptReason, f.EndedAt.Unix(), f.ID)
	return err
}

// HeartbeatFocusSession records that the phase is still running.
func (s *Store) HeartbeatFocusSession(id int64, at time.Time, taskID int64) error {
	_, err := s.db.Exec(`UPDATE focus_sessions SET heartbeat_at = ?, task_id = ? WHERE id = ?`, at.Unix(), nullID(taskID), id)
	return err
}

// FocusSessionsBetween returns phases that started in [from, to).
func (s *Store) FocusSessionsBetween(from, to time.Time) ([]model.FocusSession, error) {
	rows, err := s.db.Query(`SELECT id, COALESCE(task_id, 0), kind, mode, planned_sec, started_at, ended_at, actual_sec, paused_sec,
		completed, interrupt_reason, heartbeat_at FROM focus_sessions WHERE started_at >= ? AND started_at < ? ORDER BY started_at`,
		from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.FocusSession
	for rows.Next() {
		var f model.FocusSession
		var started int64
		var ended, hb sql.NullInt64
		var completed int
		if err := rows.Scan(&f.ID, &f.TaskID, &f.Kind, &f.Mode, &f.PlannedSec, &started, &ended, &f.ActualSec, &f.PausedSec,
			&completed, &f.InterruptReason, &hb); err != nil {
			return nil, err
		}
		f.StartedAt, f.EndedAt, f.HeartbeatAt = time.Unix(started, 0), fromUnix(ended), fromUnix(hb)
		f.Completed = completed != 0
		out = append(out, f)
	}
	return out, rows.Err()
}

// OpenFocusSessions returns this device's phases that were never finished
// (crash, power loss). The other device's, synced while they run, are
// that device's to finish.
func (s *Store) OpenFocusSessions() ([]model.FocusSession, error) {
	rows, err := s.db.Query(`SELECT id, COALESCE(task_id, 0), kind, mode, planned_sec, started_at, heartbeat_at
		FROM focus_sessions WHERE ended_at IS NULL AND ` + ownRow)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.FocusSession
	for rows.Next() {
		var f model.FocusSession
		var started int64
		var hb sql.NullInt64
		if err := rows.Scan(&f.ID, &f.TaskID, &f.Kind, &f.Mode, &f.PlannedSec, &started, &hb); err != nil {
			return nil, err
		}
		f.StartedAt, f.HeartbeatAt = time.Unix(started, 0), fromUnix(hb)
		out = append(out, f)
	}
	return out, rows.Err()
}

// StartTimeEntry inserts a running (End zero) or finished entry.
func (s *Store) StartTimeEntry(e model.TimeEntry) (model.TimeEntry, error) {
	hb := e.HeartbeatAt
	if hb.IsZero() {
		hb = e.Start
	}
	res, err := s.db.Exec(`INSERT INTO time_entries (task_id, source, source_id, start_at, end_at, seconds, heartbeat_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, nullID(e.TaskID), e.Source, e.SourceID, e.Start.Unix(), unix(e.End), e.Seconds, hb.Unix())
	if err != nil {
		return e, err
	}
	e.ID, err = res.LastInsertId()
	e.HeartbeatAt = hb
	return e, err
}

// FinishTimeEntry closes an entry. When seconds < 0 it is computed as End-Start.
func (s *Store) FinishTimeEntry(id int64, end time.Time, seconds int) error {
	if seconds < 0 {
		_, err := s.db.Exec(`UPDATE time_entries SET end_at = ?, seconds = MAX(0, ? - start_at), heartbeat_at = ? WHERE id = ?`,
			end.Unix(), end.Unix(), end.Unix(), id)
		return err
	}
	_, err := s.db.Exec(`UPDATE time_entries SET end_at = ?, seconds = ?, heartbeat_at = ? WHERE id = ?`, end.Unix(), seconds, end.Unix(), id)
	return err
}

// SleepGap is how long without a heartbeat means the computer slept (or
// the app wasn't running): the app beats running entries every minute.
const SleepGap = 2 * time.Minute

// HeartbeatTimeEntries marks the given running entries alive at t. A
// running manual timer whose last heartbeat is more than SleepGap old went
// through a sleep: the time before it is kept as a finished entry ending at
// that heartbeat, and the running entry (same ID) starts again at t, so the
// sleep isn't counted as work.
func (s *Store) HeartbeatTimeEntries(ids []int64, t time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.Exec(`INSERT INTO time_entries (task_id, source, source_id, start_at, end_at, seconds, heartbeat_at)
				SELECT task_id, source, source_id, start_at, heartbeat_at, heartbeat_at - start_at, heartbeat_at FROM time_entries
				WHERE id = ? AND end_at IS NULL AND source = ? AND ? - heartbeat_at > ? AND heartbeat_at > start_at`,
				id, model.EntryManual, t.Unix(), int64(SleepGap/time.Second)); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE time_entries SET start_at = ? WHERE id = ? AND end_at IS NULL AND source = ? AND ? - heartbeat_at > ?`,
				t.Unix(), id, model.EntryManual, t.Unix(), int64(SleepGap/time.Second)); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE time_entries SET heartbeat_at = ? WHERE id = ? AND end_at IS NULL`, t.Unix(), id); err != nil {
				return err
			}
		}
		return nil
	})
}

// StopTimeEntry ends a running entry at end, or at its last heartbeat when
// that is more than SleepGap earlier: the computer slept since, and the
// time asleep isn't work.
func (s *Store) StopTimeEntry(id int64, end time.Time) error {
	_, err := s.db.Exec(`UPDATE time_entries SET
		end_at = CASE WHEN ? - heartbeat_at > ? THEN heartbeat_at ELSE ? END,
		seconds = MAX(0, CASE WHEN ? - heartbeat_at > ? THEN heartbeat_at ELSE ? END - start_at),
		heartbeat_at = CASE WHEN ? - heartbeat_at > ? THEN heartbeat_at ELSE ? END
		WHERE id = ? AND end_at IS NULL`,
		end.Unix(), int64(SleepGap/time.Second), end.Unix(),
		end.Unix(), int64(SleepGap/time.Second), end.Unix(),
		end.Unix(), int64(SleepGap/time.Second), end.Unix(), id)
	return err
}

// CloseDanglingTimeEntries ends every running entry of this device's at
// its last heartbeat. It runs at startup so a crash never leaves an entry
// open forever. The other device's, synced while they run, are left to it.
func (s *Store) CloseDanglingTimeEntries() (int64, error) {
	res, err := s.db.Exec(`UPDATE time_entries SET end_at = COALESCE(heartbeat_at, start_at),
		seconds = MAX(0, COALESCE(heartbeat_at, start_at) - start_at) WHERE end_at IS NULL AND ` + ownRow)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteTimeEntry removes an entry.
func (s *Store) DeleteTimeEntry(id int64) error {
	_, err := s.db.Exec(`DELETE FROM time_entries WHERE id = ?`, id)
	return err
}

// TimeEntriesOverlapping returns entries that overlap [from, to). Running
// entries are returned with End zero.
func (s *Store) TimeEntriesOverlapping(from, to time.Time) ([]model.TimeEntry, error) {
	rows, err := s.db.Query(`SELECT id, COALESCE(task_id, 0), source, source_id, start_at, end_at, seconds, heartbeat_at
		FROM time_entries WHERE start_at < ? AND (end_at IS NULL OR end_at > ?) ORDER BY start_at, id`, to.Unix(), from.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.TimeEntry
	for rows.Next() {
		var e model.TimeEntry
		var start int64
		var end, hb sql.NullInt64
		if err := rows.Scan(&e.ID, &e.TaskID, &e.Source, &e.SourceID, &start, &end, &e.Seconds, &hb); err != nil {
			return nil, err
		}
		e.Start, e.End, e.HeartbeatAt = time.Unix(start, 0), fromUnix(end), fromUnix(hb)
		out = append(out, e)
	}
	return out, rows.Err()
}

// FocusTimeOverlapping returns the focus time (Pomodoro and manual
// entries, not schedules) overlapping [from, to), in the order
// TimeEntriesOverlapping returns it, with only the source, times and
// seconds: what the streak needs. Running entries are returned with End
// zero.
func (s *Store) FocusTimeOverlapping(from, to time.Time) ([]model.TimeEntry, error) {
	rows, err := s.db.Query(`SELECT source, start_at, end_at, seconds FROM time_entries
		WHERE start_at < ? AND (end_at IS NULL OR end_at > ?) AND source <> ? ORDER BY start_at, id`,
		to.Unix(), from.Unix(), model.EntrySchedule)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.TimeEntry
	for rows.Next() {
		var e model.TimeEntry
		var start int64
		var end sql.NullInt64
		if err := rows.Scan(&e.Source, &start, &end, &e.Seconds); err != nil {
			return nil, err
		}
		e.Start, e.End = time.Unix(start, 0), fromUnix(end)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ownRow limits a query on a table with an origin to this device's rows
// (or ones from before sync, which have none).
const ownRow = `(device_id IS NULL OR device_id = (SELECT id FROM devices WHERE self = 1))`
