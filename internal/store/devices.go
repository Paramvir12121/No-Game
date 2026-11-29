package store

// Devices: this install's identity, and (later) the devices paired with
// it. See migrations/0016_sync.sql and docs/android/DESIGN.md, section 5.

// Device is one row of the devices table.
type Device struct {
	ID   string // random 128-bit, in hex; the same on every device that knows it
	Name string // "Home PC", "Pixel 8"
	Kind string // DeviceWindows, DeviceAndroid, ...
	Self bool   // this install
}

// Device kinds.
const (
	DeviceWindows = "windows"
	DeviceAndroid = "android"
)

// Self is this install's device: made by the migration that added sync,
// named and kinded by SetSelf.
func (s *Store) Self() (Device, error) {
	d := Device{Self: true}
	err := s.db.QueryRow(`SELECT id, name, kind FROM devices WHERE self = 1`).Scan(&d.ID, &d.Name, &d.Kind)
	return d, err
}

// SetSelf names this install and says what it runs on. A name the user
// gave it (set before) is kept: name only fills an empty one.
func (s *Store) SetSelf(name, kind string) error {
	_, err := s.db.Exec(`UPDATE devices SET kind = ?, name = CASE WHEN name = '' THEN ? ELSE name END WHERE self = 1`, kind, name)
	return err
}

// Change is one row of the sync log: the latest change to one synced row.
type Change struct {
	Seq int64  // its place in the log; sync reads from a seq on
	Tbl string // the table
	UID string // the row's uid
	Op  string // "upsert" or "delete"
	At  int64  // when, in unix milliseconds
}

// ChangesSince lists the changes after seq, oldest first, at most limit.
func (s *Store) ChangesSince(seq int64, limit int) ([]Change, error) {
	rows, err := s.db.Query(`SELECT seq, tbl, uid, op, at FROM sync_changes WHERE seq > ? ORDER BY seq LIMIT ?`, seq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Change
	for rows.Next() {
		var c Change
		if err := rows.Scan(&c.Seq, &c.Tbl, &c.UID, &c.Op, &c.At); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
