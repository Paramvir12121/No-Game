package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"nogame/internal/model"
)

const settingsKey = "settings"

// GetKV reads a raw value; ok is false when the key is missing.
func (s *Store) GetKV(key string) (value string, ok bool, err error) {
	err = s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}

// SetKV writes a raw value.
func (s *Store) SetKV(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// SetSecret is SetKV, leaving nothing of the value before in the file's
// free space.
func (s *Store) SetSecret(key, value string) error {
	ctx := context.Background()
	c, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	c.ExecContext(ctx, `PRAGMA secure_delete = ON`)
	defer c.ExecContext(ctx, `PRAGMA secure_delete = OFF`)
	_, err = c.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// DeleteKV removes a key.
func (s *Store) DeleteKV(key string) error {
	_, err := s.db.Exec(`DELETE FROM settings WHERE key = ?`, key)
	return err
}

// GetJSON decodes a JSON value into v; ok is false when the key is missing.
func (s *Store) GetJSON(key string, v any) (bool, error) {
	raw, ok, err := s.GetKV(key)
	if err != nil || !ok {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), v)
}

// SetJSON encodes v as JSON under key.
func (s *Store) SetJSON(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.SetKV(key, string(b))
}

// Settings returns the saved settings merged over the defaults.
func (s *Store) Settings() (model.Settings, error) {
	st := model.DefaultSettings()
	// Settings saved before the levels have none: Sanitize finds the one
	// they fit, those they lack being the defaults of then. A first run
	// has the default.
	st.ProtectionLevel, st.ChallengeLen, st.RequireReason = "", model.StrictChallengeLen, true
	st.FlowEarnEverySec = 0 // from before half minutes: Sanitize takes the minutes
	ok, err := s.GetJSON(settingsKey, &st)
	if err != nil {
		return model.DefaultSettings(), err
	}
	if !ok {
		st = model.DefaultSettings()
	}
	st.Sanitize()
	return st, nil
}

// SaveSettings stores the settings.
func (s *Store) SaveSettings(st model.Settings) error {
	st.Sanitize()
	return s.SetJSON(settingsKey, st)
}

// EarliestRecord returns when the first thing in the database was
// recorded: time worked, a Pomodoro, a block, a task created or ticked, or
// app or website use (recorded by local day, which counts as its noon:
// only the day matters). ok is false when nothing is recorded.
func (s *Store) EarliestRecord() (t time.Time, ok bool, err error) {
	var at sql.NullInt64
	if err := s.db.QueryRow(`SELECT MIN(t) FROM (
		SELECT MIN(start_at) AS t FROM time_entries WHERE start_at > 0
		UNION ALL SELECT MIN(started_at) FROM focus_sessions WHERE started_at > 0
		UNION ALL SELECT MIN(at) FROM block_events WHERE at > 0
		UNION ALL SELECT MIN(created_at) FROM tasks WHERE created_at > 0
		UNION ALL SELECT MIN(at) FROM task_log WHERE at > 0)`).Scan(&at); err != nil {
		return time.Time{}, false, err
	}
	if at.Valid {
		t, ok = time.Unix(at.Int64, 0), true
	}
	var day sql.NullString
	if err := s.db.QueryRow(`SELECT MIN(d) FROM (SELECT MIN(day) AS d FROM app_usage UNION ALL SELECT MIN(day) FROM site_usage)`).Scan(&day); err != nil {
		return time.Time{}, false, err
	}
	if day.Valid {
		if d, err := time.Parse(DayLayout, day.String); err == nil {
			d = time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, time.Local) // noon always exists
			if !ok || d.Before(t) {
				t, ok = d, true
			}
		}
	}
	return t, ok, nil
}
