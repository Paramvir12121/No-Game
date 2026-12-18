package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fill puts rows in every table of a No-Game database, as No-Game left it
// before sharing (all its own migrations, no shared ones), and fails if a
// table is left empty: a table added later must be filled here too, so the
// check below covers it.
func fill(t *testing.T, path string) {
	t.Helper()
	s, err := openStore(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stmts := []string{
		`INSERT INTO settings (key, value) VALUES ('settings', '{"FocusMin":50,"Password":"secret"}'), ('first.use', '1700000000'), ('focus.state', '{"phase":"focus"}')`,
		`INSERT INTO apps (display_name, exe_name, category) VALUES ('Steam', 'steam.exe', 'distracting'), ('Code', 'code.exe', 'productive')`,
		`INSERT INTO block_lists (name, color) VALUES ('Games', '#c33'), ('Social', '')`,
		`INSERT INTO block_rules (list_id, kind, value) VALUES (1, 'exe_name', 'steam.exe'), (1, 'glob', '*launcher*.exe'), (2, 'website', 'reddit.com')`,
		`INSERT INTO projects (name, color, archived) VALUES ('Old project', '', 1)`,
		`INSERT INTO tasks (title, notes, priority, estimate_pomos, due_at, status, sort_order, recurrence, created_at, completed_at) VALUES
			('Essay draft', 'intro first, ünïcödé ✓', 3, 4, 1795000000, 'todo', 1.5, '', 1700000000, NULL),
			('Flashcards', '', 0, 0, NULL, 'todo', 2, 'weekly:1,3,5', 1700000100, NULL),
			('Done thing', '', 1, 1, NULL, 'done', 3, '', 1700000200, 1700003000)`,
		`INSERT INTO subtasks (task_id, title, done, sort_order) VALUES (1, 'Outline', 1, 1), (1, 'Write', 0, 2)`,
		`INSERT INTO task_log (task_id, title, daily, day, status, at) VALUES (3, 'Done thing', 0, '2026-11-01', 'done', 1700003000), (2, 'Flashcards', 1, '2026-11-02', 'missed', 1700090000)`,
		`INSERT INTO schedules (title, color, days_mask, start_min, end_min, block_list_id, task_id, auto_start_focus, strict, enabled, priority, shown_from, ended_at) VALUES
			('Mornings', '#36c', 62, 540, 720, 1, 1, 1, 1, 1, 2, 0, 0)`,
		`INSERT INTO schedule_exceptions (schedule_id, date, skipped_at) VALUES (1, '2026-11-20', 1700500000)`,
		`INSERT INTO overrides (source, source_id, created_at, until_at, reason) VALUES ('schedule', 1, 1700000000, 1700003600, 'meeting')`,
		`INSERT INTO focus_sessions (task_id, kind, mode, planned_sec, started_at, ended_at, actual_sec, paused_sec, completed, interrupt_reason, heartbeat_at) VALUES
			(1, 'focus', '', 1500, 1700000000, 1700001500, 1500, 0, 1, '', 1700001500),
			(NULL, 'short', '', 300, 1700001500, 1700001800, 300, 0, 1, '', 1700001800),
			(2, 'focus', 'flow', 3600, 1700002000, NULL, 0, 0, 0, '', 1700002600)`,
		`INSERT INTO time_entries (task_id, source, source_id, start_at, end_at, seconds, heartbeat_at) VALUES (1, 'focus', 1, 1700000000, 1700001500, 1500, 1700001500)`,
		`INSERT INTO block_events (at, exe, pid, proc_created_at, action, source, source_id, ok) VALUES (1700000100, 'steam.exe', 4242, 1699999999, 'terminate', 'schedule', 1, 1)`,
		`INSERT INTO app_usage (day, exe, seconds) VALUES ('2026-11-01', 'code.exe', 7200), ('2026-11-01', 'steam.exe', 60)`,
		`INSERT INTO site_usage (day, site, seconds) VALUES ('2026-11-01', 'github.com', 1800)`,
		`INSERT INTO site_categories (site, category) VALUES ('reddit.com', 'distracting')`,
		`INSERT INTO music_tracks (title, artist, album, file, hash, duration_ms, gain, cover, favourite, added_at, sort_order) VALUES ('Rain', 'Someone', '', 'a1.mp3', 'h1', 180000, 0.8, 'a1.jpg', 1, 1700000000, 1)`,
		`INSERT INTO music_playlists (name, created_at, used_at) VALUES ('Study', 1700000000000, 1700000500000)`,
		`INSERT INTO music_playlist_tracks (playlist_id, track_id, sort_order) VALUES (1, 1, 1)`,
		`INSERT INTO pending_changes (kind, target, key, label, payload, created_at, due_at) VALUES ('delete_list', 2, '', 'Delete Social', '{}', 1700000000, 1700086400)`,
		`INSERT INTO unlocks (at, action, label, reason) VALUES (1700000000, 'password', 'Unlocked settings', 'changing a schedule')`,
		`INSERT INTO notes (title, body, pinned, created_at, updated_at, deleted_at) VALUES ('Notes', 'remember: chapter 4', 1, 1700000000, 1700000300, NULL), ('Old', 'gone', 0, 1, 2, 3)`,
		`INSERT INTO break_returns (break_kind, mode, ended_at, closed_at, outcome) VALUES ('short', '', 1700001800, 1700001900, 'started')`,
		// The phone's (sync, migrations 16 to 18).
		`INSERT INTO devices (id, name, kind, self, cert_sha256, addrs, pulled_seq, pushed_seq, paired_at, last_sync_at) VALUES ('phone1', 'Pixel', 'android', 0, 'ab12', '192.168.1.5:7777', 12, 34, 1700000000, 1700005000)`,
		`INSERT INTO pickups (at) VALUES (1700000500)`,
		`INSERT INTO app_labels (app, label) VALUES ('com.google.android.youtube', 'YouTube')`,
		`INSERT INTO device_app_usage (device_id, day, app, label, seconds) VALUES ('phone1', '2026-11-01', 'com.google.android.youtube', 'YouTube', 900)`,
		`INSERT INTO phone_app_categories (app, category, at) VALUES ('com.google.android.youtube', 'distracting', 1700000000)`,
	}
	for _, q := range stmts {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q[:40], err)
		}
	}
	counts, err := tableCounts(s.db)
	if err != nil {
		t.Fatal(err)
	}
	for name, n := range counts {
		if n == 0 {
			t.Fatalf("table %s has no rows: add some to fill(), so the shared migrations are checked against it", name)
		}
	}
}

