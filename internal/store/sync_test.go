package store

import (
	"database/sql"
	"testing"
	"time"

	"nogame/internal/model"
)

// undoSync turns the database back to its shape before the sync
// migration (0016), for tests that replay older migrations.
func undoSync(t *testing.T, db *sql.DB) {
	t.Helper()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	names := func(q string) []string {
		t.Helper()
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(q, err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var n string
			rows.Scan(&n)
			out = append(out, n)
		}
		return out
	}
	// Migrations after it first (0018: phone app categories; 0017:
	// sub-tasks in the task log).
	exec(`DROP TABLE phone_app_categories`)
	exec(`DROP TRIGGER subtasks_log_unlink`)
	exec(`DROP INDEX task_log_subtask`)
	exec(`DROP INDEX task_log_once`)
	exec(`ALTER TABLE task_log DROP COLUMN subtask_id`)
	exec(`CREATE UNIQUE INDEX task_log_once ON task_log (task_id, day, status)`)
	for _, n := range names(`SELECT name FROM sqlite_master WHERE type = 'trigger' AND name LIKE '%\_sync\_%' ESCAPE '\'`) {
		exec(`DROP TRIGGER ` + n)
	}
	for _, n := range names(`SELECT name FROM sqlite_master WHERE type = 'index' AND name LIKE '%\_uid' ESCAPE '\'`) {
		exec(`DROP INDEX ` + n)
	}
	for _, tbl := range names(`SELECT m.name FROM sqlite_master m WHERE m.type = 'table' AND EXISTS
		(SELECT 1 FROM pragma_table_info(m.name) WHERE name = 'changed_by')`) {
		for _, c := range []string{"uid", "changed_at", "changed_by", "device_id"} {
			if len(names(`SELECT name FROM pragma_table_info('`+tbl+`') WHERE name = '`+c+`'`)) > 0 {
				exec(`ALTER TABLE ` + tbl + ` DROP COLUMN ` + c)
			}
		}
	}
	exec(`DROP TABLE devices`)
	exec(`DROP TABLE sync_changes`)
	exec(`DROP TABLE device_app_usage`)
	exec(`DROP TABLE sync_clock`)
	exec(`DROP TABLE app_labels`)
	exec(`DROP TABLE pickups`)
	exec(`DROP TABLE IF EXISTS sync_schema`)
	exec(`DELETE FROM schema_version WHERE version >= 16`)
}

