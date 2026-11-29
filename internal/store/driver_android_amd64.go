//go:build android && amd64

package store

import _ "github.com/mattn/go-sqlite3"

// Android on x86_64 (the emulator) runs apps under a system-call filter
// that refuses the old calls (open, stat, lstat, mkdir…) modernc's libc
// makes on linux/amd64; it kills the app. The cgo driver goes through
// Android's own C library, which only makes the calls allowed. (On arm64
// those old calls don't exist, so phones keep the pure-Go driver.)
const (
	driverName  = "sqlite3"
	memoryDSN   = "file::memory:?_foreign_keys=1"
	fileOptions = "?_foreign_keys=1&_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL"
)
