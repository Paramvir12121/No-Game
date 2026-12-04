package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	if st.FocusMin != 25 {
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

// Settings saved before the restriction levels get the level they fit,
// or Custom with no countdown: nothing about them changes. A first run
// starts at Wait.
func TestSettingsLevelOfOlderSettings(t *testing.T) {
	s := open(t)
	if st, _ := s.Settings(); st.ProtectionLevel != model.LevelWait || st.WaitSec != 30 {
		t.Fatalf("first run: %q, %d s", st.ProtectionLevel, st.WaitSec)
	}
	for _, c := range []struct{ json, level string }{
		{`{"focus_min": 30}`, model.LevelCustom}, // the defaults then: characters to type and why
		{`{"challenge_len": 0, "require_reason": false, "protect_lead_min": 0, "cool_off_min": 0, "strict_cool_off_min": 0,
			"limits_next_day": false}`, model.LevelCustom}, // nothing asked, and no password for Password only
		{`{"challenge_len": 0, "require_reason": false, "password": "1234", "require_password": true, "protect_lead_min": 0,
			"cool_off_min": 0, "strict_cool_off_min": 0, "limits_next_day": false}`, model.LevelPassword},
		{`{"challenge_len": 30, "challenge_max_len": 100, "require_reason": false, "password": "1234", "require_password": true,
			"protect_lead_min": 60, "cool_off_min": 15, "strict_cool_off_min": 1440, "limits_next_day": true}`, model.LevelStrict},
		{`{"challenge_len": 30, "challenge_max_len": 100, "require_reason": false, "protect_lead_min": 60}`, model.LevelCustom}, // no password
	} {
		s.SetKV(settingsKey, c.json)
		got, _ := s.Settings()
		if got.ProtectionLevel != c.level {
			t.Errorf("%s: %q, want %q", c.json, got.ProtectionLevel, c.level)
		}
		if c.level == model.LevelCustom && (got.UnlockWait() != 0 || c.json == `{"focus_min": 30}` && (got.ChallengeLen != model.StrictChallengeLen || !got.RequireReason)) {
			t.Errorf("%s: changed: %+v", c.json, got)
		}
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

// A schedule's history (when it was in use, when "Skip today" was used)
// is kept, and an edit can keep the old version as an ended one.
func TestScheduleHistory(t *testing.T) {
	s := open(t)
	made, skip := time.Unix(1_700_000_000, 0), time.Unix(1_700_100_000, 0)
	sc, err := s.SaveSchedule(model.Schedule{Title: "Study", DaysMask: model.AllDays, StartMin: 600, EndMin: 720, Enabled: true,
		ShownFrom: made, Exceptions: []string{"2026-10-13", "2026-12-25"}, SkippedAt: map[string]time.Time{"2026-10-13": skip}})
	if err != nil {
		t.Fatal(err)
	}
	all, _ := s.Schedules()
	if len(all) != 1 || !all[0].ShownFrom.Equal(made) || !all[0].EndedAt.IsZero() ||
		len(all[0].SkippedAt) != 1 || !all[0].SkippedAt["2026-10-13"].Equal(skip) || len(all[0].Exceptions) != 2 {
		t.Fatalf("round trip: %+v", all)
	}

	edited := time.Unix(1_700_200_000, 0)
	old := all[0]
	old.EndedAt = edited
	sc.StartMin, sc.ShownFrom = 900, edited
	sc, err = s.ReplaceSchedule(old, sc)
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := s.Schedules()
	ended, _ := s.EndedSchedules()
	if len(cur) != 1 || cur[0].ID != sc.ID || cur[0].StartMin != 900 || !cur[0].ShownFrom.Equal(edited) {
		t.Fatalf("current %+v", cur)
	}
	if len(ended) != 1 || ended[0].ID == sc.ID || ended[0].StartMin != 600 || !ended[0].EndedAt.Equal(edited) ||
		!ended[0].ShownFrom.Equal(made) || !ended[0].SkippedAt["2026-10-13"].Equal(skip) {
		t.Fatalf("ended %+v", ended)
	}

	if err := s.EndSchedule(sc.ID, edited.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.EndSchedule(sc.ID, edited.Add(2*time.Hour)); err != ErrNotFound {
		t.Fatalf("ending an ended schedule: %v", err)
	}
	cur, _ = s.Schedules()
	ended, _ = s.EndedSchedules()
	if len(cur) != 0 || len(ended) != 2 {
		t.Fatalf("after ending: %d in use, %d ended", len(cur), len(ended))
	}
}

func TestDanglingEntriesClosedAtHeartbeat(t *testing.T) {
	s := open(t)
	start := time.Unix(1_700_000_000, 0)
	e, _ := s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: start})
	for m := 1; m <= 10; m++ { // the app beats every minute
		s.HeartbeatTimeEntries([]int64{e.ID}, start.Add(time.Duration(m)*time.Minute))
	}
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
	due := time.Now().Add(-time.Minute).Truncate(time.Second)
	a, _ := s.SaveTask(model.Task{Title: "a", DueAt: due})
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
	undoSync(t, s.DB())
	for _, q := range []string{
		`DELETE FROM schema_version WHERE version >= 3`,
		`DROP TABLE task_log`, // made again by the next migrations
		`DROP TABLE site_usage`,
		`DROP TABLE site_categories`,
		`DROP TABLE music_playlist_tracks`,
		`DROP TABLE music_playlists`,
		`DROP TABLE music_tracks`,
		`DROP TABLE pending_changes`,
		`DROP TABLE unlocks`,
		`DROP TABLE notes`,
		`DROP TABLE break_returns`,
		`ALTER TABLE focus_sessions DROP COLUMN mode`,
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

func TestTaskLog(t *testing.T) {
	s := open(t)
	task, _ := s.SaveTask(model.Task{Title: "Stretch", Recurrence: "daily"})
	at := time.Date(2026, 10, 14, 9, 0, 0, 0, time.Local)
	e := model.TaskLogEntry{TaskID: task.ID, Title: task.Title, Daily: true, Day: "2026-10-14", Status: model.LogDone, At: at}
	if err := s.AddTaskLog(e); err != nil {
		t.Fatal(err)
	}
	s.AddTaskLog(e) // the same again is ignored
	s.AddTaskLog(model.TaskLogEntry{TaskID: task.ID, Title: task.Title, Daily: true, Day: "2026-10-13", Status: model.LogMissed, At: at})
	log, err := s.TaskLog("2026-10-01", "2026-10-31")
	if err != nil || len(log) != 2 || log[0].Day != "2026-10-14" || log[1].Status != model.LogMissed || !log[0].Daily {
		t.Fatalf("log %+v %v", log, err)
	}
	// Deleting the task keeps its history, by title.
	s.DeleteTask(task.ID)
	log, _ = s.TaskLog("2026-10-01", "2026-10-31")
	if len(log) != 2 || log[0].TaskID != 0 || log[0].Title != "Stretch" {
		t.Fatalf("after delete %+v", log)
	}
	s.RemoveTaskLog(0, "2026-10-14", model.LogDone) // no task: nothing to remove by id
	if log, _ = s.TaskLog("2026-10-14", "2026-10-14"); len(log) != 1 {
		t.Fatal("entries of deleted tasks stay")
	}
}

// Upgrading turns old repeating tasks into daily tasks and old completed
// tasks into history.
func TestDailyAndTodosMigration(t *testing.T) {
	s := open(t)
	done := time.Date(2026, 10, 10, 18, 30, 0, 0, time.Local)
	due := time.Date(2026, 10, 12, 9, 0, 0, 0, time.Local)
	old, _ := s.SaveTask(model.Task{Title: "Gym", Recurrence: "daily", Status: model.TaskDone, CompletedAt: done})
	cur, _ := s.SaveTask(model.Task{Title: "Gym", Recurrence: "daily", DueAt: due})
	water, _ := s.SaveTask(model.Task{Title: "Water", Recurrence: "weekly:1"})
	essay, _ := s.SaveTask(model.Task{Title: "Essay", Status: model.TaskDone, CompletedAt: done})
	s.db.Exec(`UPDATE tasks SET recurrence = 'every:3' WHERE id = ?`, water.ID)
	s.db.Exec(`UPDATE tasks SET recurrence = 'daily' WHERE recurrence LIKE 'every:%'`) // as the SQL part does
	tx, _ := s.db.Begin()
	if err := convertToDailyAndTodos(tx); err != nil {
		t.Fatal(err)
	}
	tx.Commit()
	get := func(id int64) model.Task { x, _ := s.Task(id); return x }
	if g := get(old.ID); g.Recurrence != "" || g.Status != model.TaskDone {
		t.Fatalf("a past occurrence becomes a completed to-do: %+v", g)
	}
	if g := get(cur.ID); g.Recurrence != "daily" || !g.DueAt.IsZero() {
		t.Fatalf("the open repeat becomes a daily task without a date: %+v", g)
	}
	if g := get(water.ID); g.Recurrence != "daily" {
		t.Fatalf("every N days becomes every day: %+v", g)
	}
	log, _ := s.TaskLog("2026-10-10", "2026-10-10")
	if len(log) != 2 || !log[0].Daily || log[1].Daily || log[1].TaskID != essay.ID {
		t.Fatalf("history from completed tasks: %+v", log)
	}
}

// A data folder whose path has a character with a meaning in a file: URI
// (a user name like "Jo#n") still holds the database, where it should be.
func TestOpenPathWithURICharacters(t *testing.T) {
	names := []string{"C#dev", "a%41b", "100%", "x&y=z"}
	if runtime.GOOS != "windows" { // not allowed in Windows file names
		names = append(names, "what?")
	}
	for _, name := range names {
		path := filepath.Join(t.TempDir(), name, "nogame.db")
		s, err := Open(path)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		s.SetKV("probe", "1")
		s.Close()
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s: database not at %s: %v", name, path, err)
			continue
		}
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if v, ok, _ := s.GetKV("probe"); !ok || v != "1" {
			t.Errorf("%s: reopened database lost its data", name)
		}
		s.Close()
	}
}

// A manual timer that runs through a sleep doesn't count the sleep: the
// first heartbeat after it keeps the time before as its own entry and the
// timer starts again, and stopping it before that heartbeat ends it at the
// last one.
func TestTimerThroughSleep(t *testing.T) {
	s := open(t)
	start := time.Unix(1_700_000_000, 0)
	min := func(n int) time.Time { return start.Add(time.Duration(n) * time.Minute) }
	e, _ := s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: start})
	sched, _ := s.StartTimeEntry(model.TimeEntry{Source: model.EntrySchedule, Start: start})
	for m := 1; m <= 30; m++ {
		s.HeartbeatTimeEntries([]int64{e.ID, sched.ID}, min(m))
	}
	// Asleep 30 → 480; the first heartbeat after waking splits the timer.
	s.HeartbeatTimeEntries([]int64{e.ID, sched.ID}, min(480))
	s.HeartbeatTimeEntries([]int64{e.ID, sched.ID}, min(481))
	if err := s.StopTimeEntry(e.ID, min(482)); err != nil {
		t.Fatal(err)
	}
	got, _ := s.TimeEntriesOverlapping(start, min(600))
	var manual []model.TimeEntry
	for _, x := range got {
		if x.Source == model.EntryManual {
			manual = append(manual, x)
		}
	}
	if len(manual) != 2 || manual[0].Seconds != 30*60 || !manual[0].End.Equal(min(30)) ||
		manual[1].ID != e.ID || !manual[1].Start.Equal(min(480)) || manual[1].Seconds != 2*60 {
		t.Fatalf("manual entries %+v", manual)
	}
	if len(got) != 3 || got[0].Source != model.EntrySchedule || !got[0].Start.Equal(start) {
		t.Fatalf("a schedule entry is left as it was: %+v", got)
	}
	s.FinishTimeEntry(sched.ID, min(482), -1)

	// Stopped right after waking, before any heartbeat: it ends at the last.
	e, _ = s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: min(1000)})
	s.HeartbeatTimeEntries([]int64{e.ID}, min(1001))
	s.StopTimeEntry(e.ID, min(1500))
	got, _ = s.TimeEntriesOverlapping(min(1000), min(2000))
	if len(got) != 1 || got[0].Seconds != 60 || !got[0].End.Equal(min(1001)) {
		t.Fatalf("stopped after sleep: %+v", got)
	}
	// Without a sleep it ends when stopped.
	e, _ = s.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: min(2000)})
	s.HeartbeatTimeEntries([]int64{e.ID}, min(2001))
	s.StopTimeEntry(e.ID, min(2002))
	got, _ = s.TimeEntriesOverlapping(min(2000), min(3000))
	if len(got) != 1 || got[0].Seconds != 120 {
		t.Fatalf("stopped awake: %+v", got)
	}
}

