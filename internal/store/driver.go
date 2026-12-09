//go:build !(android && amd64)

package store

import _ "modernc.org/sqlite"

// The pure-Go SQLite driver: the desktop, and phones (arm64).
//
// temp_store(memory): SQLite's temporary data (a savepoint's journal, a
// sort) stays in memory. Otherwise it may want a temporary file, and on
// Android an app has no folder it can find for one (no TMPDIR, /tmp or
// /var/tmp): the write fails with "disk I/O error (6410)",
// SQLITE_IOERR_GETTEMPPATH, and a sync that met it failed every time.
const (
	driverName  = "sqlite"
	memoryDSN   = "file::memory:?_pragma=foreign_keys(1)&_pragma=temp_store(memory)"
	fileOptions = "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=temp_store(memory)"
)
