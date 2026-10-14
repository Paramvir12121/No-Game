package store

import (
	"path/filepath"
	"testing"
	"time"

	"nogame/internal/model"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMigrateTwiceOnFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x", "nogame.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(p) // second open must not re-run migrations
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}

func TestSettingsDefaultsAndRoundTrip(t *testing.T) {
	s := open(t)
	st, err := s.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if st.FocusMin != 25 || st.Theme != model.ThemeSystem {
		t.Fatalf("unexpected defaults %+v", st)
	}
	st.Password = "1234"
	st.FocusMin = 50
	if err := s.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Settings()
	if got.Password != "1234" || got.FocusMin != 50 {
		t.Fatalf("round trip failed: %+v", got)
	}
	// Unknown/older JSON keeps defaults for missing fields.
	s.SetKV(settingsKey, `{"focus_min": 30}`)
	got, _ = s.Settings()
	if got.FocusMin != 30 || got.ShortBreakMin != 5 {
		t.Fatalf("merge over defaults failed: %+v", got)
	}
}

func TestBlockListsAndSchedules(t *testing.T) {
	s := open(t)
	l, err := s.SaveBlockList(model.BlockList{Name: "Games", Rules: []model.BlockRule{{Value: "steam.exe"}, {Kind: model.RuleGlob, Value: "*launcher*.exe"}}})
	if err != nil {
		t.Fatal(err)
	}
	l.Rules = l.Rules[:1]
	if _, err := s.SaveBlockList(l); err != nil {
		t.Fatal(err)
	}
	got, _ := s.BlockList(l.ID)
	if len(got.Rules) != 1 || got.Rules[0].Kind != model.RuleExeName {
		t.Fatalf("rules not replaced: %+v", got)
	}

	sc, err := s.SaveSchedule(model.Schedule{Title: "Night", DaysMask: model.AllDays, StartMin: 22 * 60, EndMin: 2 * 60,
		BlockListID: l.ID, Enabled: true, Exceptions: []string{"2026-12-25"}})
	if err != nil {
		t.Fatal(err)
	}
	all, _ := s.Schedules()
	if len(all) != 1 || all[0].Exceptions[0] != "2026-12-25" || all[0].Action != model.ActionTerminate || all[0].BlockListID != l.ID {
		t.Fatalf("schedule round trip: %+v", all)
	}
	// Deleting the list detaches it instead of failing.
	if err := s.DeleteBlockList(l.ID); err != nil {
		t.Fatal(err)
	}
	all, _ = s.Schedules()
	if all[0].BlockListID != 0 {
		t.Fatalf("expected detached list, got %d", all[0].BlockListID)
	}
	if err := s.DeleteSchedule(sc.ID); err != nil {
		t.Fatal(err)
	}
}

func TestDanglingEntriesClosedAtHeartbeat(t *testing.T) {
	s := open(t)
	start := time.Unix(1_700_000_000, 0)
	e, _ := s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: start})
	s.HeartbeatTimeEntries([]int64{e.ID}, start.Add(10*time.Minute))
	n, err := s.CloseDanglingTimeEntries()
	if err != nil || n != 1 {
		t.Fatalf("closed %d, err %v", n, err)
	}
	got, _ := s.TimeEntriesOverlapping(start, start.Add(time.Hour))
	if len(got) != 1 || got[0].Seconds != 600 || !got[0].End.Equal(start.Add(10*time.Minute)) {
		t.Fatalf("unexpected entry %+v", got)
	}
}

func TestBlockEventDedupe(t *testing.T) {
	s := open(t)
	ev := model.BlockEvent{At: time.Now(), Exe: "steam.exe", PID: 42, ProcCreatedAt: time.Unix(100, 0), Action: model.ActionMinimize, Source: model.SourceSchedule, OK: true}
	for i := 0; i < 3; i++ {
		ins, err := s.RecordBlockEvent(ev)
		if err != nil {
			t.Fatal(err)
		}
		if ins != (i == 0) {
			t.Fatalf("iteration %d inserted=%v", i, ins)
		}
	}
	ev.ProcCreatedAt = time.Unix(200, 0) // same PID reused by a new process
	if ins, _ := s.RecordBlockEvent(ev); !ins {
		t.Fatal("new process with reused PID should be recorded")
	}
}

func TestTasks(t *testing.T) {
	s := open(t)
	p, _ := s.ProjectByName("French")
	p2, _ := s.ProjectByName("french")
	if p.ID != p2.ID {
		t.Fatal("project lookup should be case-insensitive")
	}
	due := time.Now().Add(-time.Minute).Truncate(time.Second)
	a, _ := s.SaveTask(model.Task{Title: "a", ProjectID: p.ID, DueAt: due})
	b, _ := s.SaveTask(model.Task{Title: "b"})
	if b.SortOrder <= a.SortOrder {
		t.Fatal("new tasks go to the end")
	}
	rem, _ := s.DueForReminder(time.Now())
	if len(rem) != 1 || rem[0].ID != a.ID || !rem[0].DueAt.Equal(due) {
		t.Fatalf("due reminder: %+v", rem)
	}
	s.MarkReminded(a.ID, time.Now())
	if rem, _ = s.DueForReminder(time.Now()); len(rem) != 0 {
		t.Fatal("reminded task must not repeat")
	}
	s.SetTaskOrder([]int64{b.ID, a.ID})
	all, _ := s.Tasks()
	if all[0].ID != b.ID {
		t.Fatal("reorder failed")
	}
}

// Upgrading a database from before website rules keeps its rules.
func TestWebsiteRulesMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "n.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.SaveBlockList(model.BlockList{Name: "Games", Rules: []model.BlockRule{{Kind: model.RuleExeName, Value: "steam.exe"}}})
	if err != nil {
		t.Fatal(err)
	}
	// Turn the database back into the old shape.
	for _, q := range []string{
		`DELETE FROM schema_version WHERE version = 3`,
		`CREATE TABLE old_rules (id INTEGER PRIMARY KEY, list_id INTEGER NOT NULL REFERENCES block_lists (id) ON DELETE CASCADE,
			kind TEXT NOT NULL DEFAULT 'exe_name' CHECK (kind IN ('exe_name', 'exe_path', 'glob')), value TEXT NOT NULL)`,
		`INSERT INTO old_rules SELECT * FROM block_rules`,
		`DROP TABLE block_rules`,
		`ALTER TABLE old_rules RENAME TO block_rules`,
	} {
		if _, err := s.DB().Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	s.Close()

	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.BlockLists()
	if err != nil || len(got) != 1 || len(got[0].Rules) != 1 || got[0].Rules[0].Value != "steam.exe" {
		t.Fatalf("after upgrade: %+v %v", got, err)
	}
	l.Rules = append(got[0].Rules, model.BlockRule{Kind: model.RuleWebsite, Value: "youtube.com"})
	if _, err := s.SaveBlockList(l); err != nil {
		t.Fatalf("a website rule can be saved after the upgrade: %v", err)
	}
}