func TestEarliestRecord(t *testing.T) {
	s := open(t)
	if _, ok, err := s.EarliestRecord(); ok || err != nil {
		t.Fatalf("empty database: ok=%v err=%v", ok, err)
	}
	at := time.Date(2026, 10, 6, 9, 0, 0, 0, time.Local)
	s.SaveTask(model.Task{Title: "Read", CreatedAt: at})
	s.StartFocusSession(model.FocusSession{Kind: model.PhaseFocus, PlannedSec: 1500, StartedAt: at.Add(-time.Hour)})
	if got, ok, _ := s.EarliestRecord(); !ok || !got.Equal(at.Add(-time.Hour)) {
		t.Fatalf("earliest %v, want the Pomodoro at 8:00", got)
	}
	s.AddAppUsage("2026-10-05", map[string]int{"code.exe": 60})
	if got, _, _ := s.EarliestRecord(); got.Format(DayLayout) != "2026-10-05" {
		t.Fatalf("earliest %v, want the day of the app time", got)
	}
}

// A backup is a snapshot that opens on its own and holds the data.
func TestBackupToSnapshot(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "nogame.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.SaveTask(model.Task{Title: "Read chapter 4", Status: model.TaskTodo}); err != nil {
		t.Fatal(err)
	}
	st, _ := s.Settings()
	st.Password = "1234"
	if err := s.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(dir, "snap.db")
	if err := s.BackupTo(snap); err != nil {
		t.Fatal(err)
	}
	if err := s.BackupTo(snap); err == nil {
		t.Fatal("writing over an existing file should fail")
	}
	// Written after the snapshot: not in it.
	if _, err := s.SaveTask(model.Task{Title: "Later", Status: model.TaskTodo}); err != nil {
		t.Fatal(err)
	}
	v, err := Inspect(snap)
	if err != nil || v != SchemaVersion() {
		t.Fatalf("inspect: v=%d (want %d) err=%v", v, SchemaVersion(), err)
	}
	b, err := Open(snap)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ts, err := b.Tasks()
	if err != nil || len(ts) != 1 || ts[0].Title != "Read chapter 4" {
		t.Fatalf("tasks in the snapshot: %+v, %v", ts, err)
	}
	if got, _ := b.Settings(); got.Password != "1234" {
		t.Fatalf("settings in the snapshot: %+v", got)
	}
}