// The sync migration gives this install an id, and every synced row a
// uid and change stamps, logged in one rising sequence: an insert, an
// update of a synced column (not a heartbeat), a delete (a tombstone).
// A write that brings its own stamps (sync, from another device) keeps
// them.
func TestSyncColumns(t *testing.T) {
	s := open(t)
	self, err := s.Self()
	if err != nil || len(self.ID) != 32 || !self.Self {
		t.Fatalf("self %+v %v", self, err)
	}
	if err := s.SetSelf("Home PC", DeviceWindows); err != nil {
		t.Fatal(err)
	}
	s.SetSelf("Other name", DeviceWindows) // a name, once set, stays
	if d, _ := s.Self(); d.Name != "Home PC" || d.Kind != DeviceWindows || d.ID != self.ID {
		t.Fatalf("named %+v", d)
	}

	stamps := func(tbl string, id int64) (uid string, at int64, by string) {
		t.Helper()
		if err := s.DB().QueryRow(`SELECT uid, changed_at, changed_by FROM `+tbl+` WHERE id = ?`, id).Scan(&uid, &at, &by); err != nil {
			t.Fatal(err)
		}
		return
	}
	last := func() Change {
		t.Helper()
		cs, err := s.ChangesSince(0, 1000)
		if err != nil || len(cs) == 0 {
			t.Fatal(cs, err)
		}
		return cs[len(cs)-1]
	}

	task, err := s.SaveTask(model.Task{Title: "Essay"})
	if err != nil {
		t.Fatal(err)
	}
	uid, at, by := stamps("tasks", task.ID)
	if len(uid) != 32 || at == 0 || by != self.ID {
		t.Fatalf("new task: %q %d %q", uid, at, by)
	}
	c := last()
	if c.Tbl != "tasks" || c.UID != uid || c.Op != "upsert" {
		t.Fatalf("logged %+v", c)
	}

	// A synced column changed: a new, higher seq, the same uid; the old
	// entry for it is gone (one per row).
	task.Title = "Essay draft"
	if _, err := s.SaveTask(task); err != nil {
		t.Fatal(err)
	}
	if c2 := last(); c2.UID != uid || c2.Seq <= c.Seq {
		t.Fatalf("after an edit %+v (before %+v)", c2, c)
	}
	if n := countWhere(t, s, `SELECT COUNT(*) FROM sync_changes WHERE uid = ?`, uid); n != 1 {
		t.Fatalf("%d log entries for one task", n)
	}

	// A heartbeat is no change.
	f, err := s.StartFocusSession(model.FocusSession{Kind: model.PhaseFocus, PlannedSec: 1500, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	before := last()
	if err := s.HeartbeatFocusSession(f.ID, time.Now().Add(time.Minute), f.TaskID); err != nil {
		t.Fatal(err)
	}
	if after := last(); after.Seq != before.Seq {
		t.Fatalf("a heartbeat was logged: %+v", after)
	}
	var dev string
	s.DB().QueryRow(`SELECT device_id FROM focus_sessions WHERE id = ?`, f.ID).Scan(&dev)
	if dev != self.ID {
		t.Fatalf("session made on %q", dev)
	}

	// A change from another device keeps its stamps.
	if _, err := s.DB().Exec(`UPDATE tasks SET title = 'From the phone', changed_at = 42, changed_by = 'phone' WHERE id = ?`, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, at, by := stamps("tasks", task.ID); at != 42 || by != "phone" {
		t.Fatalf("remote stamps %d %q", at, by)
	}

	// A delete leaves a tombstone.
	if err := s.DeleteTask(task.ID); err != nil {
		t.Fatal(err)
	}
	if c := last(); c.UID != uid || c.Op != "delete" {
		t.Fatalf("delete %+v", c)
	}

	// Settings: only the settings themselves, not the other keys there.
	before = last()
	if err := s.SetKV("clock.guard", "x"); err != nil {
		t.Fatal(err)
	}
	if c := last(); c.Seq != before.Seq {
		t.Fatalf("a non-settings key was logged: %+v", c)
	}
}

func countWhere(t *testing.T, s *Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := s.DB().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Upgrading a database with data: every existing row gets a uid (each its
// own) and its device, and is logged once, so a first sync sends it all.
func TestSyncMigrationBackfills(t *testing.T) {
	path := t.TempDir() + "/n.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	undoSync(t, s.DB())
	for _, q := range []string{
		`INSERT INTO tasks (title, created_at) VALUES ('a', 1), ('b', 2)`,
		`INSERT INTO focus_sessions (kind, planned_sec, started_at) VALUES ('focus', 1500, 1)`,
		`INSERT INTO settings (key, value) VALUES ('settings', '{}'), ('other', 'x')`,
	} {
		if _, err := s.DB().Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	self, _ := s.Self()
	if n := countWhere(t, s, `SELECT COUNT(DISTINCT uid) FROM tasks WHERE length(uid) = 32 AND changed_by = ?`, self.ID); n != 2 {
		t.Fatalf("%d tasks with their own uid", n)
	}
	if n := countWhere(t, s, `SELECT COUNT(*) FROM focus_sessions WHERE device_id = ?`, self.ID); n != 1 {
		t.Fatal("the session isn't this device's")
	}
	// Two tasks, the session, and the settings key alone.
	cs, err := s.ChangesSince(0, 100)
	if err != nil || len(cs) != 4 {
		t.Fatalf("logged %+v %v", cs, err)
	}
}
