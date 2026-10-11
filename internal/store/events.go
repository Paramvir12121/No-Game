package store

import (
	"database/sql"
	"time"

	"nogame/internal/model"
)

// RecordBlockEvent stores an enforcement action. A repeat of the same
// (pid, process start, action) is ignored, so a process that stays alive
// under minimize/notify is counted once, not once per poll.
// inserted reports whether this was a new event.
func (s *Store) RecordBlockEvent(e model.BlockEvent) (inserted bool, err error) {
	res, err := s.db.Exec(`INSERT OR IGNORE INTO block_events (at, exe, pid, proc_created_at, action, source, source_id, ok)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, e.At.Unix(), e.Exe, e.PID, e.ProcCreatedAt.Unix(), e.Action, e.Source, e.SourceID, b2i(e.OK))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// BlockEventsBetween returns events in [from, to).
func (s *Store) BlockEventsBetween(from, to time.Time) ([]model.BlockEvent, error) {
	rows, err := s.db.Query(`SELECT id, at, exe, pid, proc_created_at, action, source, source_id, ok FROM block_events
		WHERE at >= ? AND at < ? ORDER BY at`, from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.BlockEvent
	for rows.Next() {
		var e model.BlockEvent
		var at, pc int64
		var ok int
		if err := rows.Scan(&e.ID, &at, &e.Exe, &e.PID, &pc, &e.Action, &e.Source, &e.SourceID, &ok); err != nil {
			return nil, err
		}
		e.At, e.ProcCreatedAt, e.OK = time.Unix(at, 0), time.Unix(pc, 0), ok != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddAppUsage adds foreground seconds per exe for a local day (YYYY-MM-DD).
func (s *Store) AddAppUsage(day string, secs map[string]int) error {
	return s.tx(func(tx *sql.Tx) error {
		for exe, n := range secs {
			if n <= 0 {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO app_usage (day, exe, seconds) VALUES (?, ?, ?)
				ON CONFLICT (day, exe) DO UPDATE SET seconds = seconds + excluded.seconds`, day, exe, n); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO apps (exe_name, display_name) VALUES (?, ?)`, exe, exe); err != nil {
				return err
			}
		}
		return nil
	})
}

// AppUsage is one row of app_usage.
type AppUsage struct {
	Day     string
	Exe     string
	Seconds int
}

// AppUsageBetween returns usage rows for days in [fromDay, toDay] (inclusive, YYYY-MM-DD).
func (s *Store) AppUsageBetween(fromDay, toDay string) ([]AppUsage, error) {
	rows, err := s.db.Query(`SELECT day, exe, seconds FROM app_usage WHERE day >= ? AND day <= ? ORDER BY day`, fromDay, toDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AppUsage
	for rows.Next() {
		var u AppUsage
		if err := rows.Scan(&u.Day, &u.Exe, &u.Seconds); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteActivityHistory removes all foreground-app history.
func (s *Store) DeleteActivityHistory() error {
	_, err := s.db.Exec(`DELETE FROM app_usage`)
	return err
}

// Apps returns known apps.
func (s *Store) Apps() ([]model.App, error) {
	rows, err := s.db.Query(`SELECT id, display_name, exe_name, category FROM apps ORDER BY exe_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.App
	for rows.Next() {
		var a model.App
		if err := rows.Scan(&a.ID, &a.DisplayName, &a.ExeName, &a.Category); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SetAppCategory sets the category of an exe, creating the app row if needed.
func (s *Store) SetAppCategory(exe string, c model.Category) error {
	_, err := s.db.Exec(`INSERT INTO apps (exe_name, display_name, category) VALUES (?, ?, ?)
		ON CONFLICT (exe_name) DO UPDATE SET category = excluded.category`, exe, exe, c)
	return err
}
