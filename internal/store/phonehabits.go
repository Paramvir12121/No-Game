package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// Habits and goals are Voxel Study's own (No-Game shows none): one JSON
// value in its table vs_kv, which only Voxel Study on the computer writes.
// Its phone app keeps a copy of that value and, for each thing done there
// (a tap, a milestone ticked), an entry numbered by the phone. No-Game's
// sync passes the entries on, unread, to vs_phone_habits on the computer;
// Voxel Study does each once, and says in the value, by phone, the last
// one it did ("seen"). So what is done on either side adds up, and nothing
// is written over. (Voxel Study's docs/shared-database.md, section 14a.)

const (
	habitsKey    = "voxel-study.habits.v1" // Voxel Study's key for them in vs_kv
	habitsSeqKey = "phone-habits.seq"      // the phone's last entry's number
)

// PhoneHabit is one thing done on a phone, numbered by it from 1.
type PhoneHabit struct {
	Seq int64           `json:"seq"`
	Op  json.RawMessage `json:"op"`
}

// maxPhoneHabit bounds one entry (bytes).
const maxPhoneHabit = 4096

// MakePhoneHabits makes the two tables on Voxel Study's phone app, in the
// shape Voxel Study makes them on the computer. Never called on a computer.
func (s *Store) MakePhoneHabits() error {
	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS vs_kv (key TEXT PRIMARY KEY, value TEXT NOT NULL) WITHOUT ROWID;
		CREATE TABLE IF NOT EXISTS vs_phone_habits (
			device_id TEXT NOT NULL, seq INTEGER NOT NULL, op TEXT NOT NULL, PRIMARY KEY (device_id, seq)) WITHOUT ROWID`)
	return err
}

func (s *Store) hasTable(name string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n)
	return n > 0, err
}

// HasPhoneHabits reports whether this database keeps phones' entries:
// Voxel Study's phone app, or a computer with a Voxel Study new enough.
func (s *Store) HasPhoneHabits() (bool, error) { return s.hasTable("vs_phone_habits") }

// HabitsDoc is Voxel Study's habits and goals as it wrote them ("": none).
func (s *Store) HabitsDoc() (string, error) {
	if ok, err := s.hasTable("vs_kv"); err != nil || !ok {
		return "", err
	}
	var doc string
	err := s.db.QueryRow(`SELECT value FROM vs_kv WHERE key = ?`, habitsKey).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return doc, err
}

// habitsSeen is the last entry of device's that doc has in it (0: none).
func habitsSeen(doc, device string) int64 {
	var d struct {
		Seen map[string]int64 `json:"seen"`
	}
	json.Unmarshal([]byte(doc), &d)
	return d.Seen[device]
}

// PhoneHabits are the entries of device's kept here, in order.
func (s *Store) PhoneHabits(device string) ([]PhoneHabit, error) {
	rows, err := s.db.Query(`SELECT seq, op FROM vs_phone_habits WHERE device_id = ? ORDER BY seq`, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PhoneHabit{}
	for rows.Next() {
		var h PhoneHabit
		var op string
		if err := rows.Scan(&h.Seq, &op); err != nil {
			return nil, err
		}
		h.Op = json.RawMessage(op)
		out = append(out, h)
	}
	return out, rows.Err()
}

// AddPhoneHabit records one thing done on this phone. Its number is never
// used again, even once the entry is gone.
func (s *Store) AddPhoneHabit(op any) error {
	self, err := s.Self()
	if err != nil {
		return err
	}
	b, err := json.Marshal(op)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO vs_kv (key, value) VALUES (?, '1')
		ON CONFLICT (key) DO UPDATE SET value = CAST(vs_kv.value AS INTEGER) + 1`, habitsSeqKey); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO vs_phone_habits (device_id, seq, op)
		SELECT ?, CAST(value AS INTEGER), ? FROM vs_kv WHERE key = ?`, self.ID, string(b), habitsSeqKey); err != nil {
		return err
	}
	return tx.Commit()
}

// KeepHabitsDoc keeps the computer's habits and goals on this phone, and
// drops the phone's entries that are in them now.
func (s *Store) KeepHabitsDoc(doc string) error {
	self, err := s.Self()
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO vs_kv (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, habitsKey, doc); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM vs_phone_habits WHERE device_id = ? AND seq <= ?`, self.ID, habitsSeen(doc, self.ID)); err != nil {
		return err
	}
	return tx.Commit()
}

// TakePhoneHabits keeps, on the computer, the entries a phone sent that
// Voxel Study hasn't done yet, for it to do, and drops those it has. It
// returns Voxel Study's habits and goals as they are. Where there is no
// Voxel Study (or one too old for this) nothing is kept: the phone still
// has the entries and sends them again.
func (s *Store) TakePhoneHabits(device string, sent []PhoneHabit) (string, error) {
	doc, err := s.HabitsDoc()
	if err != nil {
		return "", err
	}
	if ok, err := s.HasPhoneHabits(); err != nil || !ok {
		return doc, err
	}
	seen := habitsSeen(doc, device)
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM vs_phone_habits WHERE device_id = ? AND seq <= ?`, device, seen); err != nil {
		return "", err
	}
	for _, h := range sent {
		if h.Seq <= seen || len(h.Op) > maxPhoneHabit || !json.Valid(h.Op) {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO vs_phone_habits (device_id, seq, op) VALUES (?, ?, ?) ON CONFLICT (device_id, seq) DO NOTHING`,
			device, h.Seq, string(h.Op)); err != nil {
			return "", err
		}
	}
	return doc, tx.Commit()
}
