package store

import (
	"os"
	"path/filepath"
	"testing"

	"nogame/internal/model"
)

// A database that ran an earlier version of the sync migration (each
// step of building it) is brought up to the current one when opened: the
// tables, columns and triggers added since are there and work, and the
// rows already synced keep their uids and their one entry in the change
// log.
func TestSyncSchemaRepair(t *testing.T) {
	for _, old := range []string{"0016_sync_step1.sql", "0016_sync_step2.sql", "0016_sync_step3.sql"} {
		t.Run(old, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "nogame.db")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			undoSync(t, s.DB())
			body, err := os.ReadFile(filepath.Join("testdata", old))
			if err != nil {
				t.Fatal(err)
			}
			task, err := s.SaveTask(model.Task{Title: "Before sync"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.DB().Exec(string(body)); err != nil {
				t.Fatal(err)
			}
			s.DB().Exec(`INSERT INTO schema_version (version) VALUES (16)`)
			var uid string
			s.DB().QueryRow(`SELECT uid FROM tasks WHERE id = ?`, task.ID).Scan(&uid)
			if uid == "" {
				t.Fatal("the old migration gave the task no uid")
			}
			s.Close()

			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var after string
			s.DB().QueryRow(`SELECT uid FROM tasks WHERE id = ?`, task.ID).Scan(&after)
			if after != uid {
				t.Fatalf("the task's uid went from %s to %s", uid, after)
			}
			var n int
			s.DB().QueryRow(`SELECT count(*) FROM sync_changes WHERE tbl = 'tasks'`).Scan(&n)
			if n != 1 {
				t.Fatalf("%d change log entries for the one task", n)
			}
			// What came later works: devices' columns, pickups and labels
			// with their triggers.
			if _, err := s.DB().Exec(`UPDATE devices SET cert_sha256 = 'x', addrs = 'a', pulled_seq = 1, pushed_seq = 1 WHERE self = 1`); err != nil {
				t.Fatal(err)
			}
			if _, err := s.DB().Exec(`INSERT INTO pickups (at) VALUES (1)`); err != nil {
				t.Fatal(err)
			}
			if _, err := s.DB().Exec(`INSERT INTO app_labels (app, label) VALUES ('a', 'A')`); err != nil {
				t.Fatal(err)
			}
			s.DB().QueryRow(`SELECT count(*) FROM sync_changes WHERE tbl = 'pickups'`).Scan(&n)
			if n != 1 {
				t.Fatalf("a pickup made %d change log entries", n)
			}
			// The triggers are the current ones.
			var trig string
			s.DB().QueryRow(`SELECT sql FROM sqlite_master WHERE name = 'tasks_sync_update'`).Scan(&trig)
			_, cur, _ := syncSchemaHash()
			for _, st := range sqlStatements(string(cur)) {
				if reTrigger.MatchString(st) && reTrigger.FindStringSubmatch(st)[1] == "tasks_sync_update" && st != trig+";" {
					t.Fatalf("an old trigger:\n%s", trig)
				}
			}
			// Opening it again changes nothing.
			s.Close()
			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close() // this one too (Windows can't delete an open file)
			s.DB().QueryRow(`SELECT count(*) FROM sync_changes`).Scan(&n)
			s.SaveTask(model.Task{Title: "After"})
			var m int
			s.DB().QueryRow(`SELECT count(*) FROM sync_changes`).Scan(&m)
			if m != n+1 {
				t.Fatalf("change log %d, then %d after one task", n, m)
			}
		})
	}
}
