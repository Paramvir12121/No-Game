package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// The database is shared with Voxel Study (docs/shared-database.md). Its
// shared tables are changed by "shared migrations", kept apart from
// No-Game's own numbered migrations and recorded by name in
// schema_migrations ("shared/0001", ...), so either app can bring the file
// up to date.
//
// No-Game's data matters more than anything here, so the shared migrations
// follow three rules, each checked:
//
//  1. Additive only. A shared migration may create tables and indexes and
//     add columns; it may not drop, rename, delete, update or replace
//     anything (additiveOnly refuses it before it runs).
//  2. A verified copy first. Before the first shared migration that a file
//     with data needs, a copy of the whole database is made beside it
//     (nogame.db.before-shared-<date>) and checked: it opens, passes
//     SQLite's integrity check, and holds as many rows in every table as
//     the database does. If the copy can't be made or checked, nothing is
//     changed and No-Game says why.
//  3. All or nothing. Each migration runs in one transaction with the record
//     that it ran.

//go:embed shared/*.sql
var sharedMigrations embed.FS

// sharedSums lists each shared migration's SHA-256. Voxel Study keeps the same files and the
// same list; a test in each repository checks the files against it, so the two can't drift.
//
//go:embed shared/SUMS
var sharedSums string

// ErrNewerShared means the file has a shared migration this build doesn't
// know and that isn't marked compatible: the other app is newer, and
// writing could damage what it changed. Update No-Game.
var ErrNewerShared = errors.New("the database was updated by a newer version of Voxel Study or No-Game; update No-Game to use it")

// sharedMigration is one shared migration: its name ("shared/0001") and SQL.
type sharedMigration struct {
	id, body string
}

