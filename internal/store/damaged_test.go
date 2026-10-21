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

// Setting aside is all or nothing: a file that can't be moved puts back
// those that were, so no -wal is left for a new database. A copy kept
// before is never written over.
func TestSetAsideAllOrNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nogame.db")
	now := time.Date(2026, 10, 21, 15, 30, 0, 0, time.Local)
	write := func() {
		os.WriteFile(path, []byte("db"), 0o644)
		os.WriteFile(path+"-wal", []byte("wal"), 0o644)
		os.WriteFile(path+"-shm", []byte("shm"), 0o644)
	}
	write()
	first, err := SetAside(path, now)
	if err != nil {
		t.Fatal(err)
	}
	write()
	second, err := SetAside(path, now) // the same second
	if err != nil || second == first {
		t.Fatalf("second: %q, %v", second, err)
	}
	if b, _ := os.ReadFile(first + "-wal"); string(b) != "wal" {
		t.Fatal("the first copy is kept as it was")
	}
	write()
	// The -shm can't be moved: a folder with something in it is in its way.
	third := path + ".damaged-" + now.Format("20060102-150405") + "-3"
	os.MkdirAll(filepath.Join(third+"-shm", "x"), 0o755)
	if _, err := SetAside(path, now); err == nil {
		t.Fatal("expected an error")
	}
	for _, s := range []string{"", "-wal", "-shm"} {
		if _, err := os.Stat(path + s); err != nil {
			t.Fatalf("nogame.db%s must be put back", s)
		}
	}
}
