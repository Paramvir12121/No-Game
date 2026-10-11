package store

import (
	"database/sql"
	"encoding/json"
	"errors"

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
	if _, err := s.GetJSON(settingsKey, &st); err != nil {
		return model.DefaultSettings(), err
	}
	st.Sanitize()
	return st, nil
}

// SaveSettings stores the settings.
func (s *Store) SaveSettings(st model.Settings) error {
	st.Sanitize()
	return s.SetJSON(settingsKey, st)
}
