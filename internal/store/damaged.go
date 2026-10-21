package store

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// SQLite's result codes for a file that isn't a database it can read.
const (
	sqliteCorrupt = 11 // SQLITE_CORRUPT
	sqliteNotADB  = 26 // SQLITE_NOTADB
)

// Unreadable reports whether err (from Open) means the file isn't a
// database SQLite can read: damaged, or something else written over it.
// Other errors (a file in use, a folder that can't be written) are not.
func Unreadable(err error) bool {
	var e interface{ Code() int }
	if !errors.As(err, &e) {
		return false
	}
	switch e.Code() & 0xff { // the primary code, without the extended bits
	case sqliteCorrupt, sqliteNotADB:
		return true
	}
	return false
}

// SetAside renames the database at path, and its -wal and -shm files, to
// path.damaged-<now> (and its -wal and -shm), so a new one can be made in
// its place while the old one is kept. It returns the new name.
func SetAside(path string, now time.Time) (string, error) {
	aside := path + ".damaged-" + now.Format("20060102-150405")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		err := os.Rename(path+suffix, aside+suffix)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("setting %s aside: %w", path+suffix, err)
		}
	}
	return aside, nil
}
