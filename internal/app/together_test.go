package app

import (
	"errors"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/store"
)

// What Voxel Study changes in the shared tables (it moves revs on) is shown
// here anew; its change to the task setting is taken up.
func TestShowsWhatVoxelStudyChanged(t *testing.T) {
	e := newEnv(t)
	var got []EventKind
	e.s.Subscribe(func(ev Event) { got = append(got, ev.Kind) })
	e.s.watchTogether() // the first look: how things stand
	db := e.st.DB()
	bump := func(n string) {
		db.Exec(`INSERT INTO revs (name, rev) VALUES (?, 1) ON CONFLICT (name) DO UPDATE SET rev = revs.rev + 1`, n)
	}
	bump("tasks")
	bump("notes")
	// An unlock made in Voxel Study's window (step 4g): its row, then its counter.
	if _, err := db.Exec(`INSERT INTO unlocks (at, action, label, reason) VALUES (?, 'change', 'Weaken blocking', 'from Voxel Study')`, e.now.Unix()); err != nil {
		t.Fatal(err)
	}
	bump("unlocks")
	e.s.watchTogether()
	has := func(k EventKind) bool {
		for _, g := range got {
			if g == k {
				return true
			}
		}
		return false
	}
	if !has(EvTasks) || !has(EvNotes) || !has(EvUnlocks) {
		t.Fatalf("not shown anew: %v", got)
	}
	// It counts here as one of today's: the next set to type is longer for it.
	if us, _ := e.s.Unlocks(e.now.Add(-time.Minute)); len(us) != 1 || us[0].Reason != "from Voxel Study" {
		t.Fatalf("unlocks read here: %+v", us)
	}
	got = nil
	e.s.watchTogether()
	if len(got) != 0 {
		t.Fatalf("told again with nothing moved: %v", got)
	}
	// The task setting, changed in Voxel Study.
	on := e.s.Settings().SubtasksCompleteTask
	e.st.SetSharedSetting("tasks", TaskSettings{SubtasksCompleteTask: !on}, store.AppVoxel, e.now)
	e.s.watchTogether()
	if e.s.Settings().SubtasksCompleteTask != !on {
		t.Fatal("the task setting Voxel Study changed wasn't taken up")
	}
	var ts TaskSettings
	if by, _, _ := e.st.SharedSettingBy("tasks", &ts); by != store.AppNoGame || ts.SubtasksCompleteTask != !on {
		t.Fatalf("published back as %s %+v", by, ts)
	}
}

// A note or a task's dialog changed in Voxel Study meanwhile: its change
// stands, this one isn't written over it.
func TestDoesNotWriteOverVoxelStudysChange(t *testing.T) {
	e := newEnv(t)
	n, err := e.s.NewNote("Plan", "one")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.SaveNoteOver(n.ID, "Plan", "one", true, "Plan", "two"); err != nil {
		t.Fatal(err)
	}
	// Voxel Study writes "three"; the editor here still had "two".
	e.st.DB().Exec(`UPDATE notes SET body = 'three' WHERE id = ?`, n.ID)
	if err := e.s.SaveNoteOver(n.ID, "Plan", "two", true, "Plan", "four"); !errors.Is(err, ErrChangedElsewhere) {
		t.Fatalf("saved over it: %v", err)
	}
	if got, _ := e.s.Note(n.ID); got.Body != "three" {
		t.Fatalf("note: %q", got.Body)
	}
	// Home's editor has no title: a new title from Voxel Study isn't a clash.
	e.st.DB().Exec(`UPDATE notes SET title = 'Plan B' WHERE id = ?`, n.ID)
	if err := e.s.SaveNoteOver(n.ID, "Plan", "three", false, "Plan B", "five"); err != nil {
		t.Fatal(err)
	}

	task, err := e.s.SaveTask(model.Task{Title: "Essay"})
	if err != nil {
		t.Fatal(err)
	}
	opened := task
	e.st.DB().Exec(`UPDATE tasks SET title = 'Essay draft' WHERE id = ?`, task.ID)
	edited := task
	edited.Title, edited.EstimatePomos = "Essay", 3
	if _, err := e.s.SaveTaskOver(opened, edited); !errors.Is(err, ErrChangedElsewhere) {
		t.Fatalf("saved over it: %v", err)
	}
	now, _ := e.st.Task(task.ID)
	if now.Title != "Essay draft" || now.EstimatePomos != 0 {
		t.Fatalf("task: %+v", now)
	}
	opened = now
	edited = now
	edited.EstimatePomos = 3
	if _, err := e.s.SaveTaskOver(opened, edited); err != nil {
		t.Fatal(err)
	}
}

// Blocking changed in Voxel Study (its step 4c: the tables written with
// No-Game's own statements, the counters moved on) is read again and used:
// a list, a change waiting, the timer's lengths.
func TestTakesUpBlockingVoxelStudyChanged(t *testing.T) {
	e := newEnv(t)
	e.s.watchTogether()
	db := e.st.DB()
	bump := func(n string) {
		db.Exec(`INSERT INTO revs (name, rev) VALUES (?, 1) ON CONFLICT (name) DO UPDATE SET rev = revs.rev + 1`, n)
	}
	l, err := e.st.SaveBlockList(model.BlockList{Name: "From Voxel Study", Rules: []model.BlockRule{{Kind: model.RuleWebsite, Value: "example.com"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.AddPending(model.PendingChange{Kind: model.PendingListDelete, Target: l.ID, Label: "Delete From Voxel Study", CreatedAt: e.now, DueAt: e.now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	st := e.s.Settings()
	st.FocusMin, st.FocusBlockListID = 40, l.ID
	if err := e.st.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.s.BlockList(l.ID); ok {
		t.Fatal("seen before the counters moved")
	}
	bump("block_lists")
	bump("pending_changes")
	bump("settings")
	e.s.watchTogether()
	if _, ok := e.s.BlockList(l.ID); !ok {
		t.Fatal("the list Voxel Study added isn't shown")
	}
	if ps := e.s.PendingChanges(); len(ps) != 1 || ps[0].Target != l.ID {
		t.Fatalf("the change waiting isn't shown: %+v", ps)
	}
	if got := e.s.Settings(); got.FocusMin != 40 || got.FocusBlockListID != l.ID {
		t.Fatalf("the settings weren't taken up: %d, %d", got.FocusMin, got.FocusBlockListID)
	}
	var ts TimerSettings
	if by, _, _ := e.st.SharedSettingBy("timer", &ts); by != store.AppNoGame || ts.FocusMin != 40 {
		t.Fatalf("the timer's lengths published as %s %+v", by, ts)
	}
}
