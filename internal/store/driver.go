//go:build !(android && amd64)

package store

import _ "modernc.org/sqlite"

// The pure-Go SQLite driver: the desktop, and phones (arm64).
const (
	driverName  = "sqlite"
	memoryDSN   = "file::memory:?_pragma=foreign_keys(1)"
	fileOptions = "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
)
