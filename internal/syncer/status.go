package syncer

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"nogame/internal/store"
)

// What each device keeps about its syncing, beside the devices table, in
// its own settings (key-value) table, which doesn't sync: only the row
// keyed "settings" does.
const (
	// kvEpoch names this database's change log. A restore from a backup
	// gives it a new name (ResetEpoch), so the phone, reading on from
	// where it was in the old log, knows to start again from the start.
	kvEpoch = "sync.epoch"
	// kvEpochOf is the epoch last seen of a paired desktop (its id after).
	kvEpochOf = "sync.epoch.of."
	// kvLastError is the last sync that failed here: when, and why.
	kvLastError = "sync.last_error"
	// kvRejected are the last changes received that couldn't be saved.
	kvRejected = "sync.rejected"
)

// keptRejects is how many of the changes that couldn't be saved are kept.
const keptRejects = 50

// RejectsShownFor is how long a change that couldn't be saved is still
// mentioned beside the last sync.
const RejectsShownFor = 7 * 24 * time.Hour

// Status is what each device shows of its syncing: the last sync that
// failed (none since the last that worked), and the changes received
// that couldn't be saved.
type Status struct {
	LastError string    // "" when the last sync worked
	ErrorAt   time.Time // when it failed
	Rejected  []Reject  // the latest last
}

// Reject is a change received that couldn't be saved here: left out, so
// the rest of the sync went in.
type Reject struct {
	At    int64  `json:"at"` // unix seconds
	Table string `json:"table"`
	UID   string `json:"uid"`
	Err   string `json:"err"`
}

type lastError struct {
	At  int64  `json:"at"` // unix seconds
	Msg string `json:"msg"`
}

// ReadStatus reads this device's sync status.
func ReadStatus(st *store.Store) (Status, error) {
	var s Status
	var le lastError
	ok, err := st.GetJSON(kvLastError, &le)
	if err != nil {
		return s, err
	}
	if ok {
		s.LastError, s.ErrorAt = le.Msg, time.Unix(le.At, 0)
	}
	if _, err := st.GetJSON(kvRejected, &s.Rejected); err != nil {
		return s, err
	}
	return s, nil
}

// RecentRejects counts the changes that couldn't be saved since a week
// before now.
func (s Status) RecentRejects(now time.Time) int {
	n := 0
	for _, r := range s.Rejected {
		if now.Sub(time.Unix(r.At, 0)) < RejectsShownFor {
			n++
		}
	}
	return n
}

// noteError records a sync that failed; clearError, one that worked.
func noteError(st *store.Store, now time.Time, msg string) {
	b, _ := json.Marshal(lastError{At: now.Unix(), Msg: msg})
	st.SetKV(kvLastError, string(b)) //nolint:errcheck // only shown
}

func clearError(st *store.Store) {
	st.DeleteKV(kvLastError) //nolint:errcheck // only shown
}

// worthNoting: a failure the user should see beside the last sync. Not a
// sync cut short here (the app closing) nor one with nobody to sync with.
func worthNoting(err error) bool {
	return err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ErrNotPaired)
}

// saveRejects adds rs to the changes kept that couldn't be saved, the
// oldest dropped past keptRejects.
func saveRejects(db *sql.DB, rs []Reject) error {
	if len(rs) == 0 {
		return nil
	}
	var all []Reject
	var raw string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, kvRejected).Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	default:
		json.Unmarshal([]byte(raw), &all) //nolint:errcheck // a bad list starts afresh
	}
	all = append(all, rs...)
	if len(all) > keptRejects {
		all = all[len(all)-keptRejects:]
	}
	b, _ := json.Marshal(all)
	_, err = db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, kvRejected, string(b))
	return err
}

// ResetEpoch gives this database's change log a new name: after a
// restore from a backup, whose log goes back to where it was then.
func ResetEpoch(st *store.Store) error {
	return st.SetKV(kvEpoch, newEpoch())
}

// epoch is this database's change log's name, made the first time.
func epoch(st *store.Store) (string, error) {
	v, ok, err := st.GetKV(kvEpoch)
	if err != nil || ok {
		return v, err
	}
	v = newEpoch()
	return v, st.SetKV(kvEpoch, v)
}

func newEpoch() string {
	b := make([]byte, 8)
	rand.Read(b) //nolint:errcheck // never fails (crypto/rand)
	return hex.EncodeToString(b)
}

// lastSeq is the highest number the change log has given a change: a
// cursor past it reads a log that went back (a restore).
func lastSeq(db *sql.DB) (int64, error) {
	var n int64
	err := db.QueryRow(`SELECT coalesce(
		(SELECT seq FROM sqlite_sequence WHERE name = 'sync_changes'),
		(SELECT max(seq) FROM sync_changes), 0)`).Scan(&n)
	return n, err
}
