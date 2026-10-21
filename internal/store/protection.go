package store

import (
	"database/sql"
	"encoding/json"
	"time"

	"nogame/internal/model"
)

// AddPending stores a change waiting to take effect.
func (s *Store) AddPending(p model.PendingChange) (model.PendingChange, error) {
	res, err := s.db.Exec(`INSERT INTO pending_changes (kind, target, key, label, payload, created_at, due_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, p.Kind, p.Target, p.Key, p.Label, p.Payload, p.CreatedAt.Unix(), p.DueAt.Unix())
	if err != nil {
		return p, err
	}
	p.ID, err = res.LastInsertId()
	return p, err
}

// PendingChanges returns the changes waiting, soonest first.
func (s *Store) PendingChanges() ([]model.PendingChange, error) {
	rows, err := s.db.Query(`SELECT id, kind, target, key, label, payload, created_at, due_at
		FROM pending_changes ORDER BY due_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.PendingChange
	for rows.Next() {
		var p model.PendingChange
		var created, due int64
		if err := rows.Scan(&p.ID, &p.Kind, &p.Target, &p.Key, &p.Label, &p.Payload, &created, &due); err != nil {
			return nil, err
		}
		p.CreatedAt, p.DueAt = time.Unix(created, 0), time.Unix(due, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeletePending removes a waiting change (applied or cancelled), and
// reports whether it was there.
func (s *Store) DeletePending(id int64) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM pending_changes WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Carry is what a restore keeps of the data it replaces (see
// CarryProtection). A part not read (Have… false) is left as restored.
type Carry struct {
	Settings model.Settings // the restored settings with the protection kept

	Unlocks     []model.Unlock
	HaveUnlocks bool

	// The pauses and skips made since Since (today), for the day's budget.
	Overrides     []model.Override
	Since         time.Time
	HaveOverrides bool

	// The clock guard's record, under ClockKey: none if ClockSet is false.
	ClockKey  string
	Clock     string
	ClockSet  bool
	HaveClock bool

	RestoredAt time.Time // overrides carried end by then: they count, but pause nothing
}

// CarryProtection writes c into the database in one transaction, and drops
// the changes waiting in it: long due, they would all be made at once.
func (s *Store) CarryProtection(c Carry) error {
	c.Settings.Sanitize()
	b, err := json.Marshal(c.Settings)
	if err != nil {
		return err
	}
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, settingsKey, string(b)); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM pending_changes`); err != nil {
			return err
		}
		if c.HaveUnlocks {
			if _, err := tx.Exec(`DELETE FROM unlocks`); err != nil {
				return err
			}
			for _, u := range c.Unlocks {
				if _, err := tx.Exec(`INSERT INTO unlocks (at, action, label, reason) VALUES (?, ?, ?, ?)`,
					u.At.Unix(), u.Action, u.Label, u.Reason); err != nil {
					return err
				}
			}
		}
		if c.HaveOverrides {
			if _, err := tx.Exec(`DELETE FROM overrides WHERE created_at >= ?`, c.Since.Unix()); err != nil {
				return err
			}
			for _, o := range c.Overrides {
				// The blocks are numbered differently in the backup: a
				// pause carried on could pause another one.
				until := o.Until
				if until.After(c.RestoredAt) {
					until = c.RestoredAt
				}
				if _, err := tx.Exec(`INSERT INTO overrides (source, source_id, created_at, until_at, reason) VALUES (?, ?, ?, ?, ?)`,
					o.Source, o.SourceID, o.CreatedAt.Unix(), until.Unix(), o.Reason); err != nil {
					return err
				}
			}
		}
		if c.HaveClock {
			var err error
			if c.ClockSet {
				_, err = tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
					ON CONFLICT (key) DO UPDATE SET value = excluded.value`, c.ClockKey, c.Clock)
			} else {
				_, err = tx.Exec(`DELETE FROM settings WHERE key = ?`, c.ClockKey)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// AddUnlock records an unlock.
func (s *Store) AddUnlock(u model.Unlock) (model.Unlock, error) {
	res, err := s.db.Exec(`INSERT INTO unlocks (at, action, label, reason) VALUES (?, ?, ?, ?)`,
		u.At.Unix(), u.Action, u.Label, u.Reason)
	if err != nil {
		return u, err
	}
	u.ID, err = res.LastInsertId()
	return u, err
}

// UnlocksSince returns the unlocks at or after t, newest first.
func (s *Store) UnlocksSince(t time.Time) ([]model.Unlock, error) {
	rows, err := s.db.Query(`SELECT id, at, action, label, reason FROM unlocks WHERE at >= ? ORDER BY at DESC, id DESC`, t.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Unlock
	for rows.Next() {
		var u model.Unlock
		var at int64
		if err := rows.Scan(&u.ID, &at, &u.Action, &u.Label, &u.Reason); err != nil {
			return nil, err
		}
		u.At = time.Unix(at, 0)
		out = append(out, u)
	}
	return out, rows.Err()
}
