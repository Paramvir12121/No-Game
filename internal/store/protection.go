package store

import (
	"database/sql"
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

// ClearPending drops every waiting change.
func (s *Store) ClearPending() error {
	_, err := s.db.Exec(`DELETE FROM pending_changes`)
	return err
}

// ReplaceUnlocks makes us the only unlocks recorded (a restore keeps the ones
// made since the backup).
func (s *Store) ReplaceUnlocks(us []model.Unlock) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM unlocks`); err != nil {
			return err
		}
		for _, u := range us {
			if _, err := tx.Exec(`INSERT INTO unlocks (at, action, label, reason) VALUES (?, ?, ?, ?)`,
				u.At.Unix(), u.Action, u.Label, u.Reason); err != nil {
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
