package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrNotNoGame is returned by Inspect for a file that isn't a No-Game
// database.
var ErrNotNoGame = errors.New("isn't a No-Game database")

// BackupTo writes a consistent copy of the database to path with SQLite's
// VACUUM INTO: it reads the database as of one moment, even while the app
// keeps writing, which copying the live file (and its WAL) would not. path
// must not exist yet.
func (s *Store) BackupTo(path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	if _, err := s.db.Exec(`VACUUM INTO ?`, path); err != nil {
		os.Remove(path)
		return fmt.Errorf("copying the database: %w", err)
	}
	return nil
}

// SchemaVersion is the newest database version this build knows (the
// number of its last migration).
func SchemaVersion() int {
	names, _ := fs.Glob(migrations, "migrations/*.sql")
	v := 0
	for _, name := range names {
		if n, err := strconv.Atoi(strings.SplitN(filepath.Base(name), "_", 2)[0]); err == nil && n > v {
			v = n
		}
	}
	return v
}

// Inspect opens the database at path read-only, without migrating it, and
// returns its schema version. It fails if the file isn't an SQLite
// database, is damaged, or isn't No-Game's (ErrNotNoGame).
func Inspect(path string) (int, error) {
	if _, err := os.Stat(path); err != nil {
		return 0, err
	}
	db, err := sql.Open(driverName, "file:"+uriPath(path)+"?mode=ro")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var check string
	if err := db.QueryRow(`PRAGMA quick_check`).Scan(&check); err != nil {
		return 0, fmt.Errorf("the database can't be read: %w", err)
	}
	if check != "ok" {
		return 0, fmt.Errorf("the database is damaged: %s", check)
	}
	// Every No-Game database has these from its first version on.
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table'
		AND name IN ('schema_version', 'settings', 'tasks', 'block_lists')`).Scan(&n); err != nil {
		return 0, err
	}
	if n != 4 {
		return 0, ErrNotNoGame
	}
	var v int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_version`).Scan(&v); err != nil {
		return 0, err
	}
	if v == 0 {
		return 0, ErrNotNoGame
	}
	return v, nil
}
