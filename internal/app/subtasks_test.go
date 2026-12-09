package app

import (
	"fmt"
	"testing"
	"time"

	"nogame/internal/model"
)

func TestSubtasks(t *testing.T) {
	e := newEnv(t)
	task, err := e.s.QuickAdd("Essay today 18:00")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.AddSubtask(task.ID, "  "); err == nil {
		t.Fatal("empty step must be rejected")
	}
	a, _ := e.s.AddSubtask(task.ID, "Outline")
	b, _ := e.s.AddSubtask(task.ID, "Draft")
	if err := e.s.SetSubtaskDone(a.ID, true); err != nil {
		t.Fatal(err)
	}
	if c, _ := e.s.SubtaskCounts(); c[task.ID] != [2]int{1, 2} {
		t.Fatalf("counts %v", c[task.ID])
	}
	steps, _ := e.s.Subtasks(task.ID)
	if len(steps) != 2 || steps[0].Title != "Outline" || !steps[0].Done || steps[1].ID != b.ID {
		t.Fatalf("steps %+v", steps)
	}
	if err := e.s.DeleteSubtask(b.ID); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.s.Subtasks(task.ID); len(s) != 1 {
		t.Fatalf("after delete %+v", s)
	}
	e.s.DeleteTask(task.ID)
	if s, _ := e.s.Subtasks(task.ID); len(s) != 0 {
		t.Fatal("steps should go with their task")
	}
}

func TestUndoComplete(t *testing.T) {
	e := newEnv(t)
	var last *Event // the last timer event
	e.s.Subscribe(func(ev Event) {
		if ev.Kind == EvFocus {
			last = &ev
		}
	})
	for _, text := range []string{"Anki *daily", "Essay tomorrow"} {
		task, _ := e.s.QuickAdd(text)
		e.s.FocusSetTask(task.ID)
		c, err := e.s.CompleteTaskUndoable(task.ID)
		if err != nil || !c.WasCurrent || e.s.Focus().TaskID != 0 || c.Daily != task.Daily() {
			t.Fatalf("%s: complete %+v %v (current %d)", text, c, err, e.s.Focus().TaskID)
		}
		if h, _ := e.s.TaskHistory(1); len(h) != 1 || h[0].Status != model.LogDone {
			t.Fatalf("%s: history %+v", text, h)
		}
		last = nil
		if err := e.s.UndoComplete(c); err != nil {
			t.Fatal(err)
		}
		got, _ := e.s.Task(task.ID)
		done, _ := e.s.DailyDone(e.now)
		if got.Status != model.TaskTodo || !got.CompletedAt.IsZero() || done[task.ID] {
			t.Fatalf("%s: not undone: %+v %v", text, got, done)
		}
		if h, _ := e.s.TaskHistory(1); len(h) != 0 {
			t.Fatalf("%s: undo removes the history entry: %+v", text, h)
		}
		if e.s.Focus().TaskID != task.ID {
			t.Fatalf("%s: the task should be current again", text)
		}
		// The event carries the timer's state, like every timer event (the
		// UI plans the sound cues from it).
		if last == nil || last.Focus.TaskID != task.ID || last.Focus.Phase == "" {
			t.Fatalf("%s: undo's timer event should carry the timer state: %+v", text, last)
		}
		e.s.DeleteTask(task.ID)
	}
}

func TestMoveTaskTo(t *testing.T) {
	e := newEnv(t)
	var ids []int64
	for _, n := range []string{"A", "B", "C", "D"} {
		task, _ := e.s.QuickAdd(n)
		ids = append(ids, task.ID)
	}
	hidden, _ := e.s.QuickAdd("Hidden")
	order := func() string {
		all, _ := e.s.Tasks()
		s := ""
		for _, t := range all {
			s += t.Title[:1]
		}
		return s
	}
	e.s.MoveTaskTo(ids, ids[0], 2) // A after C
	if got := order(); got != "BCADH" {
		t.Fatalf("order %s", got)
	}
	all, _ := e.s.Tasks()
	var vis []int64
	for _, t := range all {
		if t.ID != hidden.ID {
			vis = append(vis, t.ID)
		}
	}
	e.s.MoveTaskTo(vis, ids[3], 0) // D first
	if got := order(); got != "DBCAH" {
		t.Fatalf("order %s", got)
	}
	vis = append([]int64{ids[3]}, ids[1], ids[2], ids[0]) // D B C A
	e.s.MoveTask(vis, ids[1], 1)                          // B down one, still works
	if got := order(); got != "DCBAH" {
		t.Fatalf("order %s", got)
	}

	// In a filtered view only the visible tasks trade places; the others
	// keep their slots (here C and H stay 2nd and 5th).
	e.s.MoveTaskTo([]int64{ids[3], ids[1], ids[0]}, ids[0], 0) // view D B A: A first
	if got := order(); got != "ACDBH" {
		t.Fatalf("filtered move: order %s, want ACDBH", got)
	}
}