func TestInspectRefusesOtherFiles(t *testing.T) {
	dir := t.TempDir()
	junk := filepath.Join(dir, "junk.db")
	os.WriteFile(junk, []byte("not a database at all, just some text that is long enough"), 0o644)
	if _, err := Inspect(junk); err == nil {
		t.Fatal("a text file should be refused")
	}
	other := filepath.Join(dir, "other.db")
	db, err := sql.Open("sqlite", "file:"+other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE notes (body TEXT)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := Inspect(other); !errors.Is(err, ErrNotNoGame) {
		t.Fatalf("another app's database: %v", err)
	}
	if _, err := Inspect(filepath.Join(dir, "missing.db")); err == nil {
		t.Fatal("a missing file should be refused")
	}
}

func TestPendingAndUnlocks(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Unix(1_800_000_000, 0)
	late, _ := s.AddPending(model.PendingChange{Kind: model.PendingScheduleDelete, Target: 4, Label: "Delete Work",
		CreatedAt: now, DueAt: now.Add(time.Hour)})
	soon, _ := s.AddPending(model.PendingChange{Kind: model.PendingSetting, Key: "password", Label: "Remove the password",
		Payload: `""`, CreatedAt: now, DueAt: now.Add(time.Minute)})
	got, err := s.PendingChanges()
	if err != nil || len(got) != 2 || got[0].ID != soon.ID || got[1].ID != late.ID || got[0].Payload != `""` || !got[1].DueAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("%+v %v", got, err)
	}
	s.DeletePending(soon.ID)
	if got, _ := s.PendingChanges(); len(got) != 1 {
		t.Fatal("not deleted")
	}
	s.AddUnlock(model.Unlock{At: now.Add(-time.Hour), Action: "pause", Reason: "a call"})
	s.AddUnlock(model.Unlock{At: now, Action: "quit", Label: "Quit", Reason: "done for today"})
	us, err := s.UnlocksSince(now.Add(-time.Minute))
	if err != nil || len(us) != 1 || us[0].Action != "quit" || us[0].Label != "Quit" || us[0].Reason != "done for today" {
		t.Fatalf("%+v %v", us, err)
	}
}

