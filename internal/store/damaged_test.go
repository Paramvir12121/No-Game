package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A file written over the database is told apart from other errors, and
// set aside (with its -wal) so a new database opens in its place.
func TestDamagedDatabaseSetAside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nogame.db")
	os.WriteFile(path, []byte("not a database: written over it on purpose"), 0o644)
	_, err := Open(path)
	if err == nil || !Unreadable(err) {
		t.Fatalf("open: %v", err)
	}
	os.WriteFile(path+"-wal", []byte("x"), 0o644)
	if Unreadable(errors.New("disk I/O error")) || Unreadable(nil) {
		t.Fatal("other errors aren't a damaged database")
	}
	aside, err := SetAside(path, time.Date(2026, 10, 21, 15, 30, 0, 0, time.Local))
	if err != nil || filepath.Base(aside) != "nogame.db.damaged-20261021-153000" {
		t.Fatalf("aside: %q, %v", aside, err)
	}
	if b, _ := os.ReadFile(aside); string(b) != "not a database: written over it on purpose" {
		t.Fatal("the old file is kept")
	}
	if _, err := os.Stat(aside + "-wal"); err != nil {
		t.Fatal("its -wal goes with it")
	}
	st, err := Open(path)
	if err != nil {
		t.Fatalf("a new database: %v", err)
	}
	st.Close()
}