func loadShared() ([]sharedMigration, error) {
	names, err := fs.Glob(sharedMigrations, "shared/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var out []sharedMigration
	for _, name := range names {
		body, err := sharedMigrations.ReadFile(name)
		if err != nil {
			return nil, err
		}
		id := "shared/" + strings.SplitN(filepath.Base(name), "_", 2)[0]
		out = append(out, sharedMigration{id: id, body: string(body)})
	}
	return out, nil
}

// forbidden matches a statement that changes or removes what is there: only
// additions are allowed in a shared migration.
var forbidden = regexp.MustCompile(`(?i)\b(DROP|DELETE|UPDATE|REPLACE|RENAME|VACUUM|TRUNCATE|ATTACH|DETACH|PRAGMA)\b`)

// fkRule matches a foreign key's ON DELETE or ON UPDATE rule: part of making
// a table, not a statement (Voxel Study's check allows it too).
var fkRule = regexp.MustCompile(`(?i)\bON\s+(DELETE|UPDATE)\b`)

// additiveOnly returns an error if a shared migration's SQL (comments left
// out) does anything but add.
func additiveOnly(body string) error {
	var code strings.Builder
	for _, line := range strings.Split(body, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		code.WriteString(line)
		code.WriteString("\n")
	}
	if m := forbidden.FindString(fkRule.ReplaceAllString(code.String(), "")); m != "" {
		return fmt.Errorf("a shared migration may only add, but it has %s", strings.ToUpper(m))
	}
	return nil
}

// compatible reports whether a migration says older apps may keep writing.
func compatible(body string) bool {
	first, _, _ := strings.Cut(body, "\n")
	return strings.EqualFold(strings.TrimSpace(first), "-- compatible: yes")
}

// migrateShared applies the shared migrations this file lacks. path is the
// database file (":memory:" for tests: no copy is made).
func (s *Store) migrateShared(path string, now time.Time) error {
	list, err := loadShared()
	if err != nil {
		return err
	}
	for _, m := range list {
		if err := additiveOnly(m.body); err != nil {
			return fmt.Errorf("%s: %w", m.id, err)
		}
	}
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		id         TEXT PRIMARY KEY,
		applied_at INTEGER NOT NULL,
		compatible INTEGER NOT NULL DEFAULT 1
	)`); err != nil {
		return err
	}
	applied := map[string]bool{}
	rows, err := s.db.Query(`SELECT id, compatible FROM schema_migrations WHERE id LIKE 'shared/%'`)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, m := range list {
		known[m.id] = true
	}
	var newer error
	for rows.Next() {
		var id string
		var compat bool
		if err := rows.Scan(&id, &compat); err != nil {
			rows.Close()
			return err
		}
		applied[id] = true
		if !known[id] && !compat {
			newer = ErrNewerShared
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if newer != nil {
		return newer
	}
	var pending []sharedMigration
	for _, m := range list {
		if !applied[m.id] {
			pending = append(pending, m)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if path != ":memory:" {
		has, err := s.hasData()
		if err != nil {
			return err
		}
		if has {
			// The other app may be bringing the file up to date at the same
			// moment: its change lands between the copy and the check, and the
			// check (rightly) refuses the copy. Look again: if it has applied
			// them all, nothing is left to do here (it made its own copy
			// first); otherwise try the copy again, a few times.
			for try := 1; ; try++ {
				_, err := s.safetyCopy(path, now)
				if err == nil {
					break
				}
				left, lerr := s.pendingShared(list)
				if lerr != nil {
					return lerr
				}
				if len(left) == 0 {
					return nil
				}
				if try == 3 {
					return fmt.Errorf("nothing was changed: a safe copy of the database couldn't be made first (%w)", err)
				}
				pending = left
				time.Sleep(200 * time.Millisecond)
			}
		}
	}
	for _, m := range pending {
		if err := s.applyShared(m, now); err != nil {
			return fmt.Errorf("%s: %w", m.id, err)
		}
	}
	return nil
}

// pendingShared returns the migrations of list not yet recorded.
func (s *Store) pendingShared(list []sharedMigration) ([]sharedMigration, error) {
	rows, err := s.db.Query(`SELECT id FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	done := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		done[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []sharedMigration
	for _, m := range list {
		if !done[m.id] {
			out = append(out, m)
		}
	}
	return out, nil
}

// applyShared runs one migration with its record, in one transaction that
// takes the write lock at once (BEGIN IMMEDIATE), so two apps opening the
// file together can't both run it: the second finds it recorded and skips it.
func (s *Store) applyShared(m sharedMigration, now time.Time) error {
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			conn.ExecContext(ctx, `ROLLBACK`)
		}
	}()
	var n int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE id = ?`, m.id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		if _, err := conn.ExecContext(ctx, m.body); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO schema_migrations (id, applied_at, compatible) VALUES (?, ?, ?)`,
			m.id, now.Unix(), compatible(m.body)); err != nil {
			return err
		}
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return err
	}
	done = true
	return nil
}

