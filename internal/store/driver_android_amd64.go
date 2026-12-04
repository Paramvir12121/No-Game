//go:build android && amd64

package store

import (
	"database/sql"

	"github.com/mattn/go-sqlite3"
)

// The cgo driver has no option for temp_store in its connection string,
// so each connection sets it as it opens (see driver.go for why).
func init() {
	sql.Register(driverName, &sqlite3.SQLiteDriver{ConnectHook: func(c *sqlite3.SQLiteConn) error {
		_, err := c.Exec("PRAGMA temp_store = MEMORY", nil)
		return err
	}})
}

// Android on x86_64 (the emulator) runs apps under a system-call filter
// that refuses the old calls (open, stat, lstat, mkdir…) modernc's libc
// makes on linux/amd64; it kills the app. The cgo driver goes through
// Android's own C library, which only makes the calls allowed. (On arm64
// those old calls don't exist, so phones keep the pure-Go driver.)
const (
	driverName  = "sqlite3_nogame"
	memoryDSN   = "file::memory:?_foreign_keys=1"
	fileOptions = "?_foreign_keys=1&_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL"
)