// snapshot reads every row of every table, each value as text with its
// type, ordered by every column: two equal snapshots hold exactly the same data.
// Only the columns in cols (by table) are read, when given.
func snapshot(t *testing.T, db *sql.DB, cols map[string][]string) map[string][]string {
	t.Helper()
	if cols == nil {
		cols = columns(t, db)
	}
	out := map[string][]string{}
	for table, cs := range cols {
		quoted := make([]string, len(cs))
		for i, c := range cs {
			quoted[i] = fmt.Sprintf(`typeof("%s") || ':' || quote("%s")`, c, c)
		}
		rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM "%s" ORDER BY %s`, strings.Join(quoted, ` || '|' || `), table, strings.Join(func() []string {
			o := make([]string, len(cs))
			for i, c := range cs {
				o[i] = `"` + c + `"`
			}
			return o
		}(), ", ")))
		if err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			out[table] = append(out[table], line)
		}
		rows.Close()
	}
	return out
}

// columns lists each table's columns.
func columns(t *testing.T, db *sql.DB) map[string][]string {
	t.Helper()
	counts, err := tableCounts(db)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for table := range counts {
		rows, err := db.Query(fmt.Sprintf(`SELECT name FROM pragma_table_info('%s')`, table))
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var c string
			rows.Scan(&c)
			out[table] = append(out[table], c)
		}
		rows.Close()
	}
	return out
}

func readOnly(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+uriPath(path)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func copies(t *testing.T, path string) []string {
	t.Helper()
	m, _ := filepath.Glob(path + ".before-shared-*")
	return m
}

func TestSharingKeepsEveryRowOfNoGame(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nogame.db")
	fill(t, path)
	before := readOnly(t, path)
	cols := columns(t, before)
	want := snapshot(t, before, cols)
	before.Close()

	s, err := Open(path) // the shared migrations run here
	if err != nil {
		t.Fatal(err)
	}
	// Every table, every row, every column No-Game had: exactly as it was.
	if got := snapshot(t, s.db, cols); !reflect.DeepEqual(got, want) {
		for table := range want {
			if !reflect.DeepEqual(got[table], want[table]) {
				t.Errorf("%s changed:\n was %v\n now %v", table, want[table], got[table])
			}
		}
		t.Fatal("the shared migrations changed No-Game's data")
	}
	// No table of No-Game's lost a column, and the new columns are there.
	now := columns(t, s.db)
	for table, cs := range cols {
		for _, c := range cs {
			if !contains(now[table], c) {
				t.Errorf("%s lost its column %s", table, c)
			}
		}
	}
	for _, c := range []string{"intent", "outcome", "activity", "app"} {
		if !contains(now["focus_sessions"], c) {
			t.Errorf("focus_sessions has no %s", c)
		}
	}
	// No-Game still reads and writes it as before.
	if ts, err := s.Tasks(); err != nil || len(ts) == 0 {
		t.Fatalf("tasks after sharing: %v, %v", ts, err)
	}
	s.Close()

	// The copy made first holds exactly the data as it was.
	cs := copies(t, path)
	if len(cs) != 1 {
		t.Fatalf("want one copy made before sharing, have %v", cs)
	}
	if got := snapshot(t, readOnly(t, cs[0]), cols); !reflect.DeepEqual(got, want) {
		t.Fatal("the copy made before sharing doesn't hold the data as it was")
	}

	// Opening again changes nothing and makes no second copy.
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshot(t, s.db, cols); !reflect.DeepEqual(got, want) {
		t.Fatal("opening again changed No-Game's data")
	}
	s.Close()
	if n := len(copies(t, path)); n != 1 {
		t.Fatalf("opening again made another copy: %d", n)
	}
}

func TestNoChangeWithoutAGoodCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nogame.db")
	fill(t, path)
	before := readOnly(t, path)
	cols := columns(t, before)
	want := snapshot(t, before, cols)
	before.Close()

	checkCopy = func(*sql.DB, string) error { return errors.New("the copy has 1 rows in tasks, the database 3") }
	defer func() { checkCopy = verifyCopy }()
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("a bad copy should stop the migration, got %v", err)
	}
	if n := len(copies(t, path)); n != 0 {
		t.Fatalf("a copy that failed its check should be removed, %d left", n)
	}
	db := readOnly(t, path)
	if got := snapshot(t, db, cols); !reflect.DeepEqual(got, want) {
		t.Fatal("the database changed although the copy failed")
	}
	if c := columns(t, db); contains(c["focus_sessions"], "intent") {
		t.Fatal("the shared migration ran although the copy failed")
	}
}

func TestANewFileNeedsNoCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nogame.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if n := len(copies(t, path)); n != 0 {
		t.Fatalf("an empty new database was copied: %d", n)
	}
}

func TestSharedMigrationsOnlyAdd(t *testing.T) {
	list, err := loadShared()
	if err != nil || len(list) == 0 {
		t.Fatalf("shared migrations: %v, %v", list, err)
	}
	for _, m := range list {
		if err := additiveOnly(m.body); err != nil {
			t.Errorf("%s: %v", m.id, err)
		}
	}
	for _, bad := range []string{"DROP TABLE tasks;", "DELETE FROM tasks;", "UPDATE tasks SET title = '';", "ALTER TABLE tasks RENAME TO t;",
		"INSERT OR REPLACE INTO settings VALUES ('a', 'b');", "ALTER TABLE tasks DROP COLUMN notes;", "VACUUM;", "PRAGMA foreign_keys = OFF;"} {
		if additiveOnly(bad) == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	if additiveOnly("-- may not DROP or DELETE anything\nALTER TABLE tasks ADD COLUMN x TEXT NOT NULL DEFAULT '';") != nil {
		t.Error("words in comments should not count")
	}
	if additiveOnly("CREATE TABLE IF NOT EXISTS a (id INTEGER PRIMARY KEY, t INTEGER REFERENCES tasks (id) ON DELETE CASCADE ON UPDATE SET NULL);") != nil {
		t.Error("a foreign key's rules are part of making a table")
	}
	if additiveOnly("CREATE TRIGGER x AFTER INSERT ON tasks BEGIN DELETE FROM tasks; END;") == nil {
		t.Error("a DELETE inside a trigger should be refused")
	}
}

func TestANewerSharedMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nogame.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Voxel Study (newer) recorded a migration this build doesn't know, marked compatible: fine.
	s.db.Exec(`INSERT INTO schema_migrations (id, applied_at, compatible) VALUES ('shared/9001', 1, 1)`)
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatalf("a compatible newer migration should be fine: %v", err)
	}
	// One that isn't compatible: No-Game won't write to the file.
	s.db.Exec(`INSERT INTO schema_migrations (id, applied_at, compatible) VALUES ('shared/9002', 1, 0)`)
	s.Close()
	if _, err := Open(path); !errors.Is(err, ErrNewerShared) {
		t.Fatalf("want ErrNewerShared, got %v", err)
	}
}

func TestTwoAppsOpeningAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nogame.db")
	fill(t, path)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			s, err := Open(path)
			if err == nil {
				s.Close()
			}
			errs <- err
		}()
	}
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	db := readOnly(t, path)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE id = 'shared/0001'`).Scan(&n)
	if n != 1 {
		t.Fatalf("shared/0001 recorded %d times", n)
	}
	_ = os.Remove
	_ = time.Now
}

func TestCheckSharedLeavesTheDatabaseAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nogame.db")
	fill(t, path)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stat, _ := os.Stat(path)
	report, err := CheckShared(path, dir)
	if err != nil {
		t.Fatalf("check: %v\n%s", err, report)
	}
	if !strings.Contains(report, "tasks") || strings.Contains(report, "CHANGED") {
		t.Fatalf("report:\n%s", report)
	}
	// The real file: not a byte different, not touched, no copy beside it, no folder left behind.
	now, _ := os.ReadFile(path)
	if string(now) != string(raw) {
		t.Fatal("the check changed the database file")
	}
	if st, _ := os.Stat(path); !st.ModTime().Equal(stat.ModTime()) {
		t.Fatal("the check wrote to the database file")
	}
	if len(copies(t, path)) != 0 {
		t.Fatal("the check left a copy beside the database")
	}
	left, _ := filepath.Glob(filepath.Join(dir, "nogame-check-*"))
	if len(left) != 0 {
		t.Fatalf("the check left its folder: %v", left)
	}
	db := readOnly(t, path)
	if c := columns(t, db); contains(c["focus_sessions"], "intent") {
		t.Fatal("the check migrated the real database")
	}
}

// The shared migrations match the sums Voxel Study keeps too (schema/shared/SUMS there).
func TestSharedMigrationsMatchTheirSums(t *testing.T) {
	names, _ := fs.Glob(sharedMigrations, "shared/*.sql")
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(sharedSums), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 {
			want[f[1]] = f[0]
		}
	}
	if len(want) != len(names) {
		t.Fatalf("SUMS lists %d files, there are %d: update SUMS here and in Voxel Study", len(want), len(names))
	}
	for _, name := range names {
		body, _ := sharedMigrations.ReadFile(name)
		// Over the text with plain line ends: Git on Windows may check the files out with CRLF.
		sum := sha256.Sum256([]byte(strings.ReplaceAll(string(body), "\r\n", "\n")))
		if got := hex.EncodeToString(sum[:]); got != want[filepath.Base(name)] {
			t.Errorf("%s: sum %s, SUMS says %s: a shared migration must change in both apps", filepath.Base(name), got, want[filepath.Base(name)])
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
