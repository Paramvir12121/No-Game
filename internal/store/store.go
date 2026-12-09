// Package store persists everything in one SQLite database using the
// pure-Go modernc.org/sqlite driver (no cgo); on Android x86_64 the cgo
// one (driver_android_amd64.go).
package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"nogame/internal/system"
)

//go:embed migrations/*.sql
var migrations embed.FS

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// Store wraps the database handle.
type Store struct {
	db *sql.DB
}

// DefaultPath returns %APPDATA%\NoGame\nogame.db (or the OS equivalent),
// the folder asked of Windows rather than read from the variable.
func DefaultPath() (string, error) {
	dir, err := system.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "NoGame", "nogame.db"), nil
}

// Open opens (creating if needed) the database at path and applies
// migrations: No-Game's own, then the shared ones (shared.go), which make a
// checked copy of the database first. Use ":memory:" for tests.
func Open(path string) (*Store, error) { return openStore(path, true) }

// openStore is Open, with the shared migrations or (for tests that need a file as
// No-Game left it before sharing) without.
func openStore(path string, shared bool) (*Store, error) {
	dsn := memoryDSN
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		dsn = "file:" + uriPath(path) + fileOptions
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, err
	}
	// One connection: a desktop app has little concurrency and this rules out
	// SQLITE_BUSY between our own goroutines (and keeps :memory: a single DB).
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if shared {
		if err := s.migrateShared(path, time.Now()); err != nil {
			db.Close()
			return nil, fmt.Errorf("shared database: %w", err)
		}
	}
	return s, nil
}

// uriPath escapes path for a file: URI. SQLite reads ? as the start of the
// options, # as a fragment and %xx as an escaped character, so a folder
// like "Jo#n" would otherwise cut the path short or point elsewhere.
func uriPath(path string) string {
	return strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(filepath.ToSlash(path))
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// DB exposes the handle for packages that run their own read queries.
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		return err
	}
	var cur int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_version`).Scan(&cur); err != nil {
		return err
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	syncFresh := false // the sync migration ran just now
	for _, name := range names {
		base := filepath.Base(name)
		v, err := strconv.Atoi(strings.SplitN(base, "_", 2)[0])
		if err != nil {
			return fmt.Errorf("bad migration name %s", base)
		}
		if v <= cur {
			continue
		}
		body, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("%s: %w", base, err)
		}
		if fix := afterMigration[v]; fix != nil {
			if err := fix(tx); err != nil {
				tx.Rollback()
				return fmt.Errorf("%s: %w", base, err)
			}
		}
		if _, err := tx.Exec(`INSERT INTO schema_version (version) VALUES (?)`, v); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if v == syncVersion {
			syncFresh = true
		}
	}
	if cur >= syncVersion || syncFresh {
		return s.ensureSyncSchema(syncFresh)
	}
	return nil
}

// afterMigration holds data conversions written in Go, run in the same
// transaction right after the migration with that number.
var afterMigration = map[int]func(*sql.Tx) error{
	4:  convertToDailyAndTodos,
	13: moveOldNote,
}

// oldNoteKey is where earlier versions kept their single note (a UI
// preference: JSON text).
const oldNoteKey = "ui.dash.notes"

// moveOldNote makes the note of earlier versions the first note, called
// "Notes", and drops the old setting.
func moveOldNote(tx *sql.Tx) error {
	var raw string
	err := tx.QueryRow(`SELECT value FROM settings WHERE key = ?`, oldNoteKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var body string
	if json.Unmarshal([]byte(raw), &body) != nil {
		body = raw // not JSON: kept as it is rather than lost
	}
	if strings.TrimSpace(body) != "" {
		now := time.Now().Unix()
		if _, err := tx.Exec(`INSERT INTO notes (title, body, created_at, updated_at) VALUES ('Notes', ?, ?, ?)`,
			body, now, now); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`DELETE FROM settings WHERE key = ?`, oldNoteKey)
	return err
}

// convertToDailyAndTodos fills the task history from completed tasks (on
// their local completion day) and turns the old repeating tasks into daily
// tasks: done copies of past occurrences become completed to-dos, and the
// open ones lose their due date (a daily task is due every day it is on).
func convertToDailyAndTodos(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT id, title, recurrence, completed_at FROM tasks WHERE status = 'done' AND completed_at IS NOT NULL`)
	if err != nil {
		return err
	}
	type done struct {
		id    int64
		title string
		daily bool
		at    int64
	}
	var list []done
	for rows.Next() {
		var d done
		var rec string
		if err := rows.Scan(&d.id, &d.title, &rec, &d.at); err != nil {
			rows.Close()
			return err
		}
		d.daily = rec != ""
		list = append(list, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range list {
		day := time.Unix(d.at, 0).Format(DayLayout)
		if _, err := tx.Exec(`INSERT OR IGNORE INTO task_log (task_id, title, daily, day, status, at) VALUES (?, ?, ?, ?, 'done', ?)`,
			d.id, d.title, b2i(d.daily), day, d.at); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE tasks SET recurrence = '' WHERE status = 'done'`); err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE tasks SET due_at = NULL, reminded_at = NULL WHERE recurrence <> ''`)
	return err
}

// tx runs fn in a transaction.
func (s *Store) tx(fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// unix converts t to a nullable unix timestamp.
func unix(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Unix()
}

// fromUnix converts a nullable unix timestamp to time (zero when NULL).
func fromUnix(n sql.NullInt64) time.Time {
	if !n.Valid {
		return time.Time{}
	}
	return time.Unix(n.Int64, 0)
}

// nullID maps 0 to NULL for optional foreign keys.
func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