// Playlists hold songs of the library once each, in their own order, the
// most recently made or played first; a song leaves them with the library,
// and a playlist deleted keeps its songs.
func TestMusicPlaylists(t *testing.T) {
	s := open(t)
	t0 := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	song := func(h string) int64 {
		tr, err := s.AddMusicTrack(model.MusicTrack{Title: h, File: h + ".mp3", Hash: h, AddedAt: t0})
		if err != nil {
			t.Fatal(err)
		}
		return tr.ID
	}
	a, b, c := song("a"), song("b"), song("c")
	lofi, err := s.AddMusicPlaylist("Lo-fi", t0)
	if err != nil {
		t.Fatal(err)
	}
	rain, _ := s.AddMusicPlaylist("Rain", t0.Add(time.Hour))
	if _, err := s.AddMusicPlaylist("LO-FI", t0); !errors.Is(err, ErrPlaylistName) {
		t.Fatalf("a name taken, case aside: %v", err)
	}
	tracks := func(id int64) []int64 {
		t.Helper()
		ps, err := s.MusicPlaylists()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if p.ID == id {
				return p.Tracks
			}
		}
		return nil
	}
	names := func() (out []string) {
		ps, _ := s.MusicPlaylists()
		for _, p := range ps {
			out = append(out, p.Name)
		}
		return out
	}
	if got := names(); !slices.Equal(got, []string{"Rain", "Lo-fi"}) {
		t.Fatalf("the most recent first: %v", got)
	}
	s.AddToMusicPlaylist(lofi.ID, []int64{c, a, c})
	s.AddToMusicPlaylist(lofi.ID, []int64{a, b})
	if got := tracks(lofi.ID); !slices.Equal(got, []int64{c, a, b}) {
		t.Fatalf("each song once, at the end as added: %v", got)
	}
	s.SetMusicPlaylistOrder(lofi.ID, []int64{b, c, a})
	s.RemoveFromMusicPlaylist(lofi.ID, c)
	if got := tracks(lofi.ID); !slices.Equal(got, []int64{b, a}) {
		t.Fatalf("reordered, c taken off: %v", got)
	}
	s.DeleteMusicTrack(a)
	if got := tracks(lofi.ID); !slices.Equal(got, []int64{b}) {
		t.Fatalf("a song leaves its playlists with the library: %v", got)
	}
	s.TouchMusicPlaylist(lofi.ID, t0.Add(2*time.Hour))
	if got := names(); !slices.Equal(got, []string{"Lo-fi", "Rain"}) {
		t.Fatalf("played: first: %v", got)
	}
	if err := s.RenameMusicPlaylist(rain.ID, "lo-fi"); !errors.Is(err, ErrPlaylistName) {
		t.Fatalf("renamed to a name taken: %v", err)
	}
	if err := s.RenameMusicPlaylist(rain.ID, "Storm"); err != nil || names()[1] != "Storm" {
		t.Fatalf("renamed: %v %v", err, names())
	}
	s.DeleteMusicPlaylist(lofi.ID)
	if ts, _ := s.MusicTracks(); len(ts) != 2 || !slices.Equal(names(), []string{"Storm"}) {
		t.Fatalf("a playlist deleted keeps its songs: %d songs, %v", len(ts), names())
	}
	if err := s.AddToMusicPlaylist(lofi.ID, []int64{b}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("adding to a playlist gone: %v", err)
	}
	if id, err := s.MusicTrackIDByHash("b"); err != nil || id != b {
		t.Fatalf("by hash: %d %v", id, err)
	}
}

// SQLite keeps its temporary data in memory: an Android app has no folder
// for temporary files, and writing one failed with "disk I/O error
// (6410)", which stopped the phone syncing.
func TestTempDataInMemory(t *testing.T) {
	for _, path := range []string{":memory:", t.TempDir() + "/nogame.db"} {
		st, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var mode int
		if err := st.DB().QueryRow(`PRAGMA temp_store`).Scan(&mode); err != nil || mode != 2 {
			t.Errorf("%s: temp_store %d %v, want 2 (memory)", path, mode, err)
		}
		st.Close()
	}
}