func TestDailyTasksTickOncePerDay(t *testing.T) {
	e := newEnv(t)
	task, err := e.s.QuickAddDaily("Stretch") // no repeat given: every day
	if err != nil || task.Recurrence != "daily" || !task.DueAt.IsZero() {
		t.Fatalf("%+v %v", task, err)
	}
	e.s.CompleteTask(task.ID)
	e.s.CompleteTask(task.ID) // twice in a day is still once
	if h, _ := e.s.TaskHistory(1); len(h) != 1 {
		t.Fatalf("history %+v", h)
	}
	if err := e.s.ReopenTask(task.ID); err != nil {
		t.Fatal(err)
	}
	if done, _ := e.s.DailyDone(e.now); done[task.ID] {
		t.Fatal("unticked")
	}
	e.s.CompleteTask(task.ID)
	// Tomorrow it is open again; today's tick stays in the history.
	e.now = e.now.Add(24 * time.Hour)
	if done, _ := e.s.DailyDone(e.now); done[task.ID] {
		t.Fatal("a new day starts unticked")
	}
	if h, _ := e.s.TaskHistory(2); len(h) != 1 || h[0].Day != e.now.Add(-24*time.Hour).Format("2006-01-02") {
		t.Fatalf("yesterday's tick is kept: %+v", h)
	}
}

func TestMissedTasksAreRecorded(t *testing.T) {
	e := newEnv(t)
	day := func(d time.Time) string { return d.Format("2006-01-02") }
	// The first run records nothing about the past.
	if err := e.s.closeDays(e.now); err != nil {
		t.Fatal(err)
	}
	if h, _ := e.s.TaskHistory(30); len(h) != 0 {
		t.Fatalf("no backfill: %+v", h)
	}
	tue := e.now // a Tuesday
	every, _ := e.s.QuickAdd("Stretch *daily")
	thu, _ := e.s.QuickAdd("Gym *thu")
	essay, _ := e.s.QuickAdd("Essay tomorrow")
	later, _ := e.s.QuickAdd("Taxes in 10 days")
	e.s.CompleteTask(every.ID) // done on Tuesday

	// Three days later (Friday): Tuesday, Wednesday and Thursday are closed.
	e.now = tue.AddDate(0, 0, 3)
	if err := e.s.closeDays(e.now); err != nil {
		t.Fatal(err)
	}
	h, _ := e.s.TaskHistory(10)
	got := map[string]string{}
	for _, x := range h {
		got[x.Title+" "+x.Day] = x.Status
	}
	want := map[string]string{
		"Stretch " + day(tue):                  "done",
		"Stretch " + day(tue.AddDate(0, 0, 1)): "missed",
		"Stretch " + day(tue.AddDate(0, 0, 2)): "missed",
		"Gym " + day(tue.AddDate(0, 0, 2)):     "missed", // only on Thursdays
		"Essay " + day(tue.AddDate(0, 0, 1)):   "missed", // due Wednesday, still open
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("history\n got %v\nwant %v", got, want)
	}
	_, _ = thu, later
	// Closing again changes nothing; finishing the essay late adds "done".
	e.s.closeDays(e.now)
	e.s.CompleteTask(essay.ID)
	if h2, _ := e.s.TaskHistory(10); len(h2) != len(h)+1 {
		t.Fatalf("%d entries, want %d", len(h2), len(h)+1)
	}
	// Deleting a task keeps its history.
	e.s.DeleteTask(thu.ID)
	if h3, _ := e.s.TaskHistory(10); len(h3) != len(h)+1 {
		t.Fatal("history must survive deleting the task")
	}
}

