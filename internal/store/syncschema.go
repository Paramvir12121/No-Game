package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// The sync migration (0016_sync.sql) changed while it was being built: a
// database that ran an earlier version of it lacks what came later (the
// pickups and app_labels tables, devices' columns, newer triggers), and
// the migration never runs twice. ensureSyncSchema brings such a database
// up to the current version, once: it remembers which version it has (a
// hash of the migration) in sync_schema.

const (
	syncMigration = "migrations/0016_sync.sql"
	syncVersion   = 16
)

func syncSchemaHash() (string, []byte, error) {
	body, err := migrations.ReadFile(syncMigration)
	if err != nil {
		return "", nil, err
	}
	// The same on every system: a Windows checkout may have CRLF lines.
	body = []byte(strings.ReplaceAll(string(body), "\r\n", "\n"))
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:]), body, nil
}

// ensureSyncSchema repairs the sync schema if it is from another version
// of the migration. fresh: the migration has just run, so it's current.
func (s *Store) ensureSyncSchema(fresh bool) error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS sync_schema (hash TEXT NOT NULL)`); err != nil {
		return err
	}
	want, body, err := syncSchemaHash()
	if err != nil {
		return err
	}
	var have string
	err = s.db.QueryRow(`SELECT hash FROM sync_schema`).Scan(&have)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if have == want {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !fresh {
		if err := repairSync(tx, string(body)); err != nil {
			return fmt.Errorf("bringing the sync tables up to date: %w", err)
		}
	}
	if _, err := tx.Exec(`DELETE FROM sync_schema`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO sync_schema (hash) VALUES (?)`, want); err != nil {
		return err
	}
	return tx.Commit()
}

// sqlStatements splits the migration into its statements: one ends at a
// line ending in ";", a trigger at its "END;". Comments are left out.
func sqlStatements(body string) []string {
	var out []string
	var cur []string
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if len(cur) == 0 && (t == "" || strings.HasPrefix(t, "--")) {
			continue
		}
		cur = append(cur, line)
		trigger := strings.HasPrefix(strings.TrimSpace(cur[0]), "CREATE TRIGGER")
		if (trigger && t == "END;") || (!trigger && strings.HasSuffix(t, ";")) {
			out = append(out, strings.Join(cur, "\n"))
			cur = nil
		}
	}
	return out
}

var (
	reCreateTable = regexp.MustCompile(`^CREATE TABLE (\w+) \(`)
	reAddColumn   = regexp.MustCompile(`^ALTER TABLE (\w+) ADD COLUMN (\w+) `)
	reIndex       = regexp.MustCompile(`^CREATE (UNIQUE )?INDEX (\w+) `)
	reTrigger     = regexp.MustCompile(`^CREATE TRIGGER (\w+) `)
	reBackfill    = regexp.MustCompile(`^(?:UPDATE (\w+) SET uid = |INSERT INTO sync_changes .* FROM (\w+)( WHERE.*)?;$)`)
)

// repairSync runs the migration's statements so each is done once:
// tables, columns and indexes only if missing; triggers replaced (and
// those it no longer has dropped); a table's backfill (its rows' uids,
// and their entries in the change log) only if its uid column was just
// added. The rows already synced keep their uids.
func repairSync(tx *sql.Tx, body string) error {
	newUID := map[string]bool{} // tables whose uid column is added here
	triggers := map[string]bool{}
	for _, st := range sqlStatements(body) {
		first := strings.TrimSpace(strings.SplitN(st, "\n", 2)[0])
		var err error
		switch {
		case reCreateTable.MatchString(first):
			err = ensureTable(tx, reCreateTable.FindStringSubmatch(first)[1], st)
		case reAddColumn.MatchString(first):
			m := reAddColumn.FindStringSubmatch(first)
			var has bool
			if has, err = hasColumn(tx, m[1], m[2]); err == nil && !has {
				_, err = tx.Exec(st)
				if m[2] == "uid" {
					newUID[m[1]] = true
				}
			}
		case reIndex.MatchString(first):
			m := reIndex.FindStringSubmatch(first)
			_, err = tx.Exec(strings.Replace(st, "INDEX "+m[2], "INDEX IF NOT EXISTS "+m[2], 1))
		case reTrigger.MatchString(first):
			name := reTrigger.FindStringSubmatch(first)[1]
			triggers[name] = true
			if _, err = tx.Exec("DROP TRIGGER IF EXISTS " + name); err == nil {
				_, err = tx.Exec(st)
			}
		case reBackfill.MatchString(first):
			m := reBackfill.FindStringSubmatch(first)
			if newUID[m[1]+m[2]] {
				_, err = tx.Exec(st)
			}
		case strings.HasPrefix(first, "INSERT INTO devices "):
			_, err = tx.Exec(`INSERT INTO devices (id, self) SELECT lower(hex(randomblob(16))), 1 WHERE NOT EXISTS (SELECT 1 FROM devices WHERE self = 1)`)
		case strings.HasPrefix(first, "INSERT INTO sync_clock "):
			_, err = tx.Exec(`INSERT INTO sync_clock (floor) SELECT 0 WHERE NOT EXISTS (SELECT 1 FROM sync_clock)`)
		case strings.HasPrefix(first, "UPDATE sync_clock "):
			_, err = tx.Exec(st)
		default:
			return fmt.Errorf("a statement the repair doesn't know: %.60s", first)
		}
		if err != nil {
			return fmt.Errorf("%.60s: %w", first, err)
		}
	}
	// Triggers an earlier version had and this one doesn't.
	rows, err := tx.Query(`SELECT name FROM sqlite_master WHERE type = 'trigger' AND name LIKE '%\_sync\_%' ESCAPE '\'`)
	if err != nil {
		return err
	}
	var old []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		if !triggers[n] {
			old = append(old, n)
		}
	}
	rows.Close()
	for _, n := range old {
		if _, err := tx.Exec("DROP TRIGGER " + n); err != nil {
			return err
		}
	}
	return nil
}

// ensureTable makes a table the migration makes, or adds the columns it
// lacks (each declared with a default, or nullable, so it can be added).
func ensureTable(tx *sql.Tx, name, create string) error {
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		_, err := tx.Exec(create)
		return err
	}
	lines := strings.Split(create, "\n")
	for _, l := range lines[1:] {
		def := strings.TrimSuffix(strings.TrimSpace(l), ",")
		f := strings.Fields(def)
		if len(f) < 2 || def == ");" || strings.HasPrefix(def, "UNIQUE") || strings.HasPrefix(def, "PRIMARY KEY") || strings.HasPrefix(def, ")") {
			continue
		}
		has, err := hasColumn(tx, name, f[0])
		if err != nil {
			return err
		}
		if !has {
			if _, err := tx.Exec("ALTER TABLE " + name + " ADD COLUMN " + def); err != nil {
				return err
			}
		}
	}
	return nil
}

func hasColumn(tx *sql.Tx, table, col string) (bool, error) {
	rows, err := tx.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return false, err
		}
		if strings.EqualFold(n, col) {
			return true, nil
		}
	}
	return false, rows.Err()
}