// hasData reports whether any table holds a row (a new, empty file needs no copy).
func (s *Store) hasData() (bool, error) {
	counts, err := tableCounts(s.db)
	if err != nil {
		return false, err
	}
	for name, n := range counts {
		switch name {
		case "schema_version", "schema_migrations", "devices", "sync_clock", "sync_schema":
			// Bookkeeping every new database has (its own device id, the sync clock): not data.
			continue
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

// safetyCopy writes the whole database to path.before-shared-<date> and
// checks the copy against the database; on any doubt the copy is removed
// and an error returned. It returns the copy's name.
func (s *Store) safetyCopy(path string, now time.Time) (string, error) {
	stamp := now.Format("20060102-150405")
	copyPath := path + ".before-shared-" + stamp
	for n := 2; exists(copyPath); n++ { // never over a copy kept before
		copyPath = fmt.Sprintf("%s.before-shared-%s-%d", path, stamp, n)
	}
	if err := s.BackupTo(copyPath); err != nil {
		return "", err
	}
	if err := checkCopy(s.db, copyPath); err != nil {
		os.Remove(copyPath)
		return "", err
	}
	return copyPath, nil
}

// checkCopy is verifyCopy (tests replace it to see a bad copy refused).
var checkCopy = verifyCopy

// verifyCopy checks that the file at copyPath opens, passes SQLite's
// integrity check and has the same tables, with the same number of rows
// each, as live.
func verifyCopy(live *sql.DB, copyPath string) error {
	cp, err := sql.Open(driverName, "file:"+uriPath(copyPath)+"?mode=ro")
	if err != nil {
		return err
	}
	defer cp.Close()
	var check string
	if err := cp.QueryRow(`PRAGMA integrity_check`).Scan(&check); err != nil {
		return fmt.Errorf("the copy can't be read: %w", err)
	}
	if check != "ok" {
		return fmt.Errorf("the copy failed its integrity check: %s", check)
	}
	want, err := tableCounts(live)
	if err != nil {
		return err
	}
	got, err := tableCounts(cp)
	if err != nil {
		return err
	}
	for name, n := range want {
		if got[name] != n {
			return fmt.Errorf("the copy has %d rows in %s, the database %d", got[name], name, n)
		}
	}
	if len(got) != len(want) {
		return fmt.Errorf("the copy has %d tables, the database %d", len(got), len(want))
	}
	return nil
}

// tableCounts returns the number of rows in each table of a database.
func tableCounts(db *sql.DB) (map[string]int64, error) {
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, n := range names {
		var c int64
		if err := db.QueryRow(`SELECT COUNT(*) FROM "` + strings.ReplaceAll(n, `"`, `""`) + `"`).Scan(&c); err != nil {
			return nil, err
		}
		out[n] = c
	}
	return out, nil
}

// CheckShared tries the shared migrations on a copy of the database at path
// and reports, table by table, that every row came through unchanged. The
// database itself is only read (opened read-only, copied with VACUUM INTO):
// it is never written. The copy is made in a new folder under tmp and
// removed after. It is for checking real data before upgrading:
// NoGame.exe --check-shared.
func CheckShared(path, tmp string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(tmp, "nogame-check-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	live, err := sql.Open(driverName, "file:"+uriPath(path)+"?mode=ro")
	if err != nil {
		return "", err
	}
	trial := filepath.Join(dir, "nogame.db")
	_, err = live.Exec(`VACUUM INTO ?`, trial)
	live.Close()
	if err != nil {
		return "", fmt.Errorf("copying the database: %w", err)
	}
	db, err := sql.Open(driverName, "file:"+uriPath(trial)+"?mode=ro")
	if err != nil {
		return "", err
	}
	cols, err := tableColumns(db)
	if err != nil {
		db.Close()
		return "", err
	}
	before, err := digests(db, cols)
	db.Close()
	if err != nil {
		return "", err
	}
	s, err := Open(trial)
	if err != nil {
		return "", fmt.Errorf("the shared migrations failed on the copy (your database is untouched): %w", err)
	}
	after, err := digests(s.db, cols)
	s.Close()
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(before))
	for n := range before {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	bad := 0
	for _, n := range names {
		mark := "same"
		if after[n] != before[n] {
			mark = "CHANGED"
			bad++
		}
		fmt.Fprintf(&b, "%-24s %7d rows  %s\n", n, before[n].rows, mark)
	}
	if bad > 0 {
		return b.String(), fmt.Errorf("%d table(s) would change: don't upgrade, and report this", bad)
	}
	return b.String(), nil
}

// digest is a table's row count and a hash of all its rows (the given
// columns, each value with its type, in a fixed order).
type digest struct {
	rows int64
	sum  string
}

func tableColumns(db *sql.DB) (map[string][]string, error) {
	counts, err := tableCounts(db)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for table := range counts {
		rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				rows.Close()
				return nil, err
			}
			out[table] = append(out[table], c)
		}
		rows.Close()
	}
	return out, nil
}

func digests(db *sql.DB, cols map[string][]string) (map[string]digest, error) {
	out := map[string]digest{}
	q := func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
	for table, cs := range cols {
		vals, order := make([]string, len(cs)), make([]string, len(cs))
		for i, c := range cs {
			vals[i] = "typeof(" + q(c) + ") || ':' || quote(" + q(c) + ")"
			order[i] = q(c)
		}
		rows, err := db.Query("SELECT " + strings.Join(vals, " || '|' || ") + " FROM " + q(table) + " ORDER BY " + strings.Join(order, ", "))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", table, err)
		}
		h := sha256.New()
		var n int64
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				rows.Close()
				return nil, err
			}
			h.Write([]byte(line))
			h.Write([]byte{0})
			n++
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		out[table] = digest{rows: n, sum: hex.EncodeToString(h.Sum(nil))}
	}
	return out, nil
}