// A task hidden while its deletion can be undone is gone from every view:
// the task lists, Home, the calendar, the stats and the timer's lookup by
// title. Showing it again brings it all back.
func TestHiddenTasks(t *testing.T) {
	e := newEnv(t)
	task, err := e.s.QuickAdd("Essay today 18:00")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.AddManualEntry(task.ID, e.now.Add(-time.Hour), 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	seen := func() (where []string) {
		all, _ := e.s.Tasks()
		for _, x := range all {
			if x.ID == task.ID {
				where = append(where, "Tasks")
			}
		}
		items, _ := e.s.Checklist()
		for _, x := range items {
			if x.Task.ID == task.ID {
				where = append(where, "Checklist")
			}
		}
		w, _ := e.s.CalendarWeek(e.now)
		for _, x := range w.Tasks {
			if x.TaskID == task.ID {
				where = append(where, "CalendarWeek")
			}
		}
		r, _ := e.s.Report(e.now.Add(-24*time.Hour), e.now.Add(24*time.Hour))
		for _, x := range r.ByTask {
			if x.TaskID == task.ID {
				where = append(where, "Report")
			}
		}
		return where
	}
	if got := fmt.Sprint(seen()); got != "[Tasks Checklist CalendarWeek Report]" {
		t.Fatalf("setup: seen in %s", got)
	}
	e.s.HideTask(task.ID, true)
	if got := seen(); len(got) != 0 {
		t.Fatalf("a hidden task still shows in %v", got)
	}
	if id, _ := e.s.ResolveTask("Essay"); id == task.ID {
		t.Fatal("typing the title of a hidden task must not pick it")
	}
	e.s.HideTask(task.ID, false)
	if got := fmt.Sprint(seen()); got != "[Tasks Checklist CalendarWeek Report]" {
		t.Fatalf("shown again, seen in %s", got)
	}
}

// Ticking off the timer's task during a session stops its time then: with
// no task left to move on to, the rest of the session goes to none. The
// session (a Pomodoro) stays the task's.
func TestCompletingCurrentTaskStopsItsFocusTime(t *testing.T) {
	e := newEnv(t)
	task, _ := e.s.QuickAdd("Essay")
	e.s.FocusStart(task.ID)
	e.run(20 * time.Minute)
	c, err := e.s.CompleteTaskUndoable(task.ID)
	if err != nil || !c.WasCurrent {
		t.Fatalf("complete %+v %v", c, err)
	}
	if e.s.Focus().WorkTask() != 0 {
		t.Fatal("no task's time runs once it is ticked off")
	}
	e.run(5 * time.Minute)
	entries, _ := e.s.EntriesOn(e.now)
	byTask := map[int64]int{}
	for _, en := range entries {
		byTask[en.TaskID] += en.Seconds
	}
	if byTask[task.ID] != 1200 || byTask[0] != 300 {
		t.Fatalf("20 min to the task, then 5 to none: %+v", entries)
	}
	sessions, _ := e.s.TodaySessions()
	if len(sessions) == 0 || sessions[0].TaskID != task.ID {
		t.Fatalf("the session stays the task's: %+v", sessions)
	}
	if id := e.s.Focus().TaskID; id != 0 {
		t.Fatalf("the done task should be detached after the session, got %d", id)
	}

	// Undo during the session: the task stays on for the next ones too.
	other, _ := e.s.QuickAdd("Maths")
	e.s.FocusStartNow(other.ID)
	c, _ = e.s.CompleteTaskUndoable(other.ID)
	if err := e.s.UndoComplete(c); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(25 * time.Minute)
	e.s.timer.Tick()
	if id := e.s.Focus().TaskID; id != other.ID {
		t.Fatalf("an undone task stays current, got %d", id)
	}
}

// Focus started with no task works on the top task of the Home page list,
// in Pomodoro and in Flow; a task chosen is kept. With no task to do, it
// works on none.
func TestFocusWithNoTaskWorksOnTheTopTask(t *testing.T) {
	e := newEnv(t)
	e.s.FocusStart(0)
	if id := e.s.Focus().TaskID; id != 0 {
		t.Fatalf("no tasks: none, got %d", id)
	}
	e.s.FocusStop("", "")

	first, _ := e.s.QuickAdd("Essay")
	second, _ := e.s.QuickAdd("Maths")
	items, _ := e.s.Checklist()
	top, next := items[0].Task.ID, items[1].Task.ID
	if top != e.s.TopTask() || !(top == first.ID || top == second.ID) {
		t.Fatalf("top %d of %+v", e.s.TopTask(), items)
	}
	e.s.FocusStart(0)
	if id := e.s.Focus().TaskID; id != top {
		t.Fatalf("Pomodoro started with no task: %d, want the top one %d", id, top)
	}
	e.run(10 * time.Minute)
	e.s.FocusStop("", "")
	if entries, _ := e.s.EntriesOn(e.now); len(entries) != 1 || entries[0].TaskID != top || entries[0].Seconds != 600 {
		t.Fatalf("its time is the top task's: %+v", entries)
	}

	// The top task ticked off: the next one is the top.
	e.s.CompleteTaskUndoable(top)
	if err := e.s.SetTimerMode(model.TimerFlow); err != nil {
		t.Fatal(err)
	}
	e.s.FocusStart(-1)
	if id := e.s.Focus().TaskID; id != next {
		t.Fatalf("Flow started with no task: %d, want %d", id, next)
	}
	e.s.FocusStop("", "")

	// A task chosen is kept.
	e.s.FocusSetTask(0)
	e.s.FocusStartNow(top)
	if id := e.s.Focus().TaskID; id != top {
		t.Fatalf("the task given is kept: %d", id)
	}
}

// Ticking off the current task moves the timer on to the next task still
// to do, whose time starts then; Undo puts the ticked-off one back. With
// the settings off, the timer neither moves on nor takes the top task.
func TestTickingOffTheCurrentTaskMovesOnToTheNext(t *testing.T) {
	e := newEnv(t)
	a, _ := e.s.QuickAdd("Essay")
	b, _ := e.s.QuickAdd("Maths")
	items, _ := e.s.Checklist()
	first, second := items[0].Task.ID, items[1].Task.ID
	if !(first == a.ID && second == b.ID || first == b.ID && second == a.ID) {
		t.Fatalf("%+v", items)
	}
	e.s.FocusStart(first)
	e.run(10 * time.Minute)
	c, err := e.s.CompleteTaskUndoable(first)
	if err != nil || c.Next != second || e.s.Focus().TaskID != second || e.s.Focus().WorkTask() != second {
		t.Fatalf("moved on to %d (%+v, %v), want %d", e.s.Focus().TaskID, c, err, second)
	}
	e.run(5 * time.Minute)
	if err := e.s.UndoComplete(c); err != nil {
		t.Fatal(err)
	}
	if e.s.Focus().TaskID != first {
		t.Fatalf("Undo puts the ticked-off task back: %d", e.s.Focus().TaskID)
	}
	e.run(3 * time.Minute)
	e.s.FocusStop("", "")
	byTask := map[int64]int{}
	entries, _ := e.s.EntriesOn(e.now)
	for _, en := range entries {
		byTask[en.TaskID] += en.Seconds
	}
	if byTask[first] != 13*60 || byTask[second] != 5*60 {
		t.Fatalf("10+3 min to the first, 5 to the next: %+v", byTask)
	}

	// Both off: the done task's time stops, and nothing takes over.
	set := e.s.Settings()
	set.FocusTakesTopTask, set.NextTaskOnDone = false, false
	if err := e.s.SaveSettings(set, ""); err != nil {
		t.Fatal(err)
	}
	e.s.FocusSetTask(0)
	e.s.FocusStart(0)
	if id := e.s.Focus().TaskID; id != 0 {
		t.Fatalf("with the top task off, none is taken: %d", id)
	}
	e.s.FocusSetTask(first)
	if c, _ := e.s.CompleteTaskUndoable(first); c.Next != 0 || e.s.Focus().WorkTask() != 0 {
		t.Fatalf("with moving on off, nothing takes over: %+v, %d", c, e.s.Focus().WorkTask())
	}
}

// Should the timer's state be lost (a crash), the time after the current
// task was ticked off still goes to no task when the session is closed.
func TestLostSessionAfterTickingOffGivesTheRestToNoTask(t *testing.T) {
	e := newEnv(t)
	set := e.s.Settings()
	set.NextTaskOnDone = false
	if err := e.s.SaveSettings(set, ""); err != nil {
		t.Fatal(err)
	}
	task, _ := e.s.QuickAdd("Essay")
	e.s.FocusStart(task.ID)
	e.run(10 * time.Minute)
	e.s.CompleteTaskUndoable(task.ID)
	e.run(5 * time.Minute) // heartbeats meanwhile
	e.s.st.DeleteKV(kvFocusState)
	loseSharedTimer(t, e)
	s, err := New(Options{Store: e.st, Controller: e.fake, Notifier: e.n, Now: func() time.Time { return e.now }})
	if err != nil {
		t.Fatal(err)
	}
	byTask := map[int64]int{}
	entries, _ := s.EntriesOn(e.now)
	for _, en := range entries {
		byTask[en.TaskID] += en.Seconds
	}
	if byTask[task.ID] != 600 || byTask[0] < 4*60 {
		t.Fatalf("10 min to the task, the rest to none: %+v", byTask)
	}
}

// Today's tasks: the daily tasks on today and the to-dos due today make the
// total; any to-do ticked off today counts as done, even past the total.
func TestTasksToday(t *testing.T) {
	e := newEnv(t) // a Tuesday, 9:59
	daily, _ := e.s.QuickAddDaily("Stretch")
	if _, err := e.s.QuickAdd("Essay today 5pm"); err != nil {
		t.Fatal(err)
	}
	noDue, _ := e.s.QuickAdd("Read a book")
	later, _ := e.s.QuickAdd("Taxes tomorrow")
	if _, err := e.s.QuickAdd("Old one yesterday"); err != nil { // overdue: not today's
		t.Fatal(err)
	}
	if done, total, err := e.s.TasksToday(); err != nil || done != 0 || total != 2 {
		t.Fatalf("%d/%d %v: want 0/2", done, total, err)
	}
	for _, id := range []int64{daily.ID, noDue.ID, later.ID} {
		if _, err := e.s.CompleteTaskUndoable(id); err != nil {
			t.Fatal(err)
		}
	}
	if done, total, _ := e.s.TasksToday(); done != 3 || total != 2 {
		t.Fatalf("%d/%d: want 3/2 (to-dos ticked off today count, past the total)", done, total)
	}
}

// Ticking a task's last open sub-task ticks the task off too (the default,
// SubtasksCompleteTask), a daily task for today; with the setting off, or
// passed off by the phone, the task stays to do.
func TestLastSubtaskCompletesTask(t *testing.T) {
	e := newEnv(t)
	task, _ := e.s.QuickAdd("Report")
	a, _ := e.s.AddSubtask(task.ID, "Outline")
	b, _ := e.s.AddSubtask(task.ID, "Draft")
	status := func(id int64) model.TaskStatus { tk, _ := e.s.Task(id); return tk.Status }

	if err := e.s.SetSubtaskDone(a.ID, true); err != nil || status(task.ID) == model.TaskDone {
		t.Fatalf("one of two ticked: %v, %v", err, status(task.ID))
	}
	if err := e.s.SetSubtaskDone(b.ID, true); err != nil || status(task.ID) != model.TaskDone {
		t.Fatalf("both ticked: %v, %v", err, status(task.ID))
	}
	// Already done: unticking and ticking again leaves it as it is.
	e.s.SetSubtaskDone(b.ID, false)
	if done, err := e.s.TickSubtask(b.ID, true, true); err != nil || done {
		t.Fatalf("a done task completed again: %v %v", done, err)
	}

	// The setting off.
	tune(t, e, func(st *model.Settings) { st.SubtasksCompleteTask = false })
	off, _ := e.s.QuickAdd("Errands")
	c, _ := e.s.AddSubtask(off.ID, "Post office")
	if err := e.s.SetSubtaskDone(c.ID, true); err != nil || status(off.ID) == model.TaskDone {
		t.Fatalf("setting off: %v, %v", err, status(off.ID))
	}
	// The phone passes its own setting, whatever the desktop's.
	if done, err := e.s.TickSubtask(c.ID, true, true); err != nil || !done || status(off.ID) != model.TaskDone {
		t.Fatalf("passed on: %v %v %v", done, err, status(off.ID))
	}

	// A daily task: done for today, once.
	daily, _ := e.s.QuickAddDaily("Stretch")
	d, _ := e.s.AddSubtask(daily.ID, "Legs")
	if done, err := e.s.TickSubtask(d.ID, true, true); err != nil || !done {
		t.Fatalf("daily: %v %v", done, err)
	}
	if m, _ := e.s.DailyDone(e.s.Now()); !m[daily.ID] {
		t.Fatal("the daily task isn't done today")
	}
	if done, _ := e.s.TickSubtask(d.ID, true, true); done {
		t.Fatal("the daily task was ticked off twice")
	}
}

// A sub-task counts as a task of its own: ticking it records it done in
// the history and Stats (unticking takes that back), a daily task's start
// each day unticked, and closing a day records those not ticked as
// missed, unless the task itself was done. Removing one keeps its
// history, which then belongs to no task.
func TestSubtasksAreTasksOfTheirOwn(t *testing.T) {
	e := newEnv(t)
	e.s.closeDays(e.now) // the first run records nothing
	tue := e.now
	day := func(d time.Time) string { return d.Format("2006-01-02") }
	langs, _ := e.s.QuickAdd("Languages *daily")
	clz, _ := e.s.AddSubtask(langs.ID, "Clozemaster")
	lin, _ := e.s.AddSubtask(langs.ID, "Linguno")
	gym, _ := e.s.QuickAdd("Gym *daily")
	stretch, _ := e.s.AddSubtask(gym.ID, "Stretch")
	essay, _ := e.s.QuickAdd("Essay tomorrow")
	outline, _ := e.s.AddSubtask(essay.ID, "Outline")
	e.s.AddSubtask(essay.ID, "Draft")

	report := func() (done, missed int) {
		r, err := e.s.Report(tue.AddDate(0, 0, -1), tue.AddDate(0, 0, 7))
		if err != nil {
			t.Fatal(err)
		}
		return r.TotalTasksDone, r.TotalMissed
	}
	// Tuesday: one sub-task of Languages, and Outline; Gym ticked itself.
	e.s.SetSubtaskDone(clz.ID, true)
	e.s.SetSubtaskDone(outline.ID, true)
	e.s.CompleteTask(gym.ID)
	if d, _ := report(); d != 3 {
		t.Fatalf("done %d, want 3 (two sub-tasks and Gym)", d)
	}
	if done, _ := e.s.DailyDone(e.now); done[langs.ID] {
		t.Fatal("a sub-task done isn't its task done")
	}
	// Home's count: Languages and Gym, and their three sub-tasks, to do
	// today; two sub-tasks and Gym done.
	if done, total, _ := e.s.TasksToday(); done != 3 || total != 5 {
		t.Fatalf("today %d/%d, want 3/5", done, total)
	}
	e.s.SetSubtaskDone(outline.ID, false)
	e.s.SetSubtaskDone(outline.ID, true)
	if d, _ := report(); d != 3 {
		t.Fatalf("done %d after unticking and ticking again, want 3", d)
	}

	// Wednesday: Languages' sub-tasks start unticked; the essay's stays.
	e.now = tue.AddDate(0, 0, 1)
	if c, _ := e.s.SubtaskCounts(); c[langs.ID] != [2]int{0, 2} || c[essay.ID] != [2]int{1, 2} {
		t.Fatalf("counts %v", c)
	}
	if err := e.s.closeDays(e.now); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	h, _ := e.s.TaskHistory(5)
	for _, x := range h {
		got[x.Title+" "+x.Day] = x.Status
	}
	want := map[string]string{
		"Languages " + day(tue):               "missed",
		"Languages › Clozemaster " + day(tue): "done",
		"Languages › Linguno " + day(tue):     "missed",
		"Gym " + day(tue):                     "done", // and Stretch not missed: Gym was done
		"Essay › Outline " + day(tue):         "done",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("history\n got %v\nwant %v", got, want)
	}
	_ = stretch

	// Ticking yesterday's sub-task today is today's.
	e.s.SetSubtaskDone(lin.ID, true)
	if subs, _ := e.s.Subtasks(langs.ID); subs[0].Done || !subs[1].Done {
		t.Fatalf("today: %+v", subs)
	}
	// Removed, its history stays, belonging to no task.
	e.s.DeleteSubtask(clz.ID)
	for _, x := range func() []model.TaskLogEntry { h, _ := e.s.TaskHistory(5); return h }() {
		if x.Title == "Languages › Clozemaster" && (x.TaskID != 0 || x.SubtaskID != 0) {
			t.Fatalf("still linked: %+v", x)
		}
	}
	if d, _ := report(); d != 4 {
		t.Fatalf("done %d, want 4", d)
	}
}
